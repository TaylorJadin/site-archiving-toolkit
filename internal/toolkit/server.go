package toolkit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"html/template"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/crypto/bcrypt"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/assets"
	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
	"github.com/TaylorJadin/site-archiving-toolkit/internal/docker"
)

// The web server is Caddy in a container. It serves either every finished
// archive, with a page at http://host/ listing them, or just one archive,
// which http://host/ then goes to. Each archive is at /<name>/ and downloads
// as a zip file, made while it downloads, from /<name>.zip. Anything else is
// "not found". If the server password is set, browsers ask for it first.
// When the server address is https:// with a domain name, Caddy gets a
// certificate for it and serves HTTPS (see config.ServerTLS).
//
// The app keeps what's being served in .toolkit/server/state.json and writes
// Caddy's configuration next to it, then reloads Caddy. The pages the server
// sends check /status.json every couple of seconds and follow along when the
// app starts serving something else. The server restarts with Docker until
// it is stopped, so it keeps serving when the app is closed.

const (
	// ServerContainer is the container that runs the web server.
	ServerContainer = "site-archiving-toolkit-server"
	// ServerImage is the repository the server image is tagged under.
	ServerImage = "site-archiving-toolkit-server"
	// ServerDataVolume is the Docker volume that keeps the server's HTTPS
	// certificates between restarts.
	ServerDataVolume = "site-archiving-toolkit-server-data"

	labelDir    = "site-archiving-toolkit.dir"
	labelCrawls = "site-archiving-toolkit.crawls"
	labelPort   = "site-archiving-toolkit.port" // the ports it was started with

	// Where the server's folders are mounted inside its container.
	serverConfigMount = "/etc/site-archiving-toolkit"
	serverCrawlsMount = "/crawls"
)

// ServerState is whether the web server is running, for which toolkit folder
// (only one can run at a time), and what it serves.
type ServerState struct {
	Running bool
	Dir     string // the toolkit folder it serves
	All     bool   // it serves every finished archive
	Folder  string // or just the archive in this crawl folder
}

// RunningFor reports whether the server is running for this toolkit folder.
func (s ServerState) RunningFor(cfg *config.Config) bool {
	return s.Running && s.Dir == cfg.Dir
}

// ServingAll reports whether the server is serving every archive.
func (s ServerState) ServingAll(cfg *config.Config) bool {
	return s.RunningFor(cfg) && s.All
}

// ServingOnly reports whether the server is serving just this crawl folder's
// archive.
func (s ServerState) ServingOnly(cfg *config.Config, folder string) bool {
	return s.RunningFor(cfg) && !s.All && s.Folder == folder
}

// Serves reports whether a crawl's archive can be reached on the server.
func (s ServerState) Serves(cfg *config.Config, c Crawl) bool {
	return servable(c) && (s.ServingAll(cfg) || s.ServingOnly(cfg, c.Folder))
}

// Home is the server's main address: the list of archives, or the one
// archive it serves. It's empty when the server is off.
func (s ServerState) Home(cfg *config.Config) string {
	if !s.RunningFor(cfg) {
		return ""
	}
	return cfg.ServerURL() + "/"
}

// Links are the addresses of an archive on the server.
type Links struct {
	Archive string // the archive, to view in a browser
	Zip     string // a zip file of the archive, made while it downloads
}

// Links returns a crawl's links, if the server serves it.
func (s ServerState) Links(cfg *config.Config, c Crawl) (Links, bool) {
	if !s.Serves(cfg, c) {
		return Links{}, false
	}
	base := s.Home(cfg) + Slug(c.Folder)
	return Links{Archive: base + "/", Zip: base + ".zip"}, true
}

// servable reports whether a crawl has an archive the server can serve.
func servable(c Crawl) bool {
	return c.HasArchive && !c.Incomplete
}

