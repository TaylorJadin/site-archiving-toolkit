package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDetectFinderLaunch(t *testing.T) {
	const (
		home   = "/Users/me"
		folder = "/Users/me/Downloads/site-archiving-toolkit"
		binary = folder + "/site-archiving-toolkit"
	)
	cases := []struct {
		name   string
		goos   string
		args   []string
		cwd    string
		exeDir string
		want   bool
	}{
		{"double-clicked in Finder", "darwin", []string{binary}, home, folder, true},
		{"not macOS", "linux", []string{binary}, home, folder, false},
		{"run as ./site-archiving-toolkit", "darwin", []string{"./site-archiving-toolkit"}, folder, folder, false},
		{"run from PATH", "darwin", []string{"site-archiving-toolkit"}, home, "/usr/local/bin", false},
		{"alias to an installed binary", "darwin", []string{"/usr/local/bin/site-archiving-toolkit"}, home, "/usr/local/bin", false},
		{"Homebrew-style install", "darwin", []string{"/opt/homebrew/bin/site-archiving-toolkit"}, home, "/opt/homebrew/bin", false},
		{"run from a project folder", "darwin", []string{binary}, home + "/Downloads/my-project", folder, false},
		{"with arguments", "darwin", []string{binary, "status"}, home, folder, false},
		{"binary in the home folder", "darwin", []string{home + "/site-archiving-toolkit"}, home, home, true},
	}
	for _, c := range cases {
		if got := detectFinderLaunch(c.goos, c.args, c.cwd, home, c.exeDir); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestReadOnlyFolderIsExplained(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs Unix permissions and a non-root user")
	}
	dir := filepath.Join(t.TempDir(), "locked")
	if err := os.Mkdir(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"--dir", dir, "status"})
	if err == nil || !strings.Contains(err.Error(), "can't save settings and crawls in "+dir+" (permission denied)") {
		t.Errorf("got %v", err)
	}

	openedFromFinder = true
	defer func() { openedFromFinder = false }()
	err = folderError(dir, os.ErrPermission)
	if !strings.Contains(err.Error(), "Privacy & Security") {
		t.Errorf("got %v", err)
	}
}
