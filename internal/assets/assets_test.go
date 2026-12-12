package assets

import (
	"archive/tar"
	"bytes"
	"io"
	"os/exec"
	"testing"
)

func TestBuildContext(t *testing.T) {
	data, err := BuildContext()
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
	// Every file the Dockerfile copies must be in the context.
	for _, name := range []string{"Dockerfile", "runner.sh", "index.html", "redirect.php", "htaccess"} {
		if !found[name] {
			t.Errorf("build context is missing %s", name)
		}
	}
}

func TestHashChangesWithBaseImage(t *testing.T) {
	a, _ := Hash("image:1")
	b, _ := Hash("image:2")
	if a == b || len(a) != 12 {
		t.Errorf("hashes %q and %q", a, b)
	}
}

func TestRunnerScriptParses(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not available")
	}
	script, err := read("runner.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bash, "-n")
	cmd.Stdin = bytes.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("runner.sh has a syntax error: %v\n%s", err, out)
	}
}