// Server returns the web server's state.
func Server(ctx context.Context, cfg *config.Config) (ServerState, error) {
	c, err := docker.Inspect(ctx, ServerContainer)
	if err != nil {
		return ServerState{}, err
	}
	st := ServerState{Running: c.Running, Dir: c.Labels[labelDir]}
	if st.RunningFor(cfg) {
		saved, err := readServerSettings(cfg)
		if err != nil {
			return st, err
		}
		st.All, st.Folder = saved.All, saved.Folder
	}
	return st, nil
}

// serverSettings is what the app last asked the server to serve, kept in
// state.json.
type serverSettings struct {
	All    bool   `json:"all,omitempty"`
	Folder string `json:"folder,omitempty"`
	// A bcrypt hash of the server password, kept so Caddy's configuration
	// only changes when the password does.
	PasswordHash string `json:"password_hash,omitempty"`
}

// ServerDir is the folder that holds the server's state and configuration.
func ServerDir(cfg *config.Config) string {
	return filepath.Join(cfg.StateDir(), "server")
}

func serverStateFile(cfg *config.Config) string {
	return filepath.Join(ServerDir(cfg), "state.json")
}

func serverConfigFile(cfg *config.Config) string {
	return filepath.Join(ServerDir(cfg), "caddy.json")
}

// ServerImageTag returns the server image for the current embedded files.
func ServerImageTag() (string, error) {
	hash, err := assets.Hash(assets.Server)
	if err != nil {
		return "", err
	}
	return ServerImage + ":" + hash, nil
}

// ServeAll makes the server serve every finished archive, starting it if
// needed.
func ServeAll(ctx context.Context, cfg *config.Config) (ServerState, error) {
	return serve(ctx, cfg, serverSettings{All: true})
}

// ServeCrawl makes the server serve just one crawl's archive, starting it if
// needed.
func ServeCrawl(ctx context.Context, cfg *config.Config, c Crawl) (ServerState, error) {
	if !servable(c) {
		return ServerState{}, errors.New("this crawl has no archive to serve")
	}
	return serve(ctx, cfg, serverSettings{Folder: c.Folder})
}

// serverMu stops the app's background updates to the server from mixing up
// what it serves with the user's changes to it.
var serverMu sync.Mutex

func serve(ctx context.Context, cfg *config.Config, what serverSettings) (ServerState, error) {
	serverMu.Lock()
	defer serverMu.Unlock()
	saved, err := readServerSettings(cfg)
	if err != nil {
		return ServerState{}, err
	}
	saved.All, saved.Folder = what.All, what.Folder
	if err := writeServerSettings(cfg, saved); err != nil {
		return ServerState{}, err
	}
	if err := startServer(ctx, cfg); err != nil {
		return ServerState{}, err
	}
	return Server(ctx, cfg)
}

// StartServer makes sure the web server is running for this folder with the
// current settings, serving what it last served (or every archive). It builds
// the server's image the first time (which takes a few seconds) and starts
// the server, or restarts it if its port, folders or image have changed;
// otherwise it has it read its configuration again.
func StartServer(ctx context.Context, cfg *config.Config) error {
	serverMu.Lock()
	defer serverMu.Unlock()
	return startServer(ctx, cfg)
}

