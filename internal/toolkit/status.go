package toolkit

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
)

// Status is a snapshot of everything the app shows about crawling.
type Status struct {
	RunnerRunning bool
	Server        ServerState
	Current       *Current // nil when nothing is being crawled
	Queue         []Job
	History       []HistoryEntry // most recent first
}

// Current describes the crawl in progress.
type Current struct {
	URL     string
	Name    string
	ID      string // crawl folder name without the INCOMPLETE- prefix
	Dir     string // full path of the crawl folder
	Started time.Time
	State   string // starting, crawling, saving or zipping
	Stats   *BrowsertrixStats
}

// BrowsertrixStats is Browsertrix Crawler's progress report.
type BrowsertrixStats struct {
	Crawled int `json:"crawled"`
	Total   int `json:"total"`
	Pending int `json:"pending"`
	Failed  int `json:"failed"`
}

// HistoryEntry is one finished job.
type HistoryEntry struct {
	Time   time.Time
	Result string // complete, finished with errors, failed or skipped
	URL    string
	Folder string
}

// GetStatus reads the runner's state from Docker and the state folder.
func GetStatus(ctx context.Context, cfg *config.Config) (Status, error) {
	var st Status
	var err error
	if st.RunnerRunning, err = RunnerRunning(ctx); err != nil {
		return st, err
	}
	if st.Server, err = Server(ctx); err != nil {
		return st, err
	}
	st.Queue = Queue(cfg)
	st.History = History(cfg, 20)
	if st.RunnerRunning {
		st.Current = current(cfg)
	}
	return st, nil
}

func current(cfg *config.Config) *Current {
	dir := CurrentDir(cfg)
	vars := readJobFile(filepath.Join(dir, "job"))
	if vars["JOB_URL"] == "" {
		return nil
	}
	c := &Current{
		URL:   vars["JOB_URL"],
		Name:  vars["JOB_NAME"],
		ID:    readString(filepath.Join(dir, "id")),
		State: readString(filepath.Join(dir, "status")),
	}
	if c.ID != "" {
		c.Dir = filepath.Join(cfg.CrawlsDir(), "INCOMPLETE-"+c.ID)
	}
	if n, ok := readInt(filepath.Join(dir, "started")); ok {
		c.Started = time.Unix(n, 0)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "browsertrix-stats.json")); err == nil {
		var s BrowsertrixStats
		if json.Unmarshal(data, &s) == nil {
			c.Stats = &s
		}
	}
	return c
}

// History returns up to limit finished jobs, most recent first.
func History(cfg *config.Config, limit int) []HistoryEntry {
	lines := TailLines(HistoryFile(cfg), limit)
	entries := make([]HistoryEntry, 0, len(lines))
	for i := len(lines) - 1; i >= 0; i-- {
		parts := strings.Split(lines[i], "\t")
		if len(parts) != 4 {
			continue
		}
		t, _ := time.Parse("2006-01-02T15:04:05-0700", parts[0])
		entries = append(entries, HistoryEntry{Time: t, Result: parts[1], URL: parts[2], Folder: parts[3]})
	}
	return entries
}

func readString(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b[@-_]`)

// TailLines returns up to n lines from the end of a text file, with terminal
// escape codes and carriage-return progress updates cleaned up. It reads only
// the end of the file and closes it straight away, so it never holds a crawl
// folder open (which would stop it being renamed on Windows).
func TailLines(path string, n int) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	const maxBytes = 256 * 1024
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return nil
	}
	start := size - maxBytes
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil
	}
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), maxBytes)
	first := start > 0
	for sc.Scan() {
		if first { // probably a partial line
			first = false
			continue
		}
		line := sc.Text()
		if i := strings.LastIndex(strings.TrimRight(line, "\r"), "\r"); i >= 0 {
			line = line[i+1:]
		}
		line = strings.TrimRight(ansiRe.ReplaceAllString(line, ""), "\r \t")
		lines = append(lines, line)
		if len(lines) > n*2 {
			lines = lines[len(lines)-n:]
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}
