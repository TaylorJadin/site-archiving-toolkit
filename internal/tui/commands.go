package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/atotto/clipboard"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
	"github.com/TaylorJadin/site-archiving-toolkit/internal/docker"
	"github.com/TaylorJadin/site-archiving-toolkit/internal/toolkit"
)

type tickMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

type dockerMsg struct {
	err error
}

func checkDocker(ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		_, err := docker.Version(ctx)
		return dockerMsg{err: err}
	}
}

type statusMsg struct {
	status toolkit.Status
	err    error
}

// refresh reads the crawl status.
func refresh(ctx context.Context, cfg *config.Config) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		st, err := toolkit.GetStatus(ctx, cfg)
		return statusMsg{status: st, err: err}
	}
}

type logMsg struct {
	id    string
	lines []logLine
	found bool
}

// loadLog reads the end of a crawl's log.
func loadLog(cfg *config.Config, id string) tea.Cmd {
	return func() tea.Msg {
		for _, path := range toolkit.LogPaths(cfg, id) {
			if _, err := os.Stat(path); err != nil {
				continue
			}
			msg := logMsg{id: id, found: true}
			for _, line := range toolkit.TailLines(path, 2000) {
				text, level := toolkit.FormatBrowsertrixLine(line)
				msg.lines = append(msg.lines, logLine{text: text, level: level})
			}
			return msg
		}
		return logMsg{id: id}
	}
}

type startedMsg struct {
	needBuild bool
	err       error
}

func startRunner(ctx context.Context, cfg *config.Config) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		if running, err := toolkit.RunnerRunning(ctx); err != nil || running {
			return startedMsg{err: err}
		}
		if !toolkit.ImageReady(ctx, cfg) {
			return startedMsg{needBuild: true}
		}
		return startedMsg{err: toolkit.StartRunner(ctx, cfg)}
	}
}

type buildEvent struct {
	line string
	done bool
	err  error
}

type buildMsg buildEvent

// runBuild builds the crawler image in the background, sending its output to
// ch. waitBuild delivers each line to the app.
func runBuild(ctx context.Context, cfg *config.Config, update bool, ch chan buildEvent) tea.Cmd {
	go func() {
		err := toolkit.BuildImage(ctx, cfg, update, func(line string) {
			select {
			case ch <- buildEvent{line: line}:
			case <-ctx.Done():
			}
		})
		select {
		case ch <- buildEvent{done: true, err: err}:
		case <-ctx.Done():
		}
	}()
	return waitBuild(ch)
}

func waitBuild(ch chan buildEvent) tea.Cmd {
	return func() tea.Msg {
		return buildMsg(<-ch)
	}
}

// doneMsg reports the result of an action shown in the footer.
type doneMsg struct {
	text         string
	err          error
	reloadCrawls bool
	server       *toolkit.ServerState // the server's new state, to show straight away
}

func action(ctx context.Context, fn func(ctx context.Context) (string, error)) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		text, err := fn(ctx)
		return doneMsg{text: text, err: err}
	}
}

// serveAll has the web server serve every archive, starting it if needed.
func serveAll(ctx context.Context, cfg *config.Config) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		st, err := toolkit.ServeAll(ctx, cfg)
		if err != nil {
			return doneMsg{err: err}
		}
		return doneMsg{text: "Serving all archives. Click the server link to see them", server: &st}
	}
}

// serveCrawl has the web server serve just one crawl's archive.
func serveCrawl(ctx context.Context, cfg *config.Config, c toolkit.Crawl) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		st, err := toolkit.ServeCrawl(ctx, cfg, c)
		if err != nil {
			return doneMsg{err: err}
		}
		return doneMsg{text: "Serving " + c.Site + ". Click its link to see it", server: &st}
	}
}

func stopServer(ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		if err := toolkit.StopServer(ctx); err != nil {
			return doneMsg{err: err}
		}
		return doneMsg{text: "Stopped the server", server: &toolkit.ServerState{}}
	}
}

// restartServer has the web server pick up new settings (restarting it if
// it has to), serving what it served before.
func restartServer(ctx context.Context, cfg *config.Config, done string) tea.Cmd {
	return action(ctx, func(ctx context.Context) (string, error) {
		if err := toolkit.StartServer(ctx, cfg); err != nil {
			return "", err
		}
		return done, nil
	})
}

// serverRefreshedMsg reports that the web server was brought up to date with
// the crawls folder.
type serverRefreshedMsg struct {
	stopped bool // the archive it was serving is gone, so it was stopped
	err     error
}