func startServer(ctx context.Context, cfg *config.Config) error {
	saved, err := readServerSettings(cfg)
	if err != nil {
		return err
	}
	if !saved.All && saved.Folder == "" {
		saved.All = true // nothing was served before
		if err := writeServerSettings(cfg, saved); err != nil {
			return err
		}
	}
	if _, err := writeServerConfig(cfg); err != nil {
		return err
	}
	tag, err := ServerImageTag()
	if err != nil {
		return err
	}
	c, err := docker.Inspect(ctx, ServerContainer)
	if err != nil {
		return err
	}
	ports, publish, data := serverPorts(cfg)
	if c.Running && c.Image == tag && c.Labels[labelDir] == cfg.Dir &&
		c.Labels[labelCrawls] == cfg.CrawlsDir() && c.Labels[labelPort] == ports {
		return reloadServer(ctx)
	}

	if !docker.ImageExists(ctx, tag) {
		if err := buildImage(ctx, assets.Server, ServerImage, tag, false, nil); err != nil {
			return fmt.Errorf("couldn't set up the web server: %w", err)
		}
	}
	if err := EnsureDirs(cfg); err != nil {
		return err
	}
	_ = docker.Remove(ctx, ServerContainer)
	args := []string{"run", "-d",
		"--name", ServerContainer,
		"--restart", "unless-stopped",
		"--label", "site-archiving-toolkit=server",
		"--label", labelDir + "=" + cfg.Dir,
		"--label", labelCrawls + "=" + cfg.CrawlsDir(),
		"--label", labelPort + "=" + ports,
	}
	for _, p := range publish {
		args = append(args, "-p", p)
	}
	args = append(args,
		"-v", cfg.CrawlsDir()+":"+serverCrawlsMount+":ro",
		"-v", ServerDir(cfg)+":"+serverConfigMount+":ro",
		// Caddy's image declares volumes for its own data, which it only
		// needs to keep HTTPS certificates. Without these, each restart would
		// leave two behind.
		"--tmpfs", "/config",
	)
	if data {
		args = append(args, "-v", ServerDataVolume+":/data")
	} else {
		args = append(args, "--tmpfs", "/data")
	}
	if _, err = docker.Output(ctx, append(args, tag)...); err != nil {
		// A container that was created but couldn't start (usually because the
		// port is taken) would otherwise linger.
		_ = docker.Remove(ctx, ServerContainer)
		return fmt.Errorf("couldn't start the web server on %s: %w", portNames(publish), err)
	}
	return nil
}

// serverPorts returns the ports the server uses, as its label records them;
// what to publish them as (host port:container port); and whether it keeps
// HTTPS certificates. Plain HTTP is on the server port. With HTTPS, Caddy
// serves it on the same port inside the container as outside, so its
// redirects to HTTPS go to the right port, and plain HTTP redirects to it.
func serverPorts(cfg *config.Config) (label string, publish []string, data bool) {
	port := strconv.Itoa(cfg.ServerPort())
	_, httpsPort, ok := cfg.ServerTLS()
	if !ok {
		return port, []string{port + ":80"}, false
	}
	https := strconv.Itoa(httpsPort)
	if httpsPort == cfg.ServerPort() {
		return https + "/https", []string{https + ":" + https}, true
	}
	return port + "," + https + "/https", []string{port + ":80", https + ":" + https}, true
}

// portNames describes the ports published, like "port 80" or "ports 80 and
// 443".
func portNames(publish []string) string {
	var ports []string
	for _, p := range publish {
		host, _, _ := strings.Cut(p, ":")
		ports = append(ports, host)
	}
	if len(ports) == 1 {
		return "port " + ports[0]
	}
	return "ports " + strings.Join(ports[:len(ports)-1], ", ") + " and " + ports[len(ports)-1]
}

// RefreshServer brings a running server up to date with the crawls folder,
// after crawls have finished or been deleted. If the one archive it served is
// gone, it stops the server and reports that it did.
func RefreshServer(ctx context.Context, cfg *config.Config) (stopped bool, err error) {
	serverMu.Lock()
	defer serverMu.Unlock()
	st, err := Server(ctx, cfg)
	if err != nil || !st.RunningFor(cfg) {
		return false, err
	}
	if !st.All {
		crawls, err := ListCrawls(cfg)
		if err != nil {
			return false, err
		}
		if !st.Serves(cfg, findCrawl(crawls, st.Folder)) {
			return true, docker.Remove(ctx, ServerContainer)
		}
	}
	changed, err := writeServerConfig(cfg)
	if err != nil || !changed {
		return false, err
	}
	return false, reloadServer(ctx)
}

