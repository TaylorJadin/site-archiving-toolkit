package toolkit

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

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
	out, err := exec.Command("bash", "-c", `source "$1"; printf '%s\n' "$JOB_URL" "$CREATE_ZIP" "${BROWSERTRIX_ARGS[@]}"`, "bash", jobs[0].File).CombinedOutput()
	if err != nil {
		t.Fatalf("bash: %v\n%s", err, out)
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	want := []string{u, "true", "--exclude", "+*.example.com/*", "a b", "it's"}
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
	} {
		if err := os.MkdirAll(filepath.Join(crawls, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(crawls, "2026-01-02T030405-example.com/webrecorder/index.html"), []byte("x"), 0o644)
	if err := os.MkdirAll(cfg.StateDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(HistoryFile(cfg), []byte("2026-01-02T03:05:00-0600\tcomplete\thttps://example.com/\t2026-01-02T030405-example.com\n"), 0o644)

	list, err := ListCrawls(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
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
	// Newest first: the folder without a timestamp uses its modification time.
	var order []string
	for _, c := range list {
		order = append(order, c.Folder)
	}
	want := []string{"something-else", "INCOMPLETE-2026-02-02T030405-example.org", "2026-01-02T030405-example.com"}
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
