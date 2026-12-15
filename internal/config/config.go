// Package config reads and writes the toolkit's settings, which live in a
// .env file that is created with default values on first run.
package config

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// FileName is the name of the settings file in the toolkit's folder.
const FileName = ".env"

// Kind is the type of value a setting holds.
type Kind int

const (
	KindBool   Kind = iota
	KindString      // text that can't be empty
	KindText        // text that can be
	KindArgs        // command line options, split like a shell would
	KindPort
	KindURL      // a web address, or empty for the default
	KindPassword // a password, or empty for none; not shown in the app
)

// Setting describes one key in the .env file.
type Setting struct {
	Key     string
	Label   string
	Kind    Kind
	Default string
	Help    string
	Section string
}

// Sections group the settings, in the app and in the .env file.
const (
	SectionCrawling = "Crawling"
	SectionServer   = "Web server"
)

// Sections lists the sections in the order they appear.
var Sections = []string{SectionCrawling, SectionServer}

// Keys for each setting.
const (
	BrowsertrixArgs    = "BROWSERTRIX_ARGS"
	RedirectTemplate   = "REDIRECT_TEMPLATE"
	SkipExistingCrawls = "SKIP_EXISTING_CRAWLS"
	CrawlsDir          = "CRAWLS_DIR"
	ServerPort         = "SERVER_PORT"
	ServerURL          = "SERVER_URL"
	ServerHTTPS        = "SERVER_HTTPS"
	ServerPassword     = "SERVER_PASSWORD"
	ListTitle          = "ARCHIVE_LIST_TITLE"
	ListZipButtons     = "ARCHIVE_LIST_ZIP_BUTTONS"
	ListCount          = "ARCHIVE_LIST_COUNT"
	ListSizes          = "ARCHIVE_LIST_SIZES"
	ListDates          = "ARCHIVE_LIST_DATES"
	BrowsertrixImage   = "BROWSERTRIX_IMAGE"
)

// ServerUsername is the username that goes with the server password.
const ServerUsername = "archive"

// removedKeys are settings from earlier versions that no longer do anything.
// Load takes them out of the .env file.
var removedKeys = []string{"CREATE_ZIP", "ARCHIVE_LIST_SUMMARY"}

// renamedKeys are settings from earlier versions that have a new name (or
// that another setting took over from). Load keeps their values.
var renamedKeys = map[string]string{"ARCHIVE_LIST_SUMMARY": ListCount}

