package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/ollama"
	"github.com/argus-foundry/argus/internal/testutil"
)

func testLaunchPreflight(t *testing.T, task *model.Task, cfg config.Config, resume bool) launchPreflight {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	task.Worktree = t.TempDir()
	var preflight launchPreflight
	_, cleanup, err := buildCmd(task, cfg, resume, &preflight)
	testutil.NoError(t, err)
	if cleanup != nil {
		t.Cleanup(cleanup)
	}
	return preflight
}

func TestRunPrelaunch_PiLaunchSelection(t *testing.T) {
	for _, tc := range []struct {
		name, command, backendModel, taskModel, sessionID, wantPreload string
	}{
		{name: "other backend", command: "echo hello"},
		{name: "Sonnet default", command: "pi"},
		{name: "cloud overrides local backend model", command: "pi", backendModel: "ollama/qwen3:32b", taskModel: "openai-codex/gpt-5.4"},
		{name: "bare model doesn't imply Ollama", command: "pi", taskModel: "qwen3:8b"},
		{name: "cloud provider disagrees with local model", command: "pi --provider openai-codex", taskModel: "ollama/qwen3:8b"},
		{name: "qualified local model", command: "pi", taskModel: "ollama/qwen3:8b", wantPreload: "qwen3:8b"},
		{name: "thinking suffix preserves model tag", command: "pi", taskModel: "ollama/qwen3:8b:high", wantPreload: "qwen3:8b"},
		{name: "command model wins", command: `pi "--model" 'ollama/qwen3:14b'`, taskModel: "openai-codex/gpt-5.4", wantPreload: "qwen3:14b"},
		{name: "local provider makes bare model explicit", command: "pi --provider 'ollama'", taskModel: "qwen3:8b", wantPreload: "qwen3:8b"},
		{name: "local provider with namespaced model", command: "pi --provider ollama", taskModel: "hf.co/org/model:tag", wantPreload: "hf.co/org/model:tag"},
		{name: "local provider fallback", command: "pi --provider ollama", wantPreload: "qwen3:32b"},
		{name: "resume without model", command: "pi --provider ollama", sessionID: "pi-session"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			preloaded := make(chan string, 2)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				switch r.URL.Path {
				case "/api/tags":
					w.WriteHeader(http.StatusOK)
				case "/api/generate":
					var body struct{ Model string }
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					select {
					case preloaded <- body.Model:
					default:
					}
					w.WriteHeader(http.StatusOK)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			t.Cleanup(srv.Close)
			t.Cleanup(ollama.SetForTest(srv.URL, []string{"/bin/false"}, time.Second, time.Second))
			cfg := config.Config{Backends: map[string]config.Backend{"selected": {Command: tc.command, Model: tc.backendModel}}}
			task := &model.Task{Backend: "selected", Model: tc.taskModel, SessionID: tc.sessionID}
			preflight := testLaunchPreflight(t, task, cfg, tc.sessionID != "")
			testutil.NoError(t, runPrelaunch(context.Background(), task, cfg, preflight))
			if tc.wantPreload == "" {
				testutil.Equal(t, requests.Load(), int32(0))
				return
			}
			testutil.Equal(t, requests.Load(), int32(2))
			select {
			case got := <-preloaded:
				testutil.Equal(t, got, tc.wantPreload)
			default:
				t.Fatal("no preload request received")
			}
		})
	}
}

