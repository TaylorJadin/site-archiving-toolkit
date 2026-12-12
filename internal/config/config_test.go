package config

import (
	"os"
	"path/filepath"
	"reflect"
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
	original := "# my notes\nexport CREATE_ZIP=FALSE\nMY_OWN_THING=1\nBROWSERTRIX_ARGS='--workers 2'\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, created, err := Load(dir)
	if err != nil || created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if cfg.Bool(CreateZip) {
		t.Error("CREATE_ZIP=FALSE should read as false")
	}
	if got := cfg.Get(BrowsertrixArgs); got != "--workers 2" {
		t.Errorf("BROWSERTRIX_ARGS = %q", got)
	}
	if err := cfg.Set(BrowsertrixArgs, `--exclude "a b"`); err != nil {
		t.Fatal(err)
	}

	data, _ := os.ReadFile(path)
	text := string(data)
	for _, want := range []string{"# my notes\n", "MY_OWN_THING=1\n", "export CREATE_ZIP=FALSE\n", `BROWSERTRIX_ARGS="--exclude \"a b\""`, "SERVER_PORT=80\n"} {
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
		ServerPort:      "abc",
		CreateZip:       "maybe",
		BrowsertrixArgs: `--x "unclosed`,
		CrawlsDir:       "  ",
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
		CreateZip:          "false",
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
