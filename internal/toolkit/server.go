package toolkit

import (
	"context"
	"fmt"
	"strconv"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
	"github.com/TaylorJadin/site-archiving-toolkit/internal/docker"
)

const (
	// ServerContainer is the web server that serves the crawls folder.
	ServerContainer = "site-archiving-toolkit-server"
	serverImage     = "httpd:2.4"
	portLabel       = "site-archiving-toolkit.port"
)

// ServerState is whether the preview server is running and on which port.
type ServerState struct {
	Running bool
	Port    int
}

// URL returns the server's address, or the address of a path under it.
func (s ServerState) URL(path string) string {
	u := "http://localhost"
	if s.Port != 80 {
		u += ":" + strconv.Itoa(s.Port)
	}
	return u + "/" + path
}

// Server returns the preview server's state.
func Server(ctx context.Context) (ServerState, error) {
	_, running, port, err := docker.ContainerState(ctx, ServerContainer, portLabel)
	if err != nil {
		return ServerState{}, err
	}
	p, _ := strconv.Atoi(port)
	return ServerState{Running: running, Port: p}, nil
}

// StartServer starts an Apache web server that serves the crawls folder on the
// configured port. It restarts with Docker until it is stopped.
func StartServer(ctx context.Context, cfg *config.Config) error {
	if err := EnsureDirs(cfg); err != nil {
		return err
	}
	_ = docker.Remove(ctx, ServerContainer)
	port := cfg.ServerPort()
	_, err := docker.Output(ctx, "run", "-d",
		"--name", ServerContainer,
		"--restart", "unless-stopped",
		"--label", portLabel+"="+strconv.Itoa(port),
		"-p", fmt.Sprintf("%d:80", port),
		"-v", cfg.CrawlsDir()+":/usr/local/apache2/htdocs:ro",
		serverImage,
	)
	if err != nil {
		// A container that was created but couldn't start (usually because the
		// port is taken) would otherwise linger.
		_ = docker.Remove(ctx, ServerContainer)
		return fmt.Errorf("couldn't start the preview server on port %d: %w", port, err)
	}
	return nil
}

// StopServer stops and removes the preview server.
func StopServer(ctx context.Context) error {
	return docker.Remove(ctx, ServerContainer)
}
