// Package config reads and writes the toolkit's settings, which live in a
// .env file that is created with default values on first run.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// FileName is the name of the settings file in the toolkit's folder.
const FileName = ".env"

// Kind is the type of value a setting holds.
type Kind int

const (
	KindBool Kind = iota
	KindString
	KindArgs // command line options, split like a shell would
	KindPort
)

// Setting describes one key in the .env file.
type Setting struct {
	Key     string
	Label   string
	Kind    Kind
	Default string
	Help    string
}

// Keys for each setting.
const (
	BrowsertrixArgs    = "BROWSERTRIX_ARGS"
	CreateZip          = "CREATE_ZIP"
	RedirectTemplate   = "REDIRECT_TEMPLATE"
	SkipExistingCrawls = "SKIP_EXISTING_CRAWLS"
	CrawlsDir          = "CRAWLS_DIR"
	ServerPort         = "SERVER_PORT"
	BrowsertrixImage   = "BROWSERTRIX_IMAGE"
)

// Settings lists every setting in the order it appears in the .env file.
var Settings = []Setting{
	{
		Key: BrowsertrixArgs, Label: "Crawler options", Kind: KindArgs, Default: "--workers 4 --text",
		Help: "Command line options for Browsertrix Crawler. See https://crawler.docs.browsertrix.com/user-guide/cli-options/",
	},
	{
		Key: CreateZip, Label: "Create zip files", Kind: KindBool, Default: "true",
		Help: "Create a zip file of each archive, ready to upload to a web server (true or false).",
	},
	{
		Key: RedirectTemplate, Label: "Redirect template", Kind: KindBool, Default: "false",
		Help: "Add redirect.php and .htaccess files to each archive (true or false). When the archive is placed at the webroot of an Apache server with .htaccess enabled, they redirect pages that can't be found into the archive.",
	},
	{
		Key: SkipExistingCrawls, Label: "Skip existing crawls", Kind: KindBool, Default: "false",
		Help: "Skip sites that already have a completed crawl in the crawls folder (true or false).",
	},
	{
		Key: CrawlsDir, Label: "Crawls folder", Kind: KindString, Default: "crawls",
		Help: "Folder where crawls are saved, relative to this file unless it's an absolute path.",
	},
	{
		Key: ServerPort, Label: "Preview server port", Kind: KindPort, Default: "80",
		Help: "Port for the local preview server, which serves the crawls folder at http://localhost:<port>.",
	},
	{
		Key: BrowsertrixImage, Label: "Browsertrix image", Kind: KindString, Default: "webrecorder/browsertrix-crawler:latest",
		Help: "Docker image the crawler is built from. Set a version tag to pin a specific Browsertrix Crawler release.",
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

	missing := false
	parsed := parse(string(data))
	for _, s := range Settings {
		v, ok := parsed[s.Key]
		if !ok {
			v = s.Default
			missing = true
		}
		cfg.values[s.Key] = v
	}
	if missing {
		if err := cfg.Save(); err != nil {
			return nil, false, err
		}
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

// ServerPort returns the preview server's port.
func (c *Config) ServerPort() int {
	if p, err := strconv.Atoi(strings.TrimSpace(c.values[ServerPort])); err == nil && p > 0 && p < 65536 {
		return p
	}
	return 80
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
	}
	old := c.values[key]
	c.values[key] = value
	if err := c.Save(); err != nil {
		c.values[key] = old
		return err
	}
	return nil
}

// Save writes the settings to the .env file. Comments and unknown lines in an
// existing file are kept; known keys are updated in place and missing ones are
// appended.
func (c *Config) Save() error {
	var lines []string
	if data, err := os.ReadFile(c.Path); err == nil {
		lines = strings.Split(strings.TrimRight(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n"), "\n")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	} else {
		lines = []string{
			"# Site Archiving Toolkit settings",
			"#",
			"# This file was created with the default settings. Edit the values here or",
			"# in the app (press , to open its settings). Delete this file to go back to",
			"# the defaults.",
			"# Values that contain spaces should be wrapped in double quotes.",
		}
	}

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

	tmp := c.Path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, c.Path)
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
		"create_webrecorder_zip":        CreateZip,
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