func findCrawl(crawls []Crawl, folder string) Crawl {
	for _, c := range crawls {
		if c.Folder == folder {
			return c
		}
	}
	return Crawl{}
}

// StopServer stops the web server. Its links stop working until it's started
// again.
func StopServer(ctx context.Context) error {
	serverMu.Lock()
	defer serverMu.Unlock()
	return docker.Remove(ctx, ServerContainer)
}

// reloadServer tells a running server to read its configuration again.
func reloadServer(ctx context.Context) error {
	_, err := docker.Output(ctx, "exec", ServerContainer,
		"caddy", "reload", "--config", serverConfigMount+"/caddy.json")
	if err != nil {
		return fmt.Errorf("couldn't update the web server: %w", err)
	}
	return nil
}

var unsafeFileChars = regexp.MustCompile(`[^A-Za-z0-9._~-]+`)

// Slug is a crawl's name in the server's links: its folder name, like
// 2026-12-11T132928-example.com, when that can be used in a link as it is.
func Slug(folder string) string {
	s := strings.Trim(unsafeFileChars.ReplaceAllString(folder, "-"), "-.")
	switch lower := strings.ToLower(s); {
	case s == "" || s != folder,
		lower == "status.json" || lower == "index.html",
		strings.HasSuffix(lower, ".zip"): // would mix up with another's zip file
		// Tell apart folders that come out the same.
		sum := sha256.Sum256([]byte(folder))
		return strings.TrimPrefix(s+"-", "-") + hex.EncodeToString(sum[:4])
	}
	return s
}

// ZipName is the name a crawl's archive downloads as.
func ZipName(folder string) string {
	return Slug(folder) + ".zip"
}

func readServerSettings(cfg *config.Config) (serverSettings, error) {
	var s serverSettings
	data, err := os.ReadFile(serverStateFile(cfg))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("reading %s: %w", serverStateFile(cfg), err)
	}
	return s, nil
}

func writeServerSettings(cfg *config.Config, s serverSettings) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(serverStateFile(cfg), append(data, '\n'))
}

// passwordHash returns a bcrypt hash of the server password, or "" if there
// isn't one. The saved hash is used while it still matches.
func passwordHash(cfg *config.Config, saved *serverSettings) (string, error) {
	password := cfg.Get(config.ServerPassword)
	if password == "" {
		return "", nil
	}
	if saved.PasswordHash != "" && bcrypt.CompareHashAndPassword([]byte(saved.PasswordHash), []byte(password)) == nil {
		return saved.PasswordHash, nil
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("can't use the server password: %w", err)
	}
	saved.PasswordHash = string(hash)
	return saved.PasswordHash, writeServerSettings(cfg, *saved)
}

// writeServerConfig writes Caddy's configuration for what's being served,
// and reports whether it changed.
func writeServerConfig(cfg *config.Config) (bool, error) {
	saved, err := readServerSettings(cfg)
	if err != nil {
		return false, err
	}
	hash, err := passwordHash(cfg, &saved)
	if err != nil {
		return false, err
	}
	crawls, err := ListCrawls(cfg)
	if err != nil {
		return false, err
	}
	conf, err := caddyConfig(cfg, saved, hash, crawls)
	if err != nil {
		return false, err
	}
	data, err := json.MarshalIndent(conf, "", "  ")
	if err != nil {
		return false, err
	}
	data = append(data, '\n')
	if old, err := os.ReadFile(serverConfigFile(cfg)); err == nil && bytes.Equal(old, data) {
		return false, nil
	}
	return true, writeFileAtomic(serverConfigFile(cfg), data)
}

type object = map[string]any

// serverStatus is /status.json, which the server's pages check to follow
// along with the app.
type serverStatus struct {
	Serving  string   `json:"serving"`           // "all", or the name of the one archive
	Version  string   `json:"version,omitempty"` // changes when the list of archives does
	Archives []string `json:"archives"`          // the names of the archives it serves
}

