package toolkit

import (
	"context"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
)

// EnsureRunning starts the runner when there are queued sites and it isn't
// already running, building the crawler image first if needed. It reports
// whether it started the runner.
func EnsureRunning(ctx context.Context, cfg *config.Config, progress func(string)) (bool, error) {
	running, err := RunnerRunning(ctx)
	if err != nil || running {
		return false, err
	}
	if len(Queue(cfg)) == 0 {
		return false, nil
	}
	if !ImageReady(ctx, cfg) {
		if err := BuildImage(ctx, cfg, false, progress); err != nil {
			return false, err
		}
	}
	if err := StartRunner(ctx, cfg); err != nil {
		return false, err
	}
	return true, nil
}
