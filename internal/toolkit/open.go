package toolkit

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
)

// ErrNoBrowser means there's no browser to open links in, as on a server
// reached over SSH.
var ErrNoBrowser = errors.New("there's no browser to open it in here")

// OpenURL opens a web address in the default browser of the computer the app
// is running on.
func OpenURL(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		// Without a desktop, xdg-open would fall back to a text browser in
		// the app's own terminal.
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return ErrNoBrowser
		}
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return ErrNoBrowser
		}
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
