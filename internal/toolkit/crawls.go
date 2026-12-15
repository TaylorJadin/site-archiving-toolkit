package toolkit

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
	"github.com/TaylorJadin/site-archiving-toolkit/internal/docker"
)

// Crawl is a folder in the crawls folder.
type Crawl struct {
	Folder     string // folder name
	Path       string
	Site       string // the URL as it's shown (see SiteName), or the folder name if it's not known
	Time       time.Time
	Incomplete bool
	HasArchive bool   // has a web archive that can be viewed in a browser
	Archive    string // the folder with the archive's index.html: Path, or a folder in it
	URL        string // original URL, when it's in the history
	Result     string // result from the history, when known
}

// A crawl folder holds its archive (index.html, the .wacz file and the
// replay folder) next to its log. Earlier versions of the toolkit put the
// archive in a folder of its own inside the crawl folder, which FlattenCrawls
// moves up.
const oldArchiveDir = "webrecorder"

// LogFile is the name of the crawl log inside a crawl folder.
const LogFile = "webrecorder.log"

// URLFile is the name of the file in a crawl folder that holds the address
// that was crawled.
const URLFile = ".crawl-url"

// LogPaths returns where the log of the crawl with this ID (its folder name
// without the INCOMPLETE- prefix) can be: the folder is renamed when the crawl
// finishes, so the app checks both.
func LogPaths(cfg *config.Config, id string) []string {
	return []string{
		filepath.Join(cfg.CrawlsDir(), id, LogFile),
		filepath.Join(cfg.CrawlsDir(), "INCOMPLETE-"+id, LogFile),
	}
}

// ID returns the crawl's folder name without the INCOMPLETE- prefix.
func (c Crawl) ID() string {
	return strings.TrimPrefix(c.Folder, "INCOMPLETE-")
}

// Crawl folders are named after the time the crawl started, in seconds
// since 1970 (Unix time), and the site, like 1797285108-example.com, with an
// INCOMPLETE- prefix while the crawl runs or if it failed. Earlier versions of
// the toolkit wrote the time as a date, like 2026-12-11T132928-example.com, or
// left out the site.
var (
	crawlFolderRe    = regexp.MustCompile(`^(INCOMPLETE-)?(\d{9,})(?:-(.+))?$`)
	oldCrawlFolderRe = regexp.MustCompile(`^(INCOMPLETE-)?(\d{4}-\d{2}-\d{2}T\d{6})-(.+)$`)
)

// SiteName is how a crawled address is shown: without http:// or https://,
// or the slash at the end.
func SiteName(url string) string {
	host, rest := SiteNameParts(url)
	return host + rest
}

// SiteNameParts splits SiteName into the site's domain name (and port) and
// the rest of the address.
func SiteNameParts(url string) (host, rest string) {
	s := url
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	i := strings.IndexAny(s, "/?#")
	if i < 0 {
		return s, ""
	}
	return s[:i], strings.TrimSuffix(s[i:], "/")
}

