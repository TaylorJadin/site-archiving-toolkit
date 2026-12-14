package toolkit

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/assets"
	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
	"github.com/TaylorJadin/site-archiving-toolkit/internal/docker"
)

const (
	// RunnerContainer is the container that works through the crawl queue.
	RunnerContainer = "site-archiving-toolkit-runner"
	// RunnerImage is the repository the crawler image is tagged under.
	RunnerImage = "site-archiving-toolkit-runner"
)

// RunnerImageTag returns the crawler image for the current embedded files and
// base image. A new tag means the image needs to be built.
func RunnerImageTag(cfg *config.Config) (string, error) {
	hash, err := assets.Hash(assets.Runner, cfg.BrowsertrixImage())
	if err != nil {
		return "", err
	}
	return RunnerImage + ":" + hash, nil
}

// ImageReady reports whether the crawler image has already been built.
func ImageReady(ctx context.Context, cfg *config.Config) bool {
	tag, err := RunnerImageTag(cfg)
	return err == nil && docker.ImageExists(ctx, tag)
}

// BuildImage builds the crawler image, sending build output to progress. With
// update set, it pulls the newest base image and rebuilds from scratch.
func BuildImage(ctx context.Context, cfg *config.Config, update bool, progress func(string)) error {
	tag, err := RunnerImageTag(cfg)
	if err != nil {
		return err
	}
	return buildImage(ctx, assets.Runner, RunnerImage, tag, update, progress,
		"--build-arg", "BROWSERTRIX_IMAGE="+cfg.BrowsertrixImage())
}

// buildImage builds one of the toolkit's images from its embedded files and
// tags it repo:tag, then removes older builds of it. With update set, it
// pulls the newest base image and rebuilds from scratch.
func buildImage(ctx context.Context, image, repo, tag string, update bool, progress func(string), extraArgs ...string) error {
	buildContext, err := assets.BuildContext(image)
	if err != nil {
		return err
	}
	args := []string{"build", "-t", tag, "--label", "site-archiving-toolkit=" + image}
	args = append(args, extraArgs...)
	if update {
		args = append(args, "--pull", "--no-cache")
	}
	args = append(args, "-")
	// BuildKit's plain progress output is readable line by line; the legacy
	// builder ignores the variable.
	env := []string{"BUILDKIT_PROGRESS=plain"}
	if err := docker.Stream(ctx, bytes.NewReader(buildContext), progress, env, args...); err != nil {
		return err
	}
	removeOldImages(ctx, repo, tag)
	return nil
}

// removeOldImages deletes images left over from earlier versions. Images
// that are still in use are left alone.
func removeOldImages(ctx context.Context, repo, keep string) {
	out, err := docker.Output(ctx, "image", "ls", repo, "--format", "{{.Repository}}:{{.Tag}}")
	if err != nil {
		return
	}
	for _, ref := range strings.Fields(out) {
		if ref != keep {
			_, _ = docker.Output(ctx, "image", "rm", ref)
		}
	}
}

// RunnerRunning reports whether crawls are in progress.
func RunnerRunning(ctx context.Context) (bool, error) {
	c, err := docker.Inspect(ctx, RunnerContainer)
	return c.Running, err
}

// StartRunner starts the container that works through the queue. The crawler
// image must already be built.
func StartRunner(ctx context.Context, cfg *config.Config) error {
	tag, err := RunnerImageTag(cfg)
	if err != nil {
		return err
	}
	if err := EnsureDirs(cfg); err != nil {
		return err
	}
	// Another copy of the app (or the archive command) may have started it.
	c, err := docker.Inspect(ctx, RunnerContainer)
	if err != nil {
		return err
	}
	if c.Running {
		return nil
	}
	if c.Exists {
		// Left over from a crash; free up the name.
		_ = docker.Remove(ctx, RunnerContainer)
	}
	// The runner clears out state from an interrupted crawl when it starts, so
	// it isn't touched here (another runner may have just claimed a job).
	_, err = docker.Output(ctx, "run", "-d", "--rm", "--init",
		"--name", RunnerContainer,
		"--label", "site-archiving-toolkit=runner",
		"-e", "TZ="+posixTZ(time.Now()),
		"-v", cfg.CrawlsDir()+":/crawls",
		"-v", cfg.StateDir()+":/toolkit",
		tag,
	)
	if err != nil {
		if strings.Contains(err.Error(), "already in use") {
			return nil // started by someone else a moment ago
		}
		return fmt.Errorf("couldn't start crawling: %w", err)
	}
	return nil
}

// StopRunner stops the crawl in progress immediately. Its folder is left with
// the INCOMPLETE- prefix.
func StopRunner(ctx context.Context) error {
	return docker.Remove(ctx, RunnerContainer)
}

// posixTZ describes the local UTC offset as a POSIX TZ value, so timestamps
// made inside the container match the host's clock on every OS.
func posixTZ(t time.Time) string {
	_, offset := t.Zone() // seconds east of UTC
	// POSIX offsets count hours west of UTC, so the sign is reversed.
	sign := "-"
	if offset < 0 {
		sign = ""
		offset = -offset
	}
	h, m := offset/3600, (offset%3600)/60
	if m == 0 {
		return fmt.Sprintf("<LOCAL>%s%d", sign, h)
	}
	return fmt.Sprintf("<LOCAL>%s%d:%02d", sign, h, m)
}