// caddyConfig returns Caddy's JSON configuration. hash is the bcrypt hash of
// the server password, if there is one.
func caddyConfig(cfg *config.Config, saved serverSettings, hash string, crawls []Crawl) (object, error) {
	routes := []object{}
	if hash != "" {
		// Every request needs the password. The cache saves checking it again
		// for each of the many requests a page makes.
		routes = append(routes, object{"handle": []object{{
			"handler": "authentication",
			"providers": object{"http_basic": object{
				"hash":       object{"algorithm": "bcrypt"},
				"accounts":   []object{{"username": config.ServerUsername, "password": base64.StdEncoding.EncodeToString([]byte(hash))}},
				"realm":      "Site archives",
				"hash_cache": object{},
			}},
		}}})
	}
	served, err := servedRoutes(cfg, saved, crawls)
	if err != nil {
		return nil, err
	}
	routes = append(routes, served...)
	httpApp := object{"servers": object{"toolkit": object{
		"listen":          []string{":80"},
		"automatic_https": object{"disable": true},
		"routes":          routes,
	}}}
	if host, port, ok := cfg.ServerTLS(); ok {
		// Caddy gets (and renews) a certificate for the domain it's matched
		// on, serves HTTPS on its port and redirects plain HTTP (on port 80
		// in the container) to it. Its HTTPS port setting stays 443, the
		// port browsers use when none is given, so the redirect names any
		// other port.
		httpApp = object{
			"servers": object{"toolkit": object{
				"listen": []string{":" + strconv.Itoa(port)},
				"routes": []object{{
					"match":    []object{{"host": []string{host}}},
					"handle":   []object{{"handler": "subroute", "routes": routes}},
					"terminal": true,
				}},
			}},
		}
	}
	return object{
		"admin": object{"listen": "localhost:2019"},
		"apps":  object{"http": httpApp},
	}, nil
}

// servedRoutes are the routes for what's being served.
func servedRoutes(cfg *config.Config, saved serverSettings, crawls []Crawl) ([]object, error) {
	const base = "/"
	var served []Crawl
	for _, c := range crawls {
		if servable(c) && c.Archive != "" && (saved.All || c.Folder == saved.Folder) {
			served = append(served, c)
		}
	}

	status := serverStatus{Archives: []string{}}
	for _, c := range served {
		status.Archives = append(status.Archives, Slug(c.Folder))
	}
	// Redirects and links are relative, so they work behind a proxy that
	// serves the toolkit's server under a path of its own.
	var routes []object
	index := []string{base, base + "index.html"}
	home := basePath(cfg)
	switch {
	case saved.All:
		page, version, err := libraryPage(home, served, listOptionsFrom(cfg))
		if err != nil {
			return nil, err
		}
		status.Serving, status.Version = "all", version
		routes = append(routes, htmlRoute(index, 200, page))
	case len(served) == 1:
		status.Serving = Slug(served[0].Folder)
		routes = append(routes, redirect(index, status.Serving+"/", 302))
	}
	statusJSON, err := json.Marshal(status)
	if err != nil {
		return nil, err
	}
	routes = append(routes, staticRoute([]string{base + "status.json"}, 200, "application/json", string(statusJSON)))

	for _, c := range served {
		slug := Slug(c.Folder)
		rel, err := filepath.Rel(cfg.CrawlsDir(), c.Archive)
		if err != nil {
			return nil, err
		}
		dir := serverCrawlsMount + "/" + filepath.ToSlash(rel)
		routes = append(routes,
			object{
				"match": []object{{"path": []string{base + slug + ".zip"}}},
				"handle": []object{{
					"handler":        "reverse_proxy",
					"flush_interval": -1,
					"transport": object{
						"protocol": "fastcgi",
						"env": object{
							"SCRIPT_FILENAME": "/usr/local/bin/zip-archive",
							"ARCHIVE_DIR":     escapePlaceholders(dir),
							"ZIP_NAME":        slug + ".zip",
						},
					},
					"upstreams": []object{{"dial": "unix//run/fcgiwrap/fcgiwrap.sock"}},
				}},
			},
			redirect([]string{base + slug}, slug+"/", 308),
		)
		// The archive's own index.html, with the script that follows along
		// with the app. If it can't be read, the file server sends it as it is.
		if page, ok := archivePage(c, home, status.Serving, slug); ok {
			routes = append(routes, htmlRoute([]string{base + slug + "/", base + slug + "/index.html"}, 200, page))
		}
		routes = append(routes, object{
			"match": []object{{"path": []string{base + slug + "/*"}}},
			"handle": []object{
				{"handler": "rewrite", "strip_path_prefix": base + slug},
				{"handler": "file_server", "root": escapePlaceholders(dir), "hide": []string{".*"}, "canonical_uris": false},
			},
		})
	}

	missing, err := webPage("missing.html", struct{ Live template.HTML }{liveScript(home, status.Serving, "", "")})
	if err != nil {
		return nil, err
	}
	routes = append(routes, htmlRoute([]string{base + "*"}, 404, missing))
	return routes, nil
}

