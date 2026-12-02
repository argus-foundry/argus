package agent

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/ollama"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// Covers a cold Ollama daemon (30s) and model load (5min).
var prelaunchTimeout = 6 * time.Minute

// Filled by buildCmd from the same selection it uses to construct argv.
type launchPreflight struct {
	run   func(context.Context, *model.Task, string) error
	model string
}

func runPrelaunch(ctx context.Context, task *model.Task, _ config.Config, preflight launchPreflight) error {
	if preflight.run == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, prelaunchTimeout)
	defer cancel()
	return preflight.run(ctx, task, preflight.model)
}

var ensurePrelaunchFn = runPrelaunch

// SetPrelaunchForTest overrides the prelaunch function. Returns a restore func.
func SetPrelaunchForTest(fn func(ctx context.Context, task *model.Task, cfg config.Config) error) func() {
	old := ensurePrelaunchFn
	ensurePrelaunchFn = func(ctx context.Context, task *model.Task, cfg config.Config, _ launchPreflight) error {
		return fn(ctx, task, cfg)
	}
	return func() { ensurePrelaunchFn = old }
}

// SetPrelaunchTimeoutForTest overrides the per-call timeout. Returns a restore func.
func SetPrelaunchTimeoutForTest(d time.Duration) func() {
	old := prelaunchTimeout
	prelaunchTimeout = d
	return func() { prelaunchTimeout = old }
}

// PiStartTimeout is the daemon client's Start RPC budget for Pi tasks. It
// allows time for Ollama prelaunch on local model launches. A genuinely cold
// model load can still exceed this and surface as an RPC timeout, but the
// session keeps starting daemon-side regardless.
const PiStartTimeout = 20 * time.Second

func piPrelaunch(ctx context.Context, task *model.Task, model string) error {
	if model == "" {
		uxlog.Log("[pi] prelaunch skipped task=%s: no explicit Ollama model", task.ID)
		slog.Debug("[pi] prelaunch skipped: no explicit Ollama model", "task", task.ID)
		return nil
	}
	slog.Info("[pi] warming Ollama", "task", task.ID, "model", model)
	if err := ollama.EnsureRunning(ctx, model); err != nil {
		uxlog.Log("[pi] Ollama prelaunch failed task=%s model=%q: %v", task.ID, model, err)
		slog.Warn("[pi] Ollama prelaunch failed", "task", task.ID, "model", model, "err", err)
		return fmt.Errorf("pi backend requires ollama: %w", err)
	}
	uxlog.Log("[pi] Ollama ready task=%s model=%q", task.ID, model)
	slog.Info("[pi] Ollama ready", "task", task.ID, "model", model)
	return nil
}