func TestRunner_Start_PiPrelaunch(t *testing.T) {
	if testing.Short() {
		t.Skip("uses a real PTY runner with a fake Pi executable")
	}
	t.Setenv("HOME", t.TempDir())
	bin := filepath.Join(t.TempDir(), "pi")
	testutil.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > invoked\n"), 0o700))
	var probes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			probes.Add(1)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound) // model unavailable
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(ollama.SetForTest(srv.URL, []string{"/usr/bin/false"}, time.Second, time.Second))

	cfg := config.Config{Backends: map[string]config.Backend{"pi": {Command: bin}}}
	runner := NewRunner(nil)
	t.Cleanup(runner.StopAll)
	worktree := t.TempDir()
	task := &model.Task{ID: "pi-launch", Backend: "pi", Worktree: worktree, Model: "ollama/qwen3:8b"}
	_, err := runner.Start(task, cfg, 24, 80, false)
	testutil.Error(t, err)
	if err == nil {
		return
	}
	testutil.Contains(t, err.Error(), `ollama model "qwen3:8b" is not installed`)
	invoked := filepath.Join(worktree, "invoked")
	_, err = os.Stat(invoked)
	testutil.ErrorIs(t, err, os.ErrNotExist)
	testutil.Equal(t, probes.Load(), int32(1))

	// Retry the same task on the default cloud model. Nothing contacts Ollama.
	task.Model = ""
	sess, err := runner.Start(task, cfg, 24, 80, false)
	testutil.NoError(t, err)
	if err != nil {
		return
	}
	select {
	case <-sess.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("fake Pi did not exit")
	}
	args, err := os.ReadFile(invoked)
	testutil.NoError(t, err)
	testutil.Equal(t, string(args), "--model\nanthropic/claude-sonnet-5\n")
	testutil.Equal(t, probes.Load(), int32(1))
}

func TestRunPrelaunch_PiFailure(t *testing.T) {
	cfg := config.Config{Backends: map[string]config.Backend{"pi": {Command: "pi"}}}
	makeTask := func(t *testing.T) (*model.Task, launchPreflight) {
		t.Helper()
		task := &model.Task{Backend: "pi", Model: "ollama/qwen3:8b"}
		return task, testLaunchPreflight(t, task, cfg, false)
	}

	t.Run("pi backend surfaces ollama failure", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/tags":
				w.WriteHeader(503)
			default:
				w.WriteHeader(500)
			}
		}))
		defer srv.Close()
		// Brew "succeeds" (exit 0) but the daemon never reports healthy.
		defer ollama.SetForTest(srv.URL, []string{"/usr/bin/true"}, 200*time.Millisecond, 200*time.Millisecond)()
		defer SetPrelaunchTimeoutForTest(1 * time.Second)()

		task, preflight := makeTask(t)
		err := runPrelaunch(context.Background(), task, cfg, preflight)
		if err == nil {
			t.Fatal("want error")
		}
		testutil.Contains(t, err.Error(), "pi backend requires ollama")
	})

	t.Run("pi backend respects timeout", func(t *testing.T) {
		// Brew script sleeps longer than the prelaunch timeout to force a
		// context-cancel error path.
		dir := t.TempDir()
		stub := filepath.Join(dir, "brew")
		_ = os.WriteFile(stub, []byte("#!/bin/sh\nsleep 5\nexit 0\n"), 0o755)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(503)
		}))
		defer srv.Close()
		defer ollama.SetForTest(srv.URL, []string{stub}, 100*time.Millisecond, 100*time.Millisecond)()
		defer SetPrelaunchTimeoutForTest(150 * time.Millisecond)()

		task, preflight := makeTask(t)
		start := time.Now()
		err := runPrelaunch(context.Background(), task, cfg, preflight)
		if err == nil {
			t.Fatal("want timeout error")
		}
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("prelaunch did not honor timeout: took %s", elapsed)
		}
	})
}

// TestRunner_Start_CallsPrelaunch verifies the runner hook fires on every
// Start call. Uses SetPrelaunchForTest to inject a counter without touching
// ollama at all.
func TestRunner_Start_CallsPrelaunch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var calls int32
	defer SetPrelaunchForTest(func(ctx context.Context, task *model.Task, cfg config.Config) error {
		atomic.AddInt32(&calls, 1)
		return nil
	})()

	cfg := config.Config{
		Defaults: config.Defaults{Backend: "test"},
		Backends: map[string]config.Backend{
			"test": {Command: "echo hello", PromptFlag: ""},
		},
	}
	runner := NewRunner(nil)
	task := &model.Task{ID: "t-prelaunch-call", Backend: "test", Worktree: t.TempDir()}

	sess, err := runner.Start(task, cfg, 24, 80, false)
	testutil.NoError(t, err)
	defer func() { _ = sess.Stop() }()

	testutil.Equal(t, atomic.LoadInt32(&calls), int32(1))
}