// Settings lists every setting in the order it appears in the app and the
// .env file, section by section.
var Settings = []Setting{
	{
		Key: BrowsertrixArgs, Label: "Crawler options", Kind: KindArgs, Default: "--workers 4 --text",
		Help:    "Command line options for Browsertrix Crawler. See https://crawler.docs.browsertrix.com/user-guide/cli-options/",
		Section: SectionCrawling,
	},
	{
		Key: RedirectTemplate, Label: "Redirect template", Kind: KindBool, Default: "false",
		Help:    "Add redirect.php and .htaccess files to each archive (true or false). When the archive is placed at the webroot of an Apache server with .htaccess enabled, they redirect pages that can't be found into the archive.",
		Section: SectionCrawling,
	},
	{
		Key: SkipExistingCrawls, Label: "Skip existing crawls", Kind: KindBool, Default: "false",
		Help:    "Skip sites that already have a completed crawl in the crawls folder (true or false).",
		Section: SectionCrawling,
	},
	{
		Key: CrawlsDir, Label: "Crawls folder", Kind: KindString, Default: "crawls",
		Help:    "Folder where crawls are saved, relative to this file unless it's an absolute path.",
		Section: SectionCrawling,
	},
	{
		Key: BrowsertrixImage, Label: "Browsertrix image", Kind: KindString, Default: "webrecorder/browsertrix-crawler:latest",
		Help:    "Docker image the crawler is built from. Set a version tag to pin a specific Browsertrix Crawler release.",
		Section: SectionCrawling,
	},
	{
		Key: ServerPort, Label: "Server port", Kind: KindPort, Default: "80",
		Help:    "Port for the web server that serves archives to view in a browser or download as zip files.",
		Section: SectionServer,
	},
	{
		Key: ServerURL, Label: "Server address", Kind: KindURL, Default: "",
		Help:    "The address people use to reach the web server, used in its links. Leave it empty for http://localhost (plus the port). Set it when the toolkit runs on a server, e.g. https://archives.example.com.",
		Section: SectionServer,
	},
	{
		Key: ServerHTTPS, Label: "Automatic HTTPS", Kind: KindBool, Default: "true",
		Help:    "Get a free HTTPS certificate for the server address when it's https:// with a domain name, not localhost or an IP address (true or false). The domain must point to this computer, with ports 80 and 443 open to the internet. Turn it off if a proxy in front of the server handles HTTPS.",
		Section: SectionServer,
	},
	{
		Key: ServerPassword, Label: "Server password", Kind: KindPassword, Default: "",
		Help:    "A password for the web server. When it's set, browsers ask for it before showing any archive, with the username " + ServerUsername + ". Leave it empty to let anyone who can reach the server in.",
		Section: SectionServer,
	},
	{
		Key: ListTitle, Label: "Archive list title", Kind: KindText, Default: "Site archives",
		Help:    "The title of the page that lists every archive, when the web server serves them all. Leave it empty for no title.",
		Section: SectionServer,
	},
	{
		Key: ListZipButtons, Label: "Archive list zip buttons", Kind: KindBool, Default: "true",
		Help:    "Show a Download zip button for each archive on the page that lists them (true or false). Turning them off hides the buttons, but each zip file can still be downloaded from its own address.",
		Section: SectionServer,
	},
	{
		Key: ListCount, Label: "Archive list count", Kind: KindBool, Default: "true",
		Help:    "Show how many archives there are under the title of the page that lists them (true or false).",
		Section: SectionServer,
	},
	{
		Key: ListSizes, Label: "Archive list sizes", Kind: KindBool, Default: "true",
		Help:    "Show the size of each archive on the page that lists them, and their total size under its title (true or false).",
		Section: SectionServer,
	},
	{
		Key: ListDates, Label: "Archive list dates", Kind: KindBool, Default: "true",
		Help:    "Show when each archive was crawled on the page that lists them (true or false).",
		Section: SectionServer,
	},
}

// Lookup returns the definition of a setting.
func Lookup(key string) (Setting, bool) {
	for _, s := range Settings {
		if s.Key == key {
			return s, true
		}
	}
	return Setting{}, false
}

// Config is the loaded contents of the .env file.
type Config struct {
	Dir    string // the toolkit's folder, which holds .env
	Path   string // full path of the .env file
	values map[string]string
}

// Load reads dir/.env, creating it with default values if it doesn't exist.
// created reports whether the file was just made. Settings missing from an
// existing file are appended to it with their default values.
func Load(dir string) (cfg *Config, created bool, err error) {
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, false, err
	}
	cfg = &Config{Dir: dir, Path: filepath.Join(dir, FileName), values: map[string]string{}}

	data, err := os.ReadFile(cfg.Path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, false, err
		}
		for _, s := range Settings {
			cfg.values[s.Key] = s.Default
		}
		cfg.importArchiveINI()
		if err := cfg.Save(); err != nil {
			return nil, false, fmt.Errorf("creating %s: %w", cfg.Path, err)
		}
		return cfg, true, nil
	case err != nil:
		return nil, false, err
	}

	parsed := parse(string(data))
	for old, key := range renamedKeys {
		if v, ok := parsed[old]; ok {
			if _, set := parsed[key]; !set {
				parsed[key] = v
			}
		}
	}
	for _, s := range Settings {
		v, ok := parsed[s.Key]
		if !ok {
			v = s.Default
		}
		cfg.values[s.Key] = v
	}
	// Add missing settings, take out removed ones and lay out a file the
	// toolkit made as this version would. Save leaves the file alone if
	// there's nothing to change.
	if err := cfg.Save(); err != nil {
		return nil, false, err
	}
	return cfg, false, nil
}

