package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestLoadCreatesDefaults(t *testing.T) {
	dir := t.TempDir()
	cfg, created, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Error("expected the file to be created")
	}
	for _, s := range Settings {
		if got := cfg.Get(s.Key); got != s.Default {
			t.Errorf("%s = %q, want default %q", s.Key, got, s.Default)
		}
	}

	// Loading again reads the same values and doesn't recreate the file.
	again, created, err := Load(dir)
	if err != nil || created {
		t.Fatalf("second load: created=%v err=%v", created, err)
	}
	for _, s := range Settings {
		if again.Get(s.Key) != cfg.Get(s.Key) {
			t.Errorf("%s changed on reload: %q", s.Key, again.Get(s.Key))
		}
	}
	if cfg.CrawlsDir() != filepath.Join(cfg.Dir, "crawls") {
		t.Errorf("CrawlsDir() = %q", cfg.CrawlsDir())
	}
}

func TestSaveKeepsCommentsAndUnknownLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	original := "# my notes\nexport SKIP_EXISTING_CRAWLS=YES\nMY_OWN_THING=1\nBROWSERTRIX_ARGS='--workers 2'\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, created, err := Load(dir)
	if err != nil || created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if !cfg.Bool(SkipExistingCrawls) {
		t.Error("SKIP_EXISTING_CRAWLS=YES should read as true")
	}
	if got := cfg.Get(BrowsertrixArgs); got != "--workers 2" {
		t.Errorf("BROWSERTRIX_ARGS = %q", got)
	}
	if err := cfg.Set(BrowsertrixArgs, `--exclude "a b"`); err != nil {
		t.Fatal(err)
	}

	data, _ := os.ReadFile(path)
	text := string(data)
	for _, want := range []string{"# my notes\n", "MY_OWN_THING=1\n", "export SKIP_EXISTING_CRAWLS=YES\n", `BROWSERTRIX_ARGS="--exclude \"a b\""`, "SERVER_PORT=80\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("saved file is missing %q:\n%s", want, text)
		}
	}

	again, _, _ := Load(dir)
	if got := again.Get(BrowsertrixArgs); got != `--exclude "a b"` {
		t.Errorf("BROWSERTRIX_ARGS read back as %q", got)
	}
	args, err := again.Args(BrowsertrixArgs)
	if err != nil || !reflect.DeepEqual(args, []string{"--exclude", "a b"}) {
		t.Errorf("Args() = %q, %v", args, err)
	}
}

func TestSetValidates(t *testing.T) {
	cfg, _, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bad := map[string]string{
		ServerPort:         "abc",
		SkipExistingCrawls: "maybe",
		BrowsertrixArgs:    `--x "unclosed`,
		CrawlsDir:          "  ",
		ServerURL:          "archives.example.com",
	}
	for key, value := range bad {
		if err := cfg.Set(key, value); err == nil {
			t.Errorf("Set(%s, %q) should fail", key, value)
		}
	}
	if err := cfg.Set(ServerPort, "8080"); err != nil || cfg.ServerPort() != 8080 {
		t.Errorf("Set port: %v, port=%d", err, cfg.ServerPort())
	}
	if err := cfg.Set(SkipExistingCrawls, "Yes"); err != nil || cfg.Get(SkipExistingCrawls) != "true" {
		t.Errorf("Set bool: %v, value=%q", err, cfg.Get(SkipExistingCrawls))
	}
	// The archive list's title can be empty, for no title.
	if err := cfg.Set(ListTitle, ""); err != nil || cfg.Get(ListTitle) != "" {
		t.Errorf("Set empty title: %v, value=%q", err, cfg.Get(ListTitle))
	}
	again, _, err := Load(cfg.Dir)
	if err != nil || again.Get(ListTitle) != "" {
		t.Errorf("empty title after loading again: %v, value=%q", err, again.Get(ListTitle))
	}
}

