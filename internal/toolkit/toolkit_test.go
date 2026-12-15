package toolkit

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
)

// Expected values come from the shell version's normalize_url, so crawls made
// by either version are recognized by "skip existing crawls".
func TestNormalizeURLMatchesShellVersion(t *testing.T) {
	cases := map[string]string{
		"https://example.com":                          "example.com",
		"https://example.com/":                         "example.com",
		"http://example.com/blog/":                     "example.com-blog",
		"https://example.com:8080/a/b?x=1&y=2":         "example.com-8080-a-b-x=1&y=2",
		"https://example.com/path with space/":         "example.com-path-with-space",
		"https://sub.example.com/~user/page.html#frag": "sub.example.com-~user-page.html#frag",
		"https://example.com//double//slash":           "example.com-double-slash",
		"https://EXAMPLE.com/Caps":                     "EXAMPLE.com-Caps",
		`https://example.com/a|b*c"d<e>f`:              "example.com-a-b-c-d-e-f",
	}
	for in, want := range cases {
		if got := NormalizeURL(in); got != want {
			t.Errorf("NormalizeURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseURLs(t *testing.T) {
	got := ParseURLs("example.com\n  https://example.org/blog  HTTP://Example.net\nhello ftp://x.com https://example.org/blog http://intranet/")
	want := []struct {
		url string
		ok  bool
	}{
		{"https://example.com", true},
		{"https://example.org/blog", true},
		{"http://Example.net", true},
		{"", false}, // hello
		{"", false}, // ftp
		// the duplicate of example.org/blog is dropped
		{"http://intranet/", true},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d results, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if (got[i].Err == nil) != w.ok {
			t.Errorf("%q: err = %v, want ok=%v", got[i].Input, got[i].Err, w.ok)
		}
		if w.ok && got[i].URL != w.url {
			t.Errorf("%q: URL = %q, want %q", got[i].Input, got[i].URL, w.url)
		}
	}
}

func TestShellQuoteRoundTrip(t *testing.T) {
	for _, s := range []string{"", "plain", "it's", "a b", `"x"`, `$(rm -rf /)`, "back\\slash", "'''"} {
		if got := shellUnquote(shellQuote(s)); got != s {
			t.Errorf("round trip of %q gave %q", s, got)
		}
	}
}

// The runner sources job files with bash, so check that bash reads back
// exactly what was written.
func TestJobFileIsReadableByBash(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	dir := t.TempDir()
	cfg, _, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set(config.BrowsertrixArgs, `--exclude "+*.example.com/*" 'a b' it\'s`); err != nil {
		t.Fatal(err)
	}
	u := "https://example.com/?a=1&b='2' $(echo nope)"
	if err := Enqueue(cfg, []ParsedURL{{URL: u, Name: NormalizeURL(u)}}); err != nil {
		t.Fatal(err)
	}
	jobs := Queue(cfg)
	if len(jobs) != 1 || jobs[0].URL != u {
		t.Fatalf("Queue() = %+v", jobs)
	}
	out, err := exec.Command("bash", "-c", `source "$1"; printf '%s\n' "$JOB_URL" "$REDIRECT_TEMPLATE" "${BROWSERTRIX_ARGS[@]}"`, "bash", jobs[0].File).CombinedOutput()
	if err != nil {
		t.Fatalf("bash: %v\n%s", err, out)
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	want := []string{u, "false", "--exclude", "+*.example.com/*", "a b", "it's"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("bash read %q, want %q", got, want)
	}
}

func TestRemoveJob(t *testing.T) {
	cfg, _, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := Enqueue(cfg, ParseURLs("a.com b.com")); err != nil {
		t.Fatal(err)
	}
	jobs := Queue(cfg)
	if len(jobs) != 2 {
		t.Fatalf("Queue() = %+v", jobs)
	}
	if err := RemoveJob(jobs[0]); err != nil {
		t.Fatal(err)
	}
	if left := Queue(cfg); len(left) != 1 || left[0].URL != "https://b.com" {
		t.Errorf("after removing a.com: %+v", left)
	}
	if err := RemoveJob(jobs[0]); err == nil || !strings.Contains(err.Error(), "already started") {
		t.Errorf("removing it again: %v", err)
	}
}

func TestPosixTZ(t *testing.T) {
	cases := []struct {
		offset int
		want   string
	}{
		{0, "<LOCAL>-0"},
		{-6 * 3600, "<LOCAL>6"},
		{5*3600 + 30*60, "<LOCAL>-5:30"},
		{-(3*3600 + 30*60), "<LOCAL>3:30"},
	}
	for _, c := range cases {
		tm := time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("x", c.offset))
		if got := posixTZ(tm); got != c.want {
			t.Errorf("offset %d: got %q, want %q", c.offset, got, c.want)
		}
	}
}

func TestListCrawls(t *testing.T) {
	cfg, _, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	crawls := cfg.CrawlsDir()
	for _, d := range []string{
		"2026-01-02T030405-example.com/webrecorder",
		"INCOMPLETE-2026-02-02T030405-example.org/webrecorder",
		"something-else",
		".hidden",
		"1771000000",
		"1772000000-example.net-blog",
		"INCOMPLETE-1773000000-failed.example",
	} {
		if err := os.MkdirAll(filepath.Join(crawls, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(crawls, "2026-01-02T030405-example.com/webrecorder/index.html"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(crawls, "1771000000", URLFile), []byte("https://example.info/\n"), 0o644)
	_ = os.WriteFile(filepath.Join(crawls, "1772000000-example.net-blog/index.html"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(crawls, "1772000000-example.net-blog", URLFile), []byte("https://example.net/blog/\n"), 0o644)
	if err := os.MkdirAll(cfg.StateDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(HistoryFile(cfg), []byte("2026-01-02T03:05:00-0600\tcomplete\thttps://example.com/\t2026-01-02T030405-example.com\n"), 0o644)

	list, err := ListCrawls(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 6 {
		t.Fatalf("got %d crawls: %+v", len(list), list)
	}
	byFolder := map[string]Crawl{}
	for _, c := range list {
		byFolder[c.Folder] = c
	}
	c := byFolder["2026-01-02T030405-example.com"]
	if c.Site != "example.com" || !c.HasArchive || c.Incomplete || c.URL != "https://example.com/" || c.Result != "complete" {
		t.Errorf("unexpected crawl %+v", c)
	}
	if c := byFolder["INCOMPLETE-2026-02-02T030405-example.org"]; !c.Incomplete || c.Site != "example.org" || c.HasArchive || c.ID() != "2026-02-02T030405-example.org" {
		t.Errorf("unexpected crawl %+v", c)
	}
	// Folders named after the time in seconds and the site, with the exact
	// address in them.
	if c := byFolder["1772000000-example.net-blog"]; c.Site != "example.net/blog" || c.URL != "https://example.net/blog/" || !c.HasArchive || c.Incomplete || !c.Time.Equal(time.Unix(1772000000, 0)) {
		t.Errorf("unexpected crawl %+v", c)
	}
	// Without the address, the site comes from the folder name.
	if c := byFolder["INCOMPLETE-1773000000-failed.example"]; c.Site != "failed.example" || !c.Incomplete || c.HasArchive || c.ID() != "1773000000-failed.example" || !c.Time.Equal(time.Unix(1773000000, 0)) {
		t.Errorf("unexpected crawl %+v", c)
	}
	// Folders named only after the time.
	if c := byFolder["1771000000"]; c.Site != "example.info" || c.Incomplete || !c.Time.Equal(time.Unix(1771000000, 0)) {
		t.Errorf("unexpected crawl %+v", c)
	}
	// Newest first: the folder without a timestamp uses its modification time.
	var order []string
	for _, c := range list {
		order = append(order, c.Folder)
	}
	want := []string{"something-else", "INCOMPLETE-1773000000-failed.example", "1772000000-example.net-blog", "1771000000", "INCOMPLETE-2026-02-02T030405-example.org", "2026-01-02T030405-example.com"}
	if !reflect.DeepEqual(order, want) {
		t.Errorf("order = %q, want %q", order, want)
	}
}

func TestFormatLogLines(t *testing.T) {
	line := `{"timestamp":"2026-12-10T20:53:43.590Z","logLevel":"info","context":"crawlStatus","message":"Crawl statistics","details":{"crawled":3,"total":10,"pending":1,"failed":0}}`
	got, level := FormatBrowsertrixLine(line)
	if !strings.HasSuffix(got, "3 of 10 pages crawled, 1 pending, 0 failed") || level != LevelInfo {
		t.Errorf("got %q (%v)", got, level)
	}
	got, level = FormatBrowsertrixLine(`{"timestamp":"2026-12-10T20:53:43.590Z","logLevel":"error","context":"worker","message":"Page load failed","details":{"page":"https://x.com/"}}`)
	if !strings.HasSuffix(got, "Page load failed  https://x.com/") || level != LevelError {
		t.Errorf("got %q (%v)", got, level)
	}
	if got, _ := FormatBrowsertrixLine("plain text"); got != "plain text" {
		t.Errorf("got %q", got)
	}
}

func TestTailLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log")
	var b strings.Builder
	for i := 0; i < 100; i++ {
		b.WriteString("line\r\n")
	}
	b.WriteString("progress 10%\rprogress 50%\x1b[0m\n")
	_ = os.WriteFile(path, []byte(b.String()), 0o644)
	got := TailLines(path, 3)
	want := []string{"line", "line", "progress 50%"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"2026-12-10T145342-example.com":  "2026-12-10T145342-example.com",
		"INCOMPLETE-2026-12-10T145342-x": "INCOMPLETE-2026-12-10T145342-x",
	}
	for folder, want := range cases {
		if got := Slug(folder); got != want {
			t.Errorf("Slug(%q) = %q, want %q", folder, got, want)
		}
	}
	// Folder names that can't be used in a link as they are get a suffix that
	// tells them apart.
	for _, folder := range []string{"my old crawl", "my-old-crawl#", "###", "status.json", "2026-12-10T145342-site.zip"} {
		got := Slug(folder)
		if unsafeFileChars.MatchString(got) || got == folder || strings.HasSuffix(got, ".zip") || strings.HasPrefix(got, "-") {
			t.Errorf("Slug(%q) = %q", folder, got)
		}
	}
	if Slug("my old crawl") == Slug("my-old-crawl#") {
		t.Errorf("two folders have the same slug")
	}
	if got := ZipName("2026-12-10T145342-example.com"); got != "2026-12-10T145342-example.com.zip" {
		t.Errorf("ZipName = %q", got)
	}
}

// makeCrawl makes a finished crawl folder with an archive, in the current
// layout or, if old is set, the one earlier versions used.
func makeCrawl(t *testing.T, cfg *config.Config, folder string, old bool) string {
	t.Helper()
	dir := filepath.Join(cfg.CrawlsDir(), folder)
	archive := dir
	if old {
		archive = filepath.Join(dir, oldArchiveDir)
	}
	files := map[string]string{
		"index.html":   `<script src="replay/ui.js"></script>` + "\n" + `<replay-web-page source="x.wacz" url="https://example.com/?a=1&amp;b=2"></replay-web-page>` + "\n",
		"x.wacz":       "wacz",
		"replay/ui.js": "ui",
		".htaccess":    "deny",
		"redirect.php": "<?php",
	}
	for name, body := range files {
		path := filepath.Join(archive, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(dir, LogFile), []byte("log\n"), 0o644)
	return dir
}

func TestFlattenCrawls(t *testing.T) {
	cfg, _, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := makeCrawl(t, cfg, "2026-01-01T000000-old.com", true)
	_ = os.WriteFile(filepath.Join(old, "webrecorder-old.com-2026-01-01T000000.zip"), []byte("zip"), 0o644)
	running := makeCrawl(t, cfg, "INCOMPLETE-2026-01-02T000000-running.com", true)
	current := makeCrawl(t, cfg, "2026-01-03T000000-new.com", false)

	FlattenCrawls(cfg)

	for _, name := range []string{"index.html", "x.wacz", "replay/ui.js", ".htaccess", "redirect.php", LogFile, "webrecorder-old.com-2026-01-01T000000.zip"} {
		if !exists(filepath.Join(old, name)) {
			t.Errorf("%s wasn't moved up", name)
		}
	}
	if exists(filepath.Join(old, oldArchiveDir)) {
		t.Errorf("the empty webrecorder folder is still there")
	}
	if !exists(filepath.Join(running, oldArchiveDir, "index.html")) {
		t.Errorf("an incomplete crawl was moved")
	}
	if !exists(filepath.Join(current, "x.wacz")) {
		t.Errorf("a crawl in the current layout changed")
	}

	list, err := ListCrawls(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		want := c.Path
		if c.Incomplete {
			want = filepath.Join(c.Path, oldArchiveDir)
		}
		if c.Archive != want || !c.HasArchive {
			t.Errorf("%s: archive at %q, want %q", c.Folder, c.Archive, want)
		}
	}
}

// caddyRoutes returns the routes in a Caddy configuration.
func caddyRoutes(t *testing.T, conf object) []any {
	t.Helper()
	data, err := json.Marshal(conf)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Apps struct {
			HTTP struct {
				Servers map[string]struct {
					Routes []any `json:"routes"`
				} `json:"servers"`
			} `json:"http"`
		} `json:"apps"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	return parsed.Apps.HTTP.Servers["toolkit"].Routes
}

// routeFor returns the first route whose path matcher has this path, as JSON.
func routeFor(t *testing.T, routes []any, path string) string {
	t.Helper()
	for _, r := range routes {
		data, _ := json.Marshal(r)
		var route struct {
			Match []struct {
				Path []string `json:"path"`
			} `json:"match"`
		}
		_ = json.Unmarshal(data, &route)
		for _, m := range route.Match {
			for _, p := range m.Path {
				if p == path {
					return string(data)
				}
			}
		}
	}
	return ""
}

func TestServerConfig(t *testing.T) {
	cfg, _, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	makeCrawl(t, cfg, "2026-01-01T000000-a.com", false)
	makeCrawl(t, cfg, "2026-01-02T000000-{b}.com", true)
	makeCrawl(t, cfg, "INCOMPLETE-2026-01-03T000000-c.com", false)
	crawls, err := ListCrawls(cfg)
	if err != nil {
		t.Fatal(err)
	}
	b := Slug("2026-01-02T000000-{b}.com")

	// Serving everything: the list of archives, and each finished archive.
	conf, err := caddyConfig(cfg, serverSettings{All: true}, "", crawls)
	if err != nil {
		t.Fatal(err)
	}
	routes := caddyRoutes(t, conf)
	library := routeFor(t, routes, "/")
	for _, want := range []string{"2 archives", `\u003cspan class=\"host\"\u003eexample.com\u003c/span\u003e/?a=1\u0026amp;b=2`, `title=\"https://example.com/?a=1\u0026amp;b=2\"`, `href=\"2026-01-01T000000-a.com/\"`, `href=\"2026-01-01T000000-a.com.zip\"`, `data-serving=\"all\"`} {
		if !strings.Contains(library, want) {
			t.Errorf("the list of archives is missing %s:\n%s", want, library)
		}
	}
	if strings.Contains(library, "c.com") {
		t.Errorf("the list of archives has an incomplete crawl")
	}
	if r := routeFor(t, routes, "/status.json"); !strings.Contains(r, `\"serving\":\"all\"`) || !strings.Contains(r, `\"archives\":[\"`+b+`\",\"2026-01-01T000000-a.com\"]`) {
		t.Errorf("status.json route: %s", r)
	}
	if r := routeFor(t, routes, "/2026-01-01T000000-a.com.zip"); !strings.Contains(r, `"ARCHIVE_DIR":"/crawls/2026-01-01T000000-a.com"`) {
		t.Errorf("zip route: %s", r)
	}
	// {b} isn't a Caddy placeholder, and the old layout is served from the
	// folder inside the crawl.
	if r := routeFor(t, routes, "/"+b+"/*"); !strings.Contains(r, `"root":"/crawls/2026-01-02T000000-\\{b\\}.com/webrecorder"`) {
		t.Errorf("file route: %s", r)
	}
	page := routeFor(t, routes, "/2026-01-01T000000-a.com/")
	if !strings.Contains(page, "replay-web-page") || !strings.Contains(page, `data-home=\"/\"`) {
		t.Errorf("archive page route: %s", page)
	}
	if r := routeFor(t, routes, "/"+Slug("INCOMPLETE-2026-01-03T000000-c.com")+"/*"); r != "" {
		t.Errorf("an incomplete crawl is served: %s", r)
	}
	if r := routeFor(t, routes, "/*"); !strings.Contains(r, "404") {
		t.Errorf("no not-found page under the token: %s", r)
	}

	// Serving one archive: the main address goes to it, and the others aren't
	// there.
	conf, _ = caddyConfig(cfg, serverSettings{Folder: "2026-01-02T000000-{b}.com"}, "", crawls)
	routes = caddyRoutes(t, conf)
	if r := routeFor(t, routes, "/"); !strings.Contains(r, `"Location":["`+b+`/"]`) {
		t.Errorf("main address: %s", r)
	}
	if r := routeFor(t, routes, "/status.json"); !strings.Contains(r, `\"serving\":\"`+b+`\"`) {
		t.Errorf("status.json route: %s", r)
	}
	if r := routeFor(t, routes, "/2026-01-01T000000-a.com/*"); r != "" {
		t.Errorf("an archive that isn't being served is there: %s", r)
	}
	if r := routeFor(t, routes, "/"+b+".zip"); r == "" {
		t.Errorf("the served archive has no zip route")
	}

	// Nothing has been served yet: everything is "not found".
	conf, _ = caddyConfig(cfg, serverSettings{}, "", crawls)
	if r := routeFor(t, caddyRoutes(t, conf), "/"); r != "" {
		t.Errorf("the main address is there before anything was served: %s", r)
	}
}

func TestServerStateLinks(t *testing.T) {
	cfg, _, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := Crawl{Folder: "2026-01-01T000000-a.com", HasArchive: true}
	b := Crawl{Folder: "2026-01-02T000000-b.com", HasArchive: true}
	failed := Crawl{Folder: "INCOMPLETE-2026-01-03T000000-c.com", Incomplete: true}

	all := ServerState{Running: true, Dir: cfg.Dir, All: true}
	if got := all.Home(cfg); got != "http://localhost/" {
		t.Errorf("Home = %q", got)
	}
	if l, ok := all.Links(cfg, a); !ok || l.Archive != "http://localhost/2026-01-01T000000-a.com/" || l.Zip != "http://localhost/2026-01-01T000000-a.com.zip" {
		t.Errorf("Links = %+v, %v", l, ok)
	}
	if _, ok := all.Links(cfg, failed); ok {
		t.Errorf("a failed crawl has links")
	}

	one := ServerState{Running: true, Dir: cfg.Dir, Folder: a.Folder}
	if !one.Serves(cfg, a) || one.Serves(cfg, b) || !one.ServingOnly(cfg, a.Folder) || one.ServingAll(cfg) {
		t.Errorf("serving one archive: %+v", one)
	}
	other := ServerState{Running: true, Dir: "/elsewhere", All: true}
	if other.Serves(cfg, a) || other.Home(cfg) != "" {
		t.Errorf("a server for another folder serves this one's crawls")
	}
}

func TestServerPassword(t *testing.T) {
	cfg, _, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := writeServerSettings(cfg, serverSettings{All: true}); err != nil {
		t.Fatal(err)
	}
	conf := func() string {
		t.Helper()
		if _, err := writeServerConfig(cfg); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(serverConfigFile(cfg))
		return string(data)
	}
	if strings.Contains(conf(), "authentication") {
		t.Errorf("a password is asked for when none is set")
	}

	if err := cfg.Set(config.ServerPassword, "hunter2"); err != nil {
		t.Fatal(err)
	}
	first := conf()
	if !strings.Contains(first, `"handler": "authentication"`) || !strings.Contains(first, `"username": "archive"`) || strings.Contains(first, "hunter2") {
		t.Errorf("caddy.json with a password:\n%s", first)
	}
	saved, _ := readServerSettings(cfg)
	if bcrypt.CompareHashAndPassword([]byte(saved.PasswordHash), []byte("hunter2")) != nil {
		t.Errorf("the saved hash doesn't match the password")
	}
	// The hash is kept while the password stays the same, so the
	// configuration doesn't change (and the server isn't reloaded).
	if changed, _ := writeServerConfig(cfg); changed {
		t.Errorf("the configuration changed without the password changing")
	}
	_ = cfg.Set(config.ServerPassword, "something else")
	if conf() == first {
		t.Errorf("the configuration didn't change with the password")
	}
	if err := cfg.Set(config.ServerPassword, strings.Repeat("x", 73)); err == nil {
		t.Errorf("a password too long for bcrypt was accepted")
	}
}

func TestArchivePage(t *testing.T) {
	dir := t.TempDir()
	c := Crawl{Archive: dir}
	_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html><body><p>x</p></BODY></html>"), 0o644)
	page, ok := archivePage(c, "/", "all", "a")
	if !ok || !strings.Contains(page, "<p>x</p><script data-home=\"/\" data-serving=\"all\"") || !strings.HasSuffix(page, "</BODY></html>") {
		t.Errorf("page = %q", page)
	}
	_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte("<replay-web-page></replay-web-page>\n"), 0o644)
	if page, _ := archivePage(c, "/", "all", "a"); !strings.HasPrefix(page, "<replay-web-page></replay-web-page>\n<script") {
		t.Errorf("page = %q", page)
	}
}

func TestSiteName(t *testing.T) {
	for url, want := range map[string][2]string{
		"https://example.com/":            {"example.com", ""},
		"https://example.com":             {"example.com", ""},
		"http://example.com:8080/blog/":   {"example.com:8080", "/blog"},
		"https://example.com/a/b?c=1&d=2": {"example.com", "/a/b?c=1&d=2"},
		"https://example.com?c=1":         {"example.com", "?c=1"},
		"example.com":                     {"example.com", ""},
	} {
		if host, rest := SiteNameParts(url); host != want[0] || rest != want[1] || SiteName(url) != want[0]+want[1] {
			t.Errorf("SiteNameParts(%q) = %q, %q, want %q", url, host, rest, want)
		}
	}
}

func TestLibraryOptions(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "x.wacz"), []byte("12345"), 0o644)
	when := time.Date(2026, 12, 10, 14, 53, 42, 0, time.Local)
	crawls := []Crawl{
		{Folder: "1797000000-example.com-blog", Site: "example.com/blog", URL: "https://example.com/blog/", Time: when, Archive: dir, HasArchive: true},
		{Folder: "1796000000", Site: "1796000000", Time: when, Archive: dir, HasArchive: true, Result: "finished with errors"},
	}
	all := listOptions{Title: "Site archives", ZipButtons: true, Count: true, Sizes: true, Dates: true}
	page, version, err := libraryPage("/", crawls, all)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<title>Site archives</title>", "<h1>Site archives</h1>", `class="summary">2 archives · 10 B<`, "Download zip",
		// Each archive is named after its address, with the domain name set apart.
		`title="https://example.com/blog/"`, `<span class="host">example.com</span>/blog</div>`,
		`<div class="meta">Dec 10, 2026 2:53 PM · 5 B</div>`,
		// One with no address known goes by its folder's name.
		`<span class="host">1796000000</span></div>`, `<div class="meta">Dec 10, 2026 2:53 PM · 5 B · finished with errors</div>`} {
		if !strings.Contains(page, want) {
			t.Errorf("default page is missing %q:\n%s", want, page)
		}
	}
	if strings.Contains(page, "updates by itself") || strings.Contains(page, "<footer>") {
		t.Errorf("the page still has its footer")
	}

	page, version2, err := libraryPage("/", crawls, listOptions{Title: "Bob's <archives>"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<title>Bob&#39;s &lt;archives&gt;</title>", "<h1>Bob&#39;s &lt;archives&gt;</h1>",
		`<span class="host">example.com</span>/blog</div>`, `<div class="meta">finished with errors</div>`} {
		if !strings.Contains(page, want) {
			t.Errorf("custom title: page is missing %q", want)
		}
	}
	for _, unwanted := range []string{`class="summary"`, "Download zip", `class="download"`, "Dec 10", " B<", " B ·"} {
		if strings.Contains(page, unwanted) {
			t.Errorf("hidden parts: page still has %q", unwanted)
		}
	}
	if strings.Count(page, `class="meta"`) != 1 {
		t.Errorf("an archive with nothing to say under its name has a line for it anyway")
	}
	if version2 == version {
		t.Errorf("changing the page's settings didn't change its version, so open pages wouldn't reload")
	}

	// The count and the sizes go separately.
	for opts, want := range map[listOptions]string{
		{Count: true}:              `class="summary">2 archives<`,
		{Sizes: true}:              `class="summary">10 B in total<`,
		{Count: true, Dates: true}: `class="summary">2 archives<`,
	} {
		if page, _, _ := libraryPage("/", crawls, opts); !strings.Contains(page, want) {
			t.Errorf("%+v: no %q", opts, want)
		}
	}
	page, _, _ = libraryPage("/", crawls[:1], listOptions{Count: true, Sizes: true})
	if !strings.Contains(page, `class="summary">1 archive · 5 B<`) || strings.Contains(page, "Dec 10") {
		t.Errorf("one archive, no dates:\n%s", page)
	}
	// With nothing to list, the page says so (rather than the summary).
	page, _, _ = libraryPage("/", nil, all)
	if strings.Contains(page, `class="summary"`) || !strings.Contains(page, "There are no archives yet") {
		t.Errorf("no archives:\n%s", page)
	}

	page, _, err = libraryPage("/", crawls, listOptions{ZipButtons: true, Count: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(page, "<h1>") || !strings.Contains(page, "<title>Site archives</title>") {
		t.Errorf("no title: want no heading and the usual tab title")
	}
}

// With an https:// address that has a domain name, Caddy gets a certificate
// for it and serves HTTPS on its port, redirecting plain HTTP there.
func TestServerHTTPS(t *testing.T) {
	cfg, _, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	makeCrawl(t, cfg, "1772000000-example.com", false)
	crawls, _ := ListCrawls(cfg)
	httpApp := func() map[string]any {
		t.Helper()
		conf, err := caddyConfig(cfg, serverSettings{All: true}, "", crawls)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(conf)
		var parsed struct {
			Apps struct {
				HTTP map[string]any `json:"http"`
			} `json:"apps"`
		}
		if err := json.Unmarshal(data, &parsed); err != nil {
			t.Fatal(err)
		}
		return parsed.Apps.HTTP
	}
	ports := func(wantLabel string, wantPublish []string, wantData bool) {
		t.Helper()
		label, publish, data := serverPorts(cfg)
		if label != wantLabel || !reflect.DeepEqual(publish, wantPublish) || data != wantData {
			t.Errorf("ports %q %q %v, want %q %q %v", label, publish, data, wantLabel, wantPublish, wantData)
		}
	}

	// Plain HTTP by default, and for an address HTTPS can't be had for.
	for _, addr := range []string{"", "http://archives.example.com", "https://localhost", "https://10.0.0.5"} {
		_ = cfg.Set(config.ServerURL, addr)
		if app, _ := json.Marshal(httpApp()); !strings.Contains(string(app), `"automatic_https":{"disable":true}`) || !strings.Contains(string(app), `"listen":[":80"]`) {
			t.Errorf("%q: %s", addr, app)
		}
		ports("80", []string{"80:80"}, false)
	}

	_ = cfg.Set(config.ServerURL, "https://archives.example.com")
	app, _ := json.Marshal(httpApp())
	for _, want := range []string{`"listen":[":443"]`, `"match":[{"host":["archives.example.com"]}]`, `"handler":"subroute"`, `/1772000000-example.com.zip`} {
		if !strings.Contains(string(app), want) {
			t.Errorf("HTTPS: no %s in %s", want, app)
		}
	}
	if strings.Contains(string(app), "automatic_https") {
		t.Errorf("HTTPS: automatic HTTPS is still off: %s", app)
	}
	ports("80,443/https", []string{"80:80", "443:443"}, true)
	if got := portNames([]string{"80:80", "443:443"}); got != "ports 80 and 443" {
		t.Errorf("portNames = %q", got)
	}

	_ = cfg.Set(config.ServerPort, "8080")
	_ = cfg.Set(config.ServerURL, "https://archives.example.com:8443")
	if app, _ := json.Marshal(httpApp()); strings.Contains(string(app), "https_port") || !strings.Contains(string(app), `"listen":[":8443"]`) {
		t.Errorf("another port: %s", app)
	}
	ports("8080,8443/https", []string{"8080:80", "8443:8443"}, true)
	_ = cfg.Set(config.ServerPort, "443")
	_ = cfg.Set(config.ServerURL, "https://archives.example.com")
	ports("443/https", []string{"443:443"}, true)

	_ = cfg.Set(config.ServerHTTPS, "false")
	ports("443", []string{"443:80"}, false)
}