// TestRunner_StopAll_CancelsPrelaunchCtx pins the BLOCKING-2 fix: the ctx
// Runner.Start passes to prelaunch must be derived from a shutdown context
// that StopAll cancels, so a graceful daemon shutdown unblocks any in-flight
// pre-launch (ollama brew start / cold model load — up to 6 min) immediately.
func TestRunner_StopAll_CancelsPrelaunchCtx(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	var captured context.Context
	defer SetPrelaunchForTest(func(ctx context.Context, task *model.Task, cfg config.Config) error {
		captured = ctx
		return nil
	})()

	cfg := config.Config{
		Defaults: config.Defaults{Backend: "test"},
		Backends: map[string]config.Backend{
			"test": {Command: "echo hello", PromptFlag: ""},
		},
	}
	runner := NewRunner(nil)
	task := &model.Task{ID: "t-shutdown-ctx", Backend: "test", Worktree: t.TempDir()}

	sess, err := runner.Start(task, cfg, 24, 80, false)
	testutil.NoError(t, err)
	defer func() { _ = sess.Stop() }()

	if captured == nil {
		t.Fatal("prelaunch did not run")
	}
	// Before StopAll, the captured ctx must NOT be cancelled.
	if err := captured.Err(); err != nil {
		t.Fatalf("ctx cancelled prematurely: %v", err)
	}

	runner.StopAll()

	// StopAll must propagate cancellation to the captured prelaunch ctx.
	// Allow a tiny grace window for the goroutine scheduler.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if captured.Err() != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("prelaunch ctx not cancelled after StopAll: err=%v", captured.Err())
}

func TestRunnerCancelPendingStartsClosesAdmission(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	runner := NewRunner(nil)
	entered := make(chan struct{})
	t.Cleanup(SetPrelaunchForTest(func(ctx context.Context, _ *model.Task, _ config.Config) error {
		close(entered)
		<-ctx.Done()
		return nil
	}))
	task := &model.Task{ID: "pending", Worktree: t.TempDir()}
	finished := make(chan error, 1)
	go func() {
		_, err := runner.Start(task, config.DefaultConfig(), 24, 80, false)
		finished <- err
	}()
	<-entered
	runner.CancelPendingStarts()
	testutil.ErrorIs(t, <-finished, context.Canceled)
	testutil.Nil(t, runner.Get(task.ID))
	_, err := runner.Start(task, config.DefaultConfig(), 24, 80, false)
	testutil.ErrorIs(t, err, context.Canceled)
}

// TestRunner_Start_PrelaunchFailureAborts asserts that a prelaunch error
// short-circuits Start, frees the slot reservation, and surfaces the error.
func TestRunner_Start_PrelaunchFailureAborts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	wantErr := errors.New("simulated prelaunch failure")
	defer SetPrelaunchForTest(func(ctx context.Context, task *model.Task, cfg config.Config) error {
		return wantErr
	})()

	cfg := config.Config{
		Defaults: config.Defaults{Backend: "test"},
		Backends: map[string]config.Backend{
			"test": {Command: "echo hello", PromptFlag: ""},
		},
	}
	runner := NewRunner(nil)
	task := &model.Task{ID: "t-prelaunch-fail", Backend: "test", Worktree: t.TempDir()}

	sess, err := runner.Start(task, cfg, 24, 80, false)
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want wraps %v", err, wantErr)
	}
	if sess != nil {
		t.Fatalf("sess = %v, want nil", sess)
	}

	// Slot must be released so a retry with the same task ID can succeed.
	defer SetPrelaunchForTest(func(ctx context.Context, task *model.Task, cfg config.Config) error {
		return nil
	})()
	retry, err := runner.Start(task, cfg, 24, 80, false)
	testutil.NoError(t, err)
	defer func() { _ = retry.Stop() }()
}