func TestServerURL(t *testing.T) {
	cfg, _, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.ServerURL(); got != "http://localhost" {
		t.Errorf("default ServerURL() = %q", got)
	}
	_ = cfg.Set(ServerPort, "8080")
	if got := cfg.ServerURL(); got != "http://localhost:8080" {
		t.Errorf("ServerURL() with port 8080 = %q", got)
	}
	if err := cfg.Set(ServerURL, "https://archives.example.com/"); err != nil {
		t.Fatal(err)
	}
	if got := cfg.ServerURL(); got != "https://archives.example.com" {
		t.Errorf("ServerURL() = %q", got)
	}
	if err := cfg.Set(ServerURL, ""); err != nil {
		t.Errorf("an empty server address should be allowed: %v", err)
	}
}

func TestServerTLS(t *testing.T) {
	cfg, _, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for addr, want := range map[string]string{
		"":                                  "",
		"http://archives.example.com":       "",
		"https://localhost":                 "",
		"https://archive.localhost":         "",
		"https://192.168.1.10":              "",
		"https://[::1]:8443":                "",
		"https://nas.local":                 "",
		"https://intranet":                  "",
		"https://Archives.Example.com/":     "archives.example.com:443",
		"https://archives.example.com:8443": "archives.example.com:8443",
	} {
		if err := cfg.Set(ServerURL, addr); err != nil {
			t.Fatal(err)
		}
		got := ""
		if host, port, ok := cfg.ServerTLS(); ok {
			got = host + ":" + strconv.Itoa(port)
		}
		if got != want {
			t.Errorf("%q: HTTPS for %q, want %q", addr, got, want)
		}
	}
	_ = cfg.Set(ServerURL, "https://archives.example.com")
	_ = cfg.Set(ServerHTTPS, "false")
	if _, _, ok := cfg.ServerTLS(); ok {
		t.Errorf("HTTPS with automatic HTTPS turned off")
	}
}

// ARCHIVE_LIST_SUMMARY became ARCHIVE_LIST_COUNT.
func TestLoadRenamesSettings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	if err := os.WriteFile(path, []byte("ARCHIVE_LIST_SUMMARY=false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if cfg.Bool(ListCount) || strings.Contains(string(data), "ARCHIVE_LIST_SUMMARY") || !strings.Contains(string(data), "\nARCHIVE_LIST_COUNT=false\n") {
		t.Errorf("count %v:\n%s", cfg.Bool(ListCount), data)
	}
}

func TestLoadDropsRemovedSettings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	original := "# Site Archiving Toolkit settings\n\n# Create a zip file of each archive\n# (true or false).\nCREATE_ZIP=true\n\n# Skip sites\nSKIP_EXISTING_CRAWLS=true\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(dir); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	text := string(data)
	if strings.Contains(text, "CREATE_ZIP") || strings.Contains(text, "Create a zip file") {
		t.Errorf("CREATE_ZIP and its comment should be gone:\n%s", text)
	}
	if !strings.Contains(text, "\nSKIP_EXISTING_CRAWLS=true\n") {
		t.Errorf("the rest of the file should be kept:\n%s", text)
	}
}