// Get returns a setting's raw value.
func (c *Config) Get(key string) string {
	return c.values[key]
}

// Bool returns a boolean setting, falling back to its default if the value in
// the file can't be understood.
func (c *Config) Bool(key string) bool {
	if b, ok := ParseBool(c.values[key]); ok {
		return b
	}
	s, _ := Lookup(key)
	b, _ := ParseBool(s.Default)
	return b
}

// Args returns a command line options setting split into arguments.
func (c *Config) Args(key string) ([]string, error) {
	args, err := SplitArgs(c.values[key])
	if err != nil {
		return nil, fmt.Errorf("%s in %s: %w", key, FileName, err)
	}
	return args, nil
}

// CrawlsDir returns the absolute path of the crawls folder.
func (c *Config) CrawlsDir() string {
	dir := strings.TrimSpace(c.values[CrawlsDir])
	if dir == "" {
		dir = "crawls"
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(c.Dir, dir)
	}
	return filepath.Clean(dir)
}

// StateDir returns the folder that holds the crawl queue and history.
func (c *Config) StateDir() string {
	return filepath.Join(c.Dir, ".toolkit")
}

// ServerPort returns the web server's port.
func (c *Config) ServerPort() int {
	if p, err := strconv.Atoi(strings.TrimSpace(c.values[ServerPort])); err == nil && p > 0 && p < 65536 {
		return p
	}
	return 80
}

// ServerURL returns the web server's address for links, without a trailing
// slash.
func (c *Config) ServerURL() string {
	if u := strings.TrimRight(strings.TrimSpace(c.values[ServerURL]), "/"); u != "" {
		return u
	}
	if p := c.ServerPort(); p != 80 {
		return "http://localhost:" + strconv.Itoa(p)
	}
	return "http://localhost"
}

// ServerTLS returns the domain name the web server gets an HTTPS certificate
// for, and the port it serves HTTPS on, when it does (see ServerHTTPS).
func (c *Config) ServerTLS() (host string, port int, ok bool) {
	if !c.Bool(ServerHTTPS) {
		return "", 0, false
	}
	u, err := url.Parse(c.ServerURL())
	if err != nil || u.Scheme != "https" || !PublicDomain(u.Hostname()) {
		return "", 0, false
	}
	port = 443
	if p := u.Port(); p != "" {
		if port, err = strconv.Atoi(p); err != nil || port < 1 || port > 65535 || port == 80 {
			return "", 0, false
		}
	}
	return strings.ToLower(u.Hostname()), port, true
}

// PublicDomain reports whether a host name is a domain name that a public
// certificate can be had for: not localhost, an IP address, or a name that
// only works on a local network.
func PublicDomain(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" || !strings.Contains(host, ".") || net.ParseIP(host) != nil {
		return false
	}
	for _, local := range []string{".localhost", ".local", ".internal", ".home.arpa", ".lan"} {
		if strings.HasSuffix(host, local) {
			return false
		}
	}
	return true
}

// BrowsertrixImage returns the base image for the crawler.
func (c *Config) BrowsertrixImage() string {
	if img := strings.TrimSpace(c.values[BrowsertrixImage]); img != "" {
		return img
	}
	s, _ := Lookup(BrowsertrixImage)
	return s.Default
}

// Set validates and stores a setting, then saves the file.
func (c *Config) Set(key, value string) error {
	s, ok := Lookup(key)
	if !ok {
		return fmt.Errorf("unknown setting %s", key)
	}
	value = strings.TrimSpace(value)
	switch s.Kind {
	case KindBool:
		b, ok := ParseBool(value)
		if !ok {
			return fmt.Errorf("%s must be true or false", s.Label)
		}
		value = strconv.FormatBool(b)
	case KindPort:
		p, err := strconv.Atoi(value)
		if err != nil || p < 1 || p > 65535 {
			return fmt.Errorf("%s must be a number from 1 to 65535", s.Label)
		}
	case KindArgs:
		if _, err := SplitArgs(value); err != nil {
			return fmt.Errorf("%s: %w", s.Label, err)
		}
	case KindString:
		if value == "" {
			return fmt.Errorf("%s can't be empty", s.Label)
		}
	case KindPassword:
		if len(value) > 72 {
			return fmt.Errorf("%s can be at most 72 characters long", s.Label)
		}
	case KindURL:
		if value != "" {
			u, err := url.Parse(value)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return fmt.Errorf("%s must start with http:// or https://, or be empty", s.Label)
			}
		}
	}
	old := c.values[key]
	c.values[key] = value
	if err := c.Save(); err != nil {
		c.values[key] = old
		return err
	}
	return nil
}

