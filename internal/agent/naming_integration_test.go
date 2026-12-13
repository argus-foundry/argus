package agent

import (
	"context"
	"errors"
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/llm"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestRunAutoRenameForTask(t *testing.T) {
	for _, outcome := range []string{"success", "error", "unsupported", "manual rename", "local success on Pi", "local timeout", "local abstention", "local manual rename"} {
		t.Run(outcome, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			d, err := db.OpenInMemory()
			testutil.NoError(t, err)
			t.Cleanup(func() { _ = d.Close() })
			id := addTask(t, d, "original-slug")
			task := model.Task{ID: id, Name: "original-slug", Backend: "selected"}
			cfg := config.Config{Backends: map[string]config.Backend{"selected": {Command: "codex --model gpt-6.2-astra"}}}
			if outcome == "unsupported" || outcome == "local success on Pi" {
				cfg.Backends["selected"] = config.Backend{Command: "pi"}
			}
			previous, previousApple := namingGenerateFn, appleNamingGenerateFn
			t.Cleanup(func() { namingGenerateFn, appleNamingGenerateFn = previous, previousApple })
			localCalls := 0
			appleNamingGenerateFn = func(ctx context.Context, prompt string) (string, error) {
				localCalls++
				_, deadline := ctx.Deadline()
				testutil.Equal(t, deadline, true)
				testutil.Equal(t, prompt, "actual task prompt")
				switch outcome {
				case "local manual rename":
					testutil.NoError(t, d.Rename(id, "user-name"))
					fallthrough
				case "local success on Pi":
					return "on-device-name", nil
				case "local timeout":
					return "", context.DeadlineExceeded
				case "local abstention":
					return "", errors.New("local model abstained from naming")
				default:
					return "", llm.ErrUnavailable
				}
			}
			calls := 0
			namingGenerateFn = func(ctx context.Context, prompt string, backend llm.NamingBackend) (string, error) {
				calls++
				testutil.NoError(t, ctx.Err())
				_, deadline := ctx.Deadline()
				testutil.Equal(t, deadline, true)
				testutil.Equal(t, prompt, "actual task prompt")
				testutil.Equal(t, backend.Binary, "codex")
				testutil.Contains(t, backend.Args(prompt, "instructions")[2], "gpt-6.2-sol")
				if outcome == "error" {
					return "", errors.New("model unavailable")
				}
				if outcome == "manual rename" {
					ok, err := d.RenameIfName(id, "original-slug", "user-name")
					testutil.NoError(t, err)
					testutil.Equal(t, ok, true)
				}
				return "backend-aware-naming", nil
			}
			runAutoRenameForTask(d, task, "actual task prompt", cfg)
			got, err := d.Get(id)
			testutil.NoError(t, err)
			want := "original-slug"
			switch outcome {
			case "success", "local timeout", "local abstention":
				want = "backend-aware-naming"
			case "local success on Pi":
				want = "on-device-name"
			case "manual rename", "local manual rename":
				want = "user-name"
			}
			testutil.Equal(t, got.Name, want)
			expectedCalls := 1
			if outcome == "unsupported" || outcome == "local success on Pi" || outcome == "local manual rename" {
				expectedCalls = 0
			}
			testutil.Equal(t, calls, expectedCalls)
			testutil.Equal(t, localCalls, 1)
		})
	}
}