// A file an earlier version made is laid out again, section by section,
// keeping the user's values, lines and comments.
func TestLoadLaysOutTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	original := `# Site Archiving Toolkit settings
#
# An older header.

# Port for the web server that serves archives to view or download
SERVER_PORT=8080

# my own notes
# about this file

# Docker image the crawler is built from.
BROWSERTRIX_IMAGE=webrecorder/browsertrix-crawler:1.5

MY_OWN_THING=1
export SKIP_EXISTING_CRAWLS=YES
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ServerPort() != 8080 || !cfg.Bool(SkipExistingCrawls) || cfg.Get(BrowsertrixImage) != "webrecorder/browsertrix-crawler:1.5" {
		t.Errorf("values changed: port %d, skip %v, image %q", cfg.ServerPort(), cfg.Bool(SkipExistingCrawls), cfg.Get(BrowsertrixImage))
	}
	data, _ := os.ReadFile(path)
	text := string(data)

	// The sections and settings in order, each once.
	at := -1
	for _, want := range []string{"# ---- Crawling ", "\nBROWSERTRIX_ARGS=", "\nexport SKIP_EXISTING_CRAWLS=YES\n", "\nBROWSERTRIX_IMAGE=webrecorder/browsertrix-crawler:1.5\n",
		"# ---- Web server ", "\nSERVER_PORT=8080\n", "\nARCHIVE_LIST_COUNT=true\n", "# my own notes\n# about this file\n", "\nMY_OWN_THING=1\n"} {
		i := strings.Index(text, want)
		if i < 0 || i < at {
			t.Errorf("%q is missing or out of order:\n%s", want, text)
		}
		at = i
	}
	for _, s := range Settings {
		if n := strings.Count(text, s.Key+"="); n != 1 {
			t.Errorf("%s appears %d times", s.Key, n)
		}
	}
	for _, gone := range []string{"An older header", "view or download\n", "\n\n\n"} {
		if strings.Contains(text, gone) {
			t.Errorf("%q should be gone:\n%s", gone, text)
		}
	}
	if !strings.HasPrefix(text, strings.Join(fileHeader, "\n")+"\n\n# ---- Crawling ") {
		t.Errorf("the file doesn't start with the header and the first section:\n%s", text)
	}

	// Loading again leaves it as it is, and saving a change keeps the layout.
	if _, _, err := Load(dir); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(path); string(again) != text {
		t.Errorf("loading again changed the file:\n%s", again)
	}
	if err := cfg.Set(ServerPort, "9090"); err != nil {
		t.Fatal(err)
	}
	changed, _ := os.ReadFile(path)
	if string(changed) != strings.Replace(text, "SERVER_PORT=8080", "SERVER_PORT=9090", 1) {
		t.Errorf("saving a change did more than change it:\n%s", changed)
	}
}

func TestImportsArchiveINI(t *testing.T) {
	dir := t.TempDir()
	ini := `# Make httrack crawls (TRUE or FALSE)
enable_httrack=FALSE
browsertrix_parameters="--workers 8 --text"
create_webrecorder_zip=FALSE
skip_existing_crawls=TRUE
`
	if err := os.WriteFile(filepath.Join(dir, "archive.ini"), []byte(ini), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, created, err := Load(dir)
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	want := map[string]string{
		BrowsertrixArgs:    "--workers 8 --text",
		SkipExistingCrawls: "true",
		RedirectTemplate:   "false", // not in the file, so the default
	}
	for key, value := range want {
		if got := cfg.Get(key); got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}
	}
}

func TestSplitArgs(t *testing.T) {
	cases := map[string][]string{
		"":                       nil,
		"  --a   --b  ":          {"--a", "--b"},
		`--x "a b" 'c d' e\ f`:   {"--x", "a b", "c d", "e f"},
		`"-*.zip" '+*.png'`:      {"-*.zip", "+*.png"},
		`--say "he said \"hi\""`: {"--say", `he said "hi"`},
		`--empty ""`:             {"--empty", ""},
		`--json '{"a": 1}'`:      {"--json", `{"a": 1}`},
	}
	for in, want := range cases {
		got, err := SplitArgs(in)
		if err != nil {
			t.Errorf("SplitArgs(%q): %v", in, err)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("SplitArgs(%q) = %q, want %q", in, got, want)
		}
	}
	if _, err := SplitArgs(`"open`); err == nil {
		t.Error("expected an error for an unclosed quote")
	}
}

// A file the toolkit made is still laid out when the user has added lines
// above its header, and the header isn't kept twice.
func TestLayoutWithLinesAboveTheHeader(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	original := "SERVER_PORT=8081\n" + strings.Join(fileHeader, "\n") + "\n\n# Skip sites\nSKIP_EXISTING_CRAWLS=true\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	text := string(data)
	if cfg.ServerPort() != 8081 || !cfg.Bool(SkipExistingCrawls) {
		t.Errorf("values changed")
	}
	if !strings.HasPrefix(text, fileHeader[0]+"\n") || strings.Count(text, fileHeader[0]) != 1 || !strings.Contains(text, "# ---- Web server ") ||
		strings.Contains(text, "# Skip sites\n") {
		t.Errorf("not laid out:\n%s", text)
	}
}
