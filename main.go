// Command site-archiving-toolkit makes web archives of websites with
// Browsertrix Crawler, using Docker.
//
// Run it with no arguments for the interactive app, or use a subcommand for
// scripting. Settings live in a .env file in the toolkit's folder (the current
// folder, or Documents/site-archiving-toolkit when it's double-clicked in the
// macOS Finder), which is created with default values on first run.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
	"github.com/TaylorJadin/site-archiving-toolkit/internal/docker"
	"github.com/TaylorJadin/site-archiving-toolkit/internal/toolkit"
	"github.com/TaylorJadin/site-archiving-toolkit/internal/tui"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `Site Archiving Toolkit %s

Make web archives of websites with Browsertrix Crawler, ready to view in a
browser or publish on a web server. The only requirement is Docker.

Usage:
  site-archiving-toolkit [--dir DIR]                 open the interactive app
  site-archiving-toolkit [--dir DIR] archive URL...  queue sites and start crawling
  site-archiving-toolkit [--dir DIR] status          show crawl progress
  site-archiving-toolkit [--dir DIR] stop            stop crawling and clear the queue
  site-archiving-toolkit [--dir DIR] server start    serve every archive, to view or download in a browser
  site-archiving-toolkit [--dir DIR] server stop     stop the web server
  site-archiving-toolkit [--dir DIR] update          update Browsertrix Crawler to the newest version

Options:
  --dir DIR   folder for the .env settings file and crawls (default: the current
              folder, or Documents/site-archiving-toolkit when it's opened from
              the macOS Finder)
  --version   print the version
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		if openedFromFinder {
			fmt.Fprintln(os.Stderr, err)
			waitForEnter()
		} else {
			fmt.Fprintln(os.Stderr, "Error:", err)
		}
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("site-archiving-toolkit", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprintf(fs.Output(), usage, version) }
	dir := fs.String("dir", ".", "")
	showVersion := fs.Bool("version", false, "")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *showVersion {
		fmt.Println(version)
		return nil
	}

	cmd, rest := "", fs.Args()
	if len(rest) > 0 {
		cmd, rest = rest[0], rest[1:]
	}
	if cmd == "help" {
		fs.Usage()
		return nil
	}

	folder := *dir
	dirGiven := false
	fs.Visit(func(f *flag.Flag) { dirGiven = dirGiven || f.Name == "dir" })
	if !dirGiven && cmd == "" {
		if d, ok := finderFolder(); ok {
			folder = d
			openedFromFinder = true
		}
	}

	if abs, err := filepath.Abs(folder); err == nil {
		folder = abs
	}

	cfg, created, err := config.Load(folder)
	if err != nil {
		return folderError(folder, err)
	}
	// Crawls made by earlier versions keep their archive in a folder of its
	// own; move it up to where crawls keep it now.
	toolkit.FlattenCrawls(cfg)

	switch cmd {
	case "":
		if err := checkFolders(cfg); err != nil {
			return err
		}
		return tui.Run(cfg, version, created)
	case "archive":
		if err := checkFolders(cfg); err != nil {
			return err
		}
		return archive(cfg, created, rest)
	case "status":
		return status(cfg)
	case "stop":
		return stop(cfg)
	case "server":
		if len(rest) != 1 || (rest[0] != "start" && rest[0] != "stop") {
			return errors.New("use `server start` or `server stop`")
		}
		return server(cfg, rest[0])
	case "update":
		return update(cfg)
	}
	fs.Usage()
	return fmt.Errorf("unknown command %q", cmd)
}

func needDocker(ctx context.Context) error {
	_, err := docker.Version(ctx)
	return err
}

func archive(cfg *config.Config, created bool, args []string) error {
	if len(args) == 0 {
		return errors.New("give one or more URLs to archive, e.g. archive https://example.com")
	}
	urls := toolkit.ParseURLs(strings.Join(args, " "))
	for _, u := range urls {
		if u.Err != nil {
			return fmt.Errorf("%s %v", u.Input, u.Err)
		}
	}
	ctx := context.Background()
	if err := needDocker(ctx); err != nil {
		return err
	}
	if created {
		fmt.Printf("Created %s with the default settings.\n", cfg.Path)
	}
	wasRunning, err := toolkit.RunnerRunning(ctx)
	if err != nil {
		return err
	}
	if err := toolkit.Enqueue(cfg, urls); err != nil {
		return err
	}
	for _, u := range urls {
		fmt.Println("Queued", u.URL)
	}

	if !toolkit.ImageReady(ctx, cfg) {
		fmt.Println("Building the crawler image. This only happens the first time and can take a few minutes...")
	}
	progress := func(line string) { fmt.Println("  " + line) }
	started, err := toolkit.EnsureRunning(ctx, cfg, progress)
	if err != nil {
		return err
	}
	if wasRunning && !started {
		// Crawling may have been finishing up and exit before it sees the new
		// sites. It waits a few seconds before exiting, so check once more.
		time.Sleep(7 * time.Second)
		if _, err := toolkit.EnsureRunning(ctx, cfg, progress); err != nil {
			return err
		}
	}

	fmt.Printf("\nCrawling in the background. Crawls are saved to %s\n", cfg.CrawlsDir())
	fmt.Println("Run site-archiving-toolkit to watch progress, or site-archiving-toolkit stop to stop.")
	return nil
}

func status(cfg *config.Config) error {
	ctx := context.Background()
	if err := needDocker(ctx); err != nil {
		return err
	}
	st, err := toolkit.GetStatus(ctx, cfg)
	if err != nil {
		return err
	}
	switch {
	case st.Current != nil:
		c := st.Current
		fmt.Printf("Crawling %s (started %s)\n", c.URL, c.Started.Format("Jan 2 3:04 PM"))
		if c.State != "" {
			fmt.Printf("  %s", c.State)
			if c.Stats != nil && c.Stats.Total > 0 {
				fmt.Printf(": %d of %d pages", c.Stats.Crawled, c.Stats.Total)
			}
			fmt.Println()
		}
	case st.RunnerRunning:
		fmt.Println("Crawling is starting up.")
	default:
		fmt.Println("Not crawling.")
	}
	if len(st.Queue) > 0 {
		fmt.Printf("\nUp next:\n")
		for _, j := range st.Queue {
			fmt.Println("  " + j.URL)
		}
	}
	if len(st.History) > 0 {
		fmt.Printf("\nRecently finished:\n")
		for i, h := range st.History {
			if i == 5 {
				break
			}
			fmt.Printf("  %s  %s  %s\n", h.Time.Format("Jan 2 3:04 PM"), h.Result, h.URL)
		}
	}
	switch {
	case st.Server.ServingAll(cfg):
		fmt.Printf("\nWeb server: serving all archives at %s\n", st.Server.Home(cfg))
	case st.Server.RunningFor(cfg):
		name := st.Server.Folder
		crawls, _ := toolkit.ListCrawls(cfg)
		for _, c := range crawls {
			if c.Folder == name {
				name = c.Site
			}
		}
		fmt.Printf("\nWeb server: serving %s at %s\n", name, st.Server.Home(cfg))
	}
	return nil
}

func stop(cfg *config.Config) error {
	ctx := context.Background()
	if err := needDocker(ctx); err != nil {
		return err
	}
	if err := toolkit.ClearQueue(cfg); err != nil {
		return err
	}
	running, err := toolkit.RunnerRunning(ctx)
	if err != nil {
		return err
	}
	if !running {
		fmt.Println("Nothing was being crawled.")
		return nil
	}
	if err := toolkit.StopRunner(ctx); err != nil {
		return err
	}
	fmt.Println("Stopped crawling and cleared the queue.")
	return nil
}

func server(cfg *config.Config, action string) error {
	ctx := context.Background()
	if err := needDocker(ctx); err != nil {
		return err
	}
	if action == "stop" {
		if err := toolkit.StopServer(ctx); err != nil {
			return err
		}
		fmt.Println("Stopped the web server.")
		return nil
	}
	st, err := toolkit.ServeAll(ctx, cfg)
	if err != nil {
		return err
	}
	fmt.Printf("Serving all archives at %s\nOpen it in a browser to view them or download them as zip files.\n", st.Home(cfg))
	return nil
}

func update(cfg *config.Config) error {
	ctx := context.Background()
	if err := needDocker(ctx); err != nil {
		return err
	}
	if running, _ := toolkit.RunnerRunning(ctx); running {
		return errors.New("wait for crawling to finish (or stop it) before updating")
	}
	fmt.Println("Updating the crawler image...")
	return toolkit.BuildImage(ctx, cfg, true, func(line string) { fmt.Println("  " + line) })
}