// basePath is the path of the server's main address, usually /, as people
// reach it (see the server address setting).
func basePath(cfg *config.Config) string {
	u, err := url.Parse(cfg.ServerURL())
	if err != nil || u.Path == "" {
		return "/"
	}
	return strings.TrimRight(u.Path, "/") + "/"
}

func staticRoute(paths []string, code int, contentType, body string) object {
	return object{
		"match": []object{{"path": paths}},
		"handle": []object{{
			"handler":     "static_response",
			"status_code": code,
			"headers": object{
				"Content-Type":  []string{contentType},
				"Cache-Control": []string{"no-store"},
			},
			// Caddy reads {...} in the body as placeholders.
			"body": escapePlaceholders(body),
		}},
	}
}

func htmlRoute(paths []string, code int, body string) object {
	return staticRoute(paths, code, "text/html; charset=utf-8", body)
}

func redirect(paths []string, to string, code int) object {
	return object{
		"match": []object{{"path": paths}},
		"handle": []object{{
			"handler":     "static_response",
			"status_code": code,
			"headers": object{
				"Location":      []string{to},
				"Cache-Control": []string{"no-store"},
			},
		}},
	}
}

// libraryEntry is one archive on the list of archives. It's named after the
// address that was crawled, shown without http:// or https://.
type libraryEntry struct {
	Host, Path string // the address, split into its domain name and the rest
	URL        string // the whole address, if it's known
	Meta       string // when it was crawled and how big it is, as the settings say
	Href, Zip  string
}

// listOptions are the settings for the page that lists every archive.
type listOptions struct {
	Title      string
	ZipButtons bool
	Count      bool
	Sizes      bool
	Dates      bool
}

func listOptionsFrom(cfg *config.Config) listOptions {
	return listOptions{
		Title:      cfg.Get(config.ListTitle),
		ZipButtons: cfg.Bool(config.ListZipButtons),
		Count:      cfg.Bool(config.ListCount),
		Sizes:      cfg.Bool(config.ListSizes),
		Dates:      cfg.Bool(config.ListDates),
	}
}

