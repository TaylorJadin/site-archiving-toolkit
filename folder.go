package main

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
)

// openedFromFinder is set when the app was started by double-clicking it in
// the macOS Finder, so errors stay on screen until the user has read them.
var openedFromFinder bool

// finderFolder returns the folder to use when the app looks like it was
// double-clicked in the macOS Finder. Double-clicking opens a new Terminal
// window in the home folder, and rather than fill the home folder with
// settings and crawls the toolkit uses ~/Documents/site-archiving-toolkit.
func finderFolder() (string, bool) {
	exe, err := os.Executable()
	if err != nil {
		return "", false
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	if !detectFinderLaunch(runtime.GOOS, os.Args, realPath(cwd), realPath(home), filepath.Dir(realPath(exe))) {
		return "", false
	}
	return filepath.Join(home, "Documents", "site-archiving-toolkit"), true
}

// detectFinderLaunch reports whether the app was started the way Finder
// starts it: from the home folder, by its full path, with no arguments.
func detectFinderLaunch(goos string, args []string, cwd, home, exeDir string) bool {
	if goos != "darwin" || len(args) != 1 || !strings.HasPrefix(args[0], "/") || cwd != home {
		return false
	}
	// Installed binaries (in /usr/local/bin, /opt/homebrew/bin, ~/go/bin and
	// so on) are run from a project folder on the command line, sometimes
	// through an alias that uses the full path.
	return filepath.Base(exeDir) != "bin"
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// checkFolders makes sure the settings folder and crawls folder can be
// written to before anything is queued.
func checkFolders(cfg *config.Config) error {
	for _, dir := range []string{cfg.Dir, cfg.CrawlsDir()} {
		if err := checkWritable(dir); err != nil {
			return folderError(dir, err)
		}
	}
	return nil
}

func checkWritable(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".write-test-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}

// folderError explains that the toolkit can't save its files in dir.
func folderError(dir string, err error) error {
	reason := err.Error()
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		reason = pathErr.Err.Error()
	}
	if openedFromFinder {
		// Shown on its own in the Terminal window, so written as sentences.
		return fmt.Errorf("The Site Archiving Toolkit keeps its settings (.env) and crawls in %s, "+
			"but it can't save files there (%s).\n\n"+
			"If macOS asked whether Terminal can use your Documents folder and you chose Don't Allow, "+
			"turn it back on in System Settings > Privacy & Security > Files & Folders, then open the toolkit again.", dir, reason)
	}
	return fmt.Errorf("can't save settings and crawls in %s (%s). "+
		"Run site-archiving-toolkit from a folder you can save files in, or choose one with --dir", dir, reason)
}

// waitForEnter keeps the Terminal window that Finder opened from closing
// before the user has read the error.
func waitForEnter() {
	fmt.Fprint(os.Stderr, "\nPress Enter to close this window.")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
}