// fileHeader starts a .env file the toolkit made.
var fileHeader = []string{
	"# Site Archiving Toolkit settings",
	"#",
	"# This file was created with the default settings. Edit the values here or",
	"# in the app (press s to open its settings). Delete this file to go back to",
	"# the defaults.",
	"# Values that contain spaces should be wrapped in double quotes.",
}

// sectionLine starts a section of the .env file.
func sectionLine(name string) string {
	line := "# ---- " + name + " "
	return line + strings.Repeat("-", max(4, 78-len(line)))
}

// Save writes the settings to the .env file, if they've changed. A file the
// toolkit made is laid out afresh: the settings section by section, each
// with its help above it, then anything else in the file (the user's own
// comments and settings). A line the user wrote for a setting is kept as
// it is unless the value changed. In other files, settings are updated in
// place and missing ones are added at the end.
func (c *Config) Save() error {
	var lines []string
	old, err := os.ReadFile(c.Path)
	switch {
	case err == nil:
		lines = strings.Split(strings.TrimRight(strings.ReplaceAll(string(old), "\r\n", "\n"), "\n"), "\n")
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	lines = dropRemovedKeys(lines)
	if len(strings.TrimSpace(strings.Join(lines, ""))) == 0 || slices.Contains(lines, fileHeader[0]) {
		lines = c.layout(lines)
	} else {
		lines = c.updateInPlace(lines)
	}
	data := []byte(strings.Join(lines, "\n") + "\n")
	if bytes.Equal(data, old) {
		return nil
	}
	tmp := c.Path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, c.Path)
}

// layout lays out a file the toolkit made, keeping the lines in it that
// aren't the toolkit's (see Save). The comments right above a setting are
// taken to be its help, and the comments from the header's first line on
// the header.
func (c *Config) layout(old []string) []string {
	raw := map[string]string{} // lines for settings whose values haven't changed
	var extra, pending []string
	header := false
	for _, line := range old {
		t := strings.TrimSpace(line)
		if t == fileHeader[0] {
			header = true
		}
		if header && strings.HasPrefix(t, "#") {
			continue
		}
		header = false
		switch {
		case t == "":
			extra = append(append(extra, pending...), "")
			pending = nil
		case strings.HasPrefix(t, "# ---- "):
			// a section's line
		case strings.HasPrefix(t, "#"):
			pending = append(pending, line)
		default:
			key, value, ok := parseLine(line)
			if _, known := Lookup(key); ok && known {
				pending = nil // its help
				if value == c.values[key] {
					raw[key] = line
				}
				continue
			}
			extra = append(append(extra, pending...), line)
			pending = nil
		}
	}
	extra = append(extra, pending...)

	lines := slices.Clone(fileHeader)
	for _, section := range Sections {
		lines = append(lines, "", sectionLine(section))
		for _, s := range Settings {
			if s.Section != section {
				continue
			}
			lines = append(lines, "")
			for _, l := range wrap(s.Help, 78) {
				lines = append(lines, "# "+l)
			}
			if line, ok := raw[s.Key]; ok {
				lines = append(lines, line)
			} else {
				lines = append(lines, s.Key+"="+quote(c.values[s.Key]))
			}
		}
	}
	// Then the rest, without runs of blank lines.
	lines = append(lines, "")
	for _, line := range extra {
		if strings.TrimSpace(line) != "" || strings.TrimSpace(lines[len(lines)-1]) != "" {
			lines = append(lines, line)
		}
	}
	for strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// updateInPlace updates the settings in a file the user wrote, adding
// missing ones at the end.
func (c *Config) updateInPlace(lines []string) []string {
	written := map[string]bool{}
	for i, line := range lines {
		key, value, ok := parseLine(line)
		if !ok {
			continue
		}
		if _, known := Lookup(key); known {
			// Leave lines the user wrote alone unless the value changed.
			if value != c.values[key] {
				lines[i] = key + "=" + quote(c.values[key])
			}
			written[key] = true
		}
	}
	for _, s := range Settings {
		if written[s.Key] {
			continue
		}
		lines = append(lines, "")
		for _, l := range wrap(s.Help, 78) {
			lines = append(lines, "# "+l)
		}
		lines = append(lines, s.Key+"="+quote(c.values[s.Key]))
	}
	return lines
}

// dropRemovedKeys takes lines for settings that no longer exist out of the
// file, along with the comment and blank line written above them.
func dropRemovedKeys(lines []string) []string {
	var out []string
	for _, line := range lines {
		key, _, ok := parseLine(line)
		if !ok || !slices.Contains(removedKeys, key) {
			out = append(out, line)
			continue
		}
		for len(out) > 0 && strings.HasPrefix(strings.TrimSpace(out[len(out)-1]), "#") {
			out = out[:len(out)-1]
		}
		if len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
			out = out[:len(out)-1]
		}
	}
	return out
}

