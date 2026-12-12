package toolkit

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
	"github.com/TaylorJadin/site-archiving-toolkit/internal/docker"
)

// Crawl is a folder in the crawls folder.
type Crawl struct {
	Folder     string // folder name
	Path       string
	Site       string // normalized URL from the folder name
	Time       time.Time
	Incomplete bool
	HasArchive bool   // has a web archive that can be viewed in a browser
	URL        string // original URL, when it's in the history
	Result     string // result from the history, when known
}

// ArchiveDir is the folder inside a crawl that holds the viewable archive.
const ArchiveDir = "webrecorder"

// LogFile is the name of the crawl log inside a crawl folder.
const LogFile = "webrecorder.log"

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

var crawlFolderRe = regexp.MustCompile(`^(INCOMPLETE-)?(\d{4}-\d{2}-\d{2}T\d{6})-(.+)$`)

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
			c.Time, _ = time.ParseInLocation("2006-01-02T150405", m[2], time.Local)
			c.Site = m[3]
		} else if info, err := e.Info(); err == nil {
			c.Time = info.ModTime()
		}
		c.HasArchive = exists(filepath.Join(c.Path, ArchiveDir, "index.html"))
		if h, ok := history[c.Folder]; ok {
			c.URL, c.Result = h.URL, h.Result
		}
		crawls = append(crawls, c)
	}
	sort.SliceStable(crawls, func(i, j int) bool { return crawls[i].Time.After(crawls[j].Time) })
	return crawls, nil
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
