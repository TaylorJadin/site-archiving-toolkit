package assets

import (
	"archive/tar"
	"bytes"
	"io"
	"os/exec"
	"testing"
)

func TestBuildContext(t *testing.T) {
	// Every file each Dockerfile copies must be in its context.
	want := map[string][]string{
		Runner: {"Dockerfile", "runner.sh", "index.html", "redirect.php", "htaccess"},
		Server: {"Dockerfile", "entrypoint.sh", "zip-archive.sh"},
	}
	for image, names := range want {
		checkBuildContext(t, image, names)
	}
}

func checkBuildContext(t *testing.T, image string, names []string) {
	t.Helper()
	data, err := BuildContext(image)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	tr := tar.NewReader(bytes.NewReader(data))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		found[h.Name] = true
		body, _ := io.ReadAll(tr)
		if bytes.Contains(body, []byte("\r\n")) {
			t.Errorf("%s has CRLF line endings", h.Name)
		}
	}
	for _, name := range names {
		if !found[name] {
			t.Errorf("%s build context is missing %s", image, name)
		}
	}
	if len(found) != len(names) {
		t.Errorf("%s build context has %d files, want %d", image, len(found), len(names))
	}
}

func TestHashChangesWithBaseImage(t *testing.T) {
	a, _ := Hash(Runner, "image:1")
	b, _ := Hash(Runner, "image:2")
	c, _ := Hash(Server, "image:1")
	if a == b || a == c || len(a) != 12 {
		t.Errorf("hashes %q, %q and %q", a, b, c)
	}
}

func TestScriptsParse(t *testing.T) {
	scripts := []struct{ shell, image, name string }{
		{"bash", Runner, "runner.sh"},
		{"sh", Server, "entrypoint.sh"},
		{"sh", Server, "zip-archive.sh"},
	}
	for _, s := range scripts {
		shell, err := exec.LookPath(s.shell)
		if err != nil {
			t.Skipf("%s not available", s.shell)
		}
		script, err := read(s.image, s.name)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(shell, "-n")
		cmd.Stdin = bytes.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s has a syntax error: %v\n%s", s.name, err, out)
		}
	}
}