// libraryPage makes the page that lists every archive, and a version that
// changes when the list does.
func libraryPage(home string, served []Crawl, opts listOptions) (page, version string, err error) {
	entries := make([]libraryEntry, 0, len(served))
	var total int64
	for _, c := range served {
		var meta []string
		if opts.Dates {
			meta = append(meta, c.Time.Format("Jan 2, 2006 3:04 PM"))
		}
		if opts.Sizes {
			size := archiveSize(c.Archive)
			total += size
			meta = append(meta, FormatSize(size))
		}
		if c.Result == "finished with errors" {
			meta = append(meta, "finished with errors")
		}
		host, path := c.Site, ""
		if c.URL != "" {
			host, path = SiteNameParts(c.URL)
		}
		slug := Slug(c.Folder)
		entries = append(entries, libraryEntry{Host: host, Path: path, URL: c.URL,
			Meta: strings.Join(meta, " · "), Href: slug + "/", Zip: slug + ".zip"})
	}
	// Open pages reload when the version changes: when the archives or the
	// page's settings do.
	data, err := json.Marshal(struct {
		Archives []libraryEntry
		Options  listOptions
	}{entries, opts})
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(data)
	version = hex.EncodeToString(sum[:6])

	// The summary under the title. With no archives, the page says so
	// instead.
	summary := ""
	switch {
	case len(entries) == 0:
	case opts.Count && opts.Sizes:
		summary = archiveCount(len(entries)) + " · " + FormatSize(total)
	case opts.Count:
		summary = archiveCount(len(entries))
	case opts.Sizes:
		summary = FormatSize(total) + " in total"
	}
	tab := opts.Title
	if tab == "" {
		tab = "Site archives"
	}
	page, err = webPage("library.html", struct {
		Title, Tab, Summary string
		ZipButtons          bool
		Archives            []libraryEntry
		Live                template.HTML
	}{opts.Title, tab, summary, opts.ZipButtons, entries, liveScript(home, "all", version, "")})
	return page, version, err
}

func archiveCount(n int) string {
	if n == 1 {
		return "1 archive"
	}
	return fmt.Sprintf("%d archives", n)
}

// archivePage is an archive's index.html with the script that follows along
// with the app added.
func archivePage(c Crawl, home, serving, slug string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(c.Archive, "index.html"))
	if err != nil {
		return "", false
	}
	page := string(data)
	script := string(liveScript(home, serving, "", slug))
	if i := strings.LastIndex(strings.ToLower(page), "</body>"); i >= 0 {
		return page[:i] + script + "\n" + page[i:], true
	}
	return strings.TrimRight(page, "\n") + "\n" + script + "\n", true
}

// liveScript is the script that keeps a page in step with the app (see
// files/web/live.js). home is the path of the server's main address; the
// list of archives has a version, and an archive's page has its name.
func liveScript(home, serving, version, archive string) template.HTML {
	js, err := assets.Web("live.js")
	if err != nil {
		return ""
	}
	return template.HTML(fmt.Sprintf(`<script data-home="%s" data-serving="%s" data-version="%s" data-archive="%s">`+"\n%s</script>",
		html.EscapeString(home), html.EscapeString(serving), html.EscapeString(version), html.EscapeString(archive), js))
}

func webPage(name string, data any) (string, error) {
	src, err := assets.Web(name)
	if err != nil {
		return "", err
	}
	t, err := template.New(name).Parse(string(src))
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}

var archivedURLRe = regexp.MustCompile(`\burl="([^"]*)"`)

// archivedURL finds the address that was crawled in an archive's index.html.
func archivedURL(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		return ""
	}
	if m := archivedURLRe.FindSubmatch(data); m != nil {
		return html.UnescapeString(string(m[1]))
	}
	return ""
}

// isOldZip reports whether a file in a crawl folder is a zip file that
// earlier versions of the toolkit made of the archive.
func isOldZip(name string) bool {
	return strings.HasPrefix(name, "webrecorder-") && strings.HasSuffix(name, ".zip")
}

// archiveSize is about how big an archive's zip file is.
func archiveSize(dir string) int64 {
	size := FolderSize(dir)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && !e.IsDir() && isOldZip(e.Name()) {
			size -= info.Size()
		}
	}
	return size
}

// FormatSize formats a number of bytes for people, like 1.2 GB.
func FormatSize(n int64) string {
	const unit = 1000
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "kMGTPE"[exp])
}

func escapePlaceholders(s string) string {
	return strings.NewReplacer("{", `\{`, "}", `\}`).Replace(s)
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