// refreshServer brings the web server up to date with the crawls folder, so
// its list of archives shows crawls that have finished since it started.
func refreshServer(ctx context.Context, cfg *config.Config) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		stopped, err := toolkit.RefreshServer(ctx, cfg)
		return serverRefreshedMsg{stopped: stopped, err: err}
	}
}

// openLink opens a link in a browser.
func openLink(url string) tea.Cmd {
	return func() tea.Msg {
		switch err := toolkit.OpenURL(url); {
		case errors.Is(err, toolkit.ErrNoBrowser):
			return doneMsg{err: errors.New("there's no browser here to open it in, so copy the link instead")}
		case err != nil:
			return doneMsg{err: fmt.Errorf("couldn't open your browser: %w", err)}
		}
		return doneMsg{text: "Opened the link in your browser"}
	}
}

// copyLink copies text to the clipboard. Terminals that support it do this
// for the app (even over SSH); the computer's own clipboard is set too, for
// terminals that don't.
func copyLink(text string) tea.Cmd {
	return tea.Batch(tea.SetClipboard(text), func() tea.Msg {
		_ = clipboard.WriteAll(text)
		return nil
	})
}

// clearQueue removes the sites waiting in the queue, then (if stop is set)
// stops the crawl in progress, of site. The queue is cleared first, so the
// runner can't move on to the next site in between.
func clearQueue(ctx context.Context, cfg *config.Config, stop bool, site string) tea.Cmd {
	return action(ctx, func(ctx context.Context) (string, error) {
		if err := toolkit.ClearQueue(cfg); err != nil {
			return "", err
		}
		if !stop {
			return "Cleared the queue", nil
		}
		done := "Stopped crawling and cleared the queue"
		if site != "" {
			done = "Stopped crawling " + site + " and cleared the queue"
		}
		return done, toolkit.StopRunner(ctx)
	})
}

// stopCurrent stops the site being crawled. The app then starts the runner
// again for the rest of the queue.
func stopCurrent(ctx context.Context, site string) tea.Cmd {
	return action(ctx, func(ctx context.Context) (string, error) {
		return "Stopped crawling " + site, toolkit.StopRunner(ctx)
	})
}

func removeJob(job toolkit.Job) tea.Cmd {
	return func() tea.Msg {
		if err := toolkit.RemoveJob(job); err != nil {
			return doneMsg{err: err}
		}
		return doneMsg{text: "Removed " + job.URL + " from the queue"}
	}
}

func enqueue(cfg *config.Config, urls []toolkit.ParsedURL) tea.Cmd {
	return func() tea.Msg {
		if err := toolkit.Enqueue(cfg, urls); err != nil {
			return doneMsg{err: err}
		}
		return doneMsg{text: "Queued " + plural(len(urls), "site", "sites")}
	}
}

type crawlsMsg struct {
	crawls []toolkit.Crawl
	err    error
}

func loadCrawls(cfg *config.Config) tea.Cmd {
	return func() tea.Msg {
		crawls, err := toolkit.ListCrawls(cfg)
		return crawlsMsg{crawls: crawls, err: err}
	}
}

type sizesMsg map[string]int64

// sizeCrawls adds up the size of finished crawls that haven't been measured.
func (m *model) sizeCrawls() tea.Cmd {
	if m.sizing {
		return nil
	}
	var paths []toolkit.Crawl
	for _, c := range m.crawls {
		if _, ok := m.sizes[c.Folder]; !ok && !c.Incomplete {
			paths = append(paths, c)
		}
	}
	if len(paths) == 0 {
		return nil
	}
	m.sizing = true
	return func() tea.Msg {
		sizes := sizesMsg{}
		for _, c := range paths {
			sizes[c.Folder] = toolkit.FolderSize(c.Path)
		}
		return sizes
	}
}

func deleteCrawl(ctx context.Context, cfg *config.Config, c toolkit.Crawl) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		if err := toolkit.DeleteCrawl(ctx, cfg, c); err != nil {
			return doneMsg{err: err, reloadCrawls: true}
		}
		// Take it off the server.
		stopped, err := toolkit.RefreshServer(ctx, cfg)
		switch {
		case err != nil:
			return doneMsg{err: fmt.Errorf("deleted %s, but couldn't update the web server: %w", c.Folder, err), reloadCrawls: true}
		case stopped:
			return doneMsg{text: "Deleted " + c.Folder + " and stopped the server, which was serving it", reloadCrawls: true, server: &toolkit.ServerState{}}
		}
		return doneMsg{text: "Deleted " + c.Folder, reloadCrawls: true}
	}
}
