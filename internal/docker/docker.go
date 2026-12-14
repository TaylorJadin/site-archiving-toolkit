// Package docker runs the docker command line tool. Using the CLI rather than
// the API means Docker contexts, Docker Desktop, colima, rootless Docker and
// the like all work without any extra setup.
package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// Version returns the Docker server's version, or an error explaining why
// Docker can't be used.
func Version(ctx context.Context) (string, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return "", errors.New("the docker command wasn't found. Install Docker Desktop (or Docker Engine on Linux) and try again")
	}
	out, err := Output(ctx, "version", "--format", "{{.Server.Version}}")
	if err != nil {
		msg := err.Error()
		switch {
		case strings.Contains(msg, "permission denied"):
			return "", fmt.Errorf("permission denied talking to Docker. On Linux, add your user to the docker group (sudo usermod -aG docker $USER) and log in again.\n\n%s", msg)
		case strings.Contains(msg, "Cannot connect") || strings.Contains(msg, "failed to connect") ||
			strings.Contains(msg, "error during connect") || strings.Contains(msg, "Is the docker daemon running"):
			return "", fmt.Errorf("Docker isn't running. Start Docker Desktop (or the Docker service) and try again.\n\n%s", msg)
		}
		return "", err
	}
	return out, nil
}

// Output runs a docker command and returns its trimmed standard output. If it
// fails, the error includes what the command printed to standard error.
func Output(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", errors.New(msg)
		}
		return "", fmt.Errorf("docker %s: %w", args[0], err)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// Stream runs a docker command, sending each line of its output to lines, and
// optionally feeding it stdin.
func Stream(ctx context.Context, stdin io.Reader, lines func(string), env []string, args ...string) error {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin = stdin
	if env != nil {
		cmd.Env = append(cmd.Environ(), env...)
	}
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	var last []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := sc.Text()
			last = append(last, line)
			if len(last) > 10 {
				last = last[1:]
			}
			if lines != nil {
				lines(line)
			}
		}
		_, _ = io.Copy(io.Discard, pr)
	}()

	err := cmd.Run()
	pw.Close()
	<-done
	if err != nil {
		if len(last) > 0 {
			return fmt.Errorf("docker %s failed: %s", args[0], strings.Join(last, "\n"))
		}
		return fmt.Errorf("docker %s: %w", args[0], err)
	}
	return nil
}

// Container describes a container.
type Container struct {
	Exists  bool
	Running bool
	Image   string
	Labels  map[string]string
}

// Inspect describes a container. One that doesn't exist isn't an error.
func Inspect(ctx context.Context, name string) (Container, error) {
	out, err := Output(ctx, "container", "inspect", "--format",
		"{{.State.Running}}|{{.Config.Image}}|{{json .Config.Labels}}", name)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such") {
			return Container{}, nil
		}
		return Container{}, err
	}
	parts := strings.SplitN(out, "|", 3)
	if len(parts) != 3 {
		return Container{}, fmt.Errorf("unexpected output from docker inspect: %q", out)
	}
	c := Container{Exists: true, Running: parts[0] == "true", Image: parts[1]}
	_ = json.Unmarshal([]byte(parts[2]), &c.Labels)
	return c, nil
}

// ImageExists reports whether an image is available locally.
func ImageExists(ctx context.Context, ref string) bool {
	_, err := Output(ctx, "image", "inspect", "--format", "{{.Id}}", ref)
	return err == nil
}

// Remove force-removes a container, which also stops it. A container that
// doesn't exist isn't an error.
func Remove(ctx context.Context, name string) error {
	_, err := Output(ctx, "rm", "-f", name)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "no such") {
		return nil
	}
	return err
}
