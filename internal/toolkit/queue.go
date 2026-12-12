package toolkit

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
)

// Job is a site waiting in the crawl queue.
type Job struct {
	File string // path of the job file
	URL  string
	Name string
}

// QueueDir returns the folder that holds queued jobs.
func QueueDir(cfg *config.Config) string {
	return filepath.Join(cfg.StateDir(), "queue")
}

// CurrentDir returns the folder the runner uses for the crawl in progress.
func CurrentDir(cfg *config.Config) string {
	return filepath.Join(cfg.StateDir(), "current")
}

// HistoryFile returns the path of the log of finished jobs.
func HistoryFile(cfg *config.Config) string {
	return filepath.Join(cfg.StateDir(), "history.log")
}

// EnsureDirs creates the crawls folder and the queue folder.
func EnsureDirs(cfg *config.Config) error {
	for _, dir := range []string{cfg.CrawlsDir(), QueueDir(cfg)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// Enqueue adds sites to the crawl queue using the current settings. Each job
// keeps a copy of the settings, so changing them later only affects sites
// that are queued afterwards.
func Enqueue(cfg *config.Config, urls []ParsedURL) error {
	browsertrixArgs, err := cfg.Args(config.BrowsertrixArgs)
	if err != nil {
		return err
	}
	if err := EnsureDirs(cfg); err != nil {
		return err
	}

	base := time.Now().UnixNano()
	for i, u := range urls {
		if u.Err != nil {
			continue
		}
		var b strings.Builder
		fmt.Fprintf(&b, "# Site Archiving Toolkit crawl job, queued %s\n", time.Now().Format(time.RFC3339))
		fmt.Fprintf(&b, "JOB_URL=%s\n", shellQuote(u.URL))
		fmt.Fprintf(&b, "JOB_NAME=%s\n", shellQuote(u.Name))
		for _, key := range []string{config.CreateZip, config.RedirectTemplate, config.SkipExistingCrawls} {
			fmt.Fprintf(&b, "%s=%t\n", key, cfg.Bool(key))
		}
		fmt.Fprintf(&b, "BROWSERTRIX_ARGS=%s\n", shellArray(browsertrixArgs))

		// The runner only picks up *.job files, so write under a temporary
		// name and rename once the file is complete. Names sort by queue order.
		name := fmt.Sprintf("%020d-%04d", base, i)
		tmp := filepath.Join(QueueDir(cfg), name+".tmp")
		if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, filepath.Join(QueueDir(cfg), name+".job")); err != nil {
			return err
		}
	}
	return nil
}

// Queue lists the jobs waiting to be crawled, in order.
func Queue(cfg *config.Config) []Job {
	matches, _ := filepath.Glob(filepath.Join(QueueDir(cfg), "*.job"))
	sort.Strings(matches)
	jobs := make([]Job, 0, len(matches))
	for _, f := range matches {
		vars := readJobFile(f)
		if vars["JOB_URL"] == "" {
			continue
		}
		jobs = append(jobs, Job{File: f, URL: vars["JOB_URL"], Name: vars["JOB_NAME"]})
	}
	return jobs
}

// RemoveJob takes a site out of the queue, unless it has already started.
func RemoveJob(job Job) error {
	if err := os.Remove(job.File); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%s has already started", job.URL)
		}
		return err
	}
	return nil
}

// ClearQueue removes every job that hasn't started yet.
func ClearQueue(cfg *config.Config) error {
	matches, _ := filepath.Glob(filepath.Join(QueueDir(cfg), "*.job"))
	for _, f := range matches {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// readJobFile reads the simple KEY='value' lines from a job file.
func readJobFile(path string) map[string]string {
	vars := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return vars
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		key, value, ok := strings.Cut(sc.Text(), "=")
		if !ok || strings.HasPrefix(key, "#") || strings.HasPrefix(value, "(") {
			continue
		}
		vars[key] = shellUnquote(value)
	}
	return vars
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func shellArray(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = shellQuote(a)
	}
	return "(" + strings.Join(quoted, " ") + ")"
}

// shellUnquote reverses shellQuote.
func shellUnquote(s string) string {
	var b strings.Builder
	inQuote := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\'':
			inQuote = !inQuote
		case c == '\\' && !inQuote && i+1 < len(s):
			i++
			b.WriteByte(s[i])
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// readInt reads a file holding a single number.
func readInt(path string) (int64, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	return n, err == nil
}