// importArchiveINI copies settings from the previous version's archive.ini
// file when there is one next to the new .env file.
func (c *Config) importArchiveINI() {
	data, err := os.ReadFile(filepath.Join(c.Dir, "archive.ini"))
	if err != nil {
		return
	}
	names := map[string]string{
		"browsertrix_parameters":        BrowsertrixArgs,
		"browsertrix_redirect_template": RedirectTemplate,
		"skip_existing_crawls":          SkipExistingCrawls,
	}
	for oldKey, value := range parse(string(data)) {
		key, ok := names[oldKey]
		if !ok {
			continue
		}
		if s, _ := Lookup(key); s.Kind == KindBool {
			b, ok := ParseBool(value)
			if !ok {
				continue
			}
			value = strconv.FormatBool(b)
		}
		c.values[key] = value
	}
}

// wrap breaks text into lines of at most width characters.
func wrap(text string, width int) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		if line != "" && len(line)+1+len(word) > width {
			lines = append(lines, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

// ParseBool accepts the usual spellings of true and false, in any case.
func ParseBool(s string) (value, ok bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "yes", "y", "on", "1":
		return true, true
	case "false", "no", "n", "off", "0":
		return false, true
	}
	return false, false
}

func parse(data string) map[string]string {
	values := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		if key, value, ok := parseLine(sc.Text()); ok {
			values[key] = value
		}
	}
	return values
}

func parseLine(line string) (key, value string, ok bool) {
	s := strings.TrimSpace(line)
	if s == "" || strings.HasPrefix(s, "#") {
		return "", "", false
	}
	s = strings.TrimPrefix(s, "export ")
	key, value, found := strings.Cut(s, "=")
	if !found {
		return "", "", false
	}
	key = strings.TrimSpace(key)
	if key == "" || strings.ContainsAny(key, " \t") {
		return "", "", false
	}
	return key, unquote(strings.TrimSpace(value)), true
}

func unquote(v string) string {
	if len(v) < 2 {
		return v
	}
	switch {
	case v[0] == '\'' && v[len(v)-1] == '\'':
		return v[1 : len(v)-1]
	case v[0] == '"' && v[len(v)-1] == '"':
		inner := v[1 : len(v)-1]
		var b strings.Builder
		for i := 0; i < len(inner); i++ {
			if inner[i] == '\\' && i+1 < len(inner) && (inner[i+1] == '"' || inner[i+1] == '\\') {
				i++
			}
			b.WriteByte(inner[i])
		}
		return b.String()
	}
	return v
}

func quote(v string) string {
	if v != "" && !strings.ContainsAny(v, " \t\"'#\\$`=") {
		return v
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v) + `"`
}