// ListCrawls returns the crawls in the crawls folder, newest first.
func ListCrawls(cfg *config.Config) ([]Crawl, error) {
	entries, err := os.ReadDir(cfg.CrawlsDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	history := map[string]HistoryEntry{}
	for _, h := range History(cfg, 1000) {
		if _, seen := history[h.Folder]; !seen {
			history[h.Folder] = h
		}
	}

	var crawls []Crawl
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		c := Crawl{Folder: e.Name(), Path: filepath.Join(cfg.CrawlsDir(), e.Name()), Site: e.Name()}
		if m := crawlFolderRe.FindStringSubmatch(e.Name()); m != nil {
			c.Incomplete = m[1] != ""
			secs, _ := strconv.ParseInt(m[2], 10, 64)
			c.Time = time.Unix(secs, 0)
			if m[3] != "" {
				c.Site = m[3]
			}
		} else if m := oldCrawlFolderRe.FindStringSubmatch(e.Name()); m != nil {
			c.Incomplete = m[1] != ""
			c.Time, _ = time.ParseInLocation("2006-01-02T150405", m[2], time.Local)
			c.Site = m[3]
		} else if info, err := e.Info(); err == nil {
			c.Time = info.ModTime()
		}
		switch {
		case exists(filepath.Join(c.Path, "index.html")):
			c.Archive = c.Path
		case exists(filepath.Join(c.Path, oldArchiveDir, "index.html")):
			c.Archive = filepath.Join(c.Path, oldArchiveDir)
		}
		c.HasArchive = c.Archive != ""
		// The address that was crawled: from the crawl folder, or for crawls
		// made by earlier versions, the history or the archive.
		c.URL = readString(filepath.Join(c.Path, URLFile))
		if h, ok := history[c.Folder]; ok {
			if c.URL == "" {
				c.URL = h.URL
			}
			c.Result = h.Result
		}
		if c.URL == "" && c.HasArchive {
			c.URL = archivedURL(c.Archive)
		}
		if c.URL != "" {
			c.Site = SiteName(c.URL)
		}
		crawls = append(crawls, c)
	}
	sort.SliceStable(crawls, func(i, j int) bool { return crawls[i].Time.After(crawls[j].Time) })
	return crawls, nil
}

// FlattenCrawls moves the archives of finished crawls made by earlier
// versions of the toolkit up out of their webrecorder folder, so every crawl
// folder is laid out the same way. A crawl that can't be moved (because it
// belongs to another user, say) is left as it was, and still works.
func FlattenCrawls(cfg *config.Config) {
	entries, err := os.ReadDir(cfg.CrawlsDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		// The runner may still be using incomplete crawls.
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !strings.HasPrefix(e.Name(), "INCOMPLETE-") {
			_ = flattenCrawl(filepath.Join(cfg.CrawlsDir(), e.Name()))
		}
	}
}

func flattenCrawl(dir string) error {
	old := filepath.Join(dir, oldArchiveDir)
	if !exists(filepath.Join(old, "index.html")) || exists(filepath.Join(dir, "index.html")) {
		return nil
	}
	entries, err := os.ReadDir(old)
	if err != nil {
		return err
	}
	// index.html goes last, so the crawl only looks moved once it all is. If
	// anything can't be moved, what was moved goes back.
	var names, moved []string
	for _, e := range entries {
		if e.Name() != "index.html" {
			names = append(names, e.Name())
		}
	}
	for _, name := range append(names, "index.html") {
		if name != "index.html" && exists(filepath.Join(dir, name)) {
			continue // there's already something with this name: leave it be
		}
		if err := os.Rename(filepath.Join(old, name), filepath.Join(dir, name)); err != nil {
			for _, m := range moved {
				_ = os.Rename(filepath.Join(dir, m), filepath.Join(old, m))
			}
			return err
		}
		moved = append(moved, name)
	}
	return os.Remove(old) // fails, leaving it, if anything is still in it
}

// FolderSize adds up the size of every file in a folder.
func FolderSize(path string) int64 {
	var total int64
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// DeleteCrawl removes a crawl folder. Crawls made by the previous version of
// the toolkit on Linux belong to root, so if the folder can't be removed
// directly it is removed from inside a container instead.
func DeleteCrawl(ctx context.Context, cfg *config.Config, c Crawl) error {
	if filepath.Dir(c.Path) != cfg.CrawlsDir() || c.Folder == "" || strings.ContainsAny(c.Folder, `/\`) {
		return fmt.Errorf("refusing to delete %s", c.Path)
	}
	err := os.RemoveAll(c.Path)
	if err == nil {
		return nil
	}
	if !os.IsPermission(err) {
		return err
	}
	tag, tagErr := RunnerImageTag(cfg)
	if tagErr != nil || !docker.ImageExists(ctx, tag) {
		return err
	}
	_, dockerErr := docker.Output(ctx, "run", "--rm", "--entrypoint", "rm",
		"-v", cfg.CrawlsDir()+":/crawls", tag, "-rf", "/crawls/"+c.Folder)
	if dockerErr != nil {
		return fmt.Errorf("%v (and removing it with Docker failed: %v)", err, dockerErr)
	}
	return nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
