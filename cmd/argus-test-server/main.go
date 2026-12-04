// argus-test-server boots a minimal API + runner against an in-memory DB
// for end-to-end testing of the web dashboard. Seeds a `bash`-backed task
// so the terminal can be exercised without depending on a real LLM CLI.
//
// HOME is overridden to a tempdir so this binary cannot touch the user's
// real ~/.argus state.
//
// Env:
//
//	ARGUS_TEST_PORT  — port to bind (default 7744)
//	ARGUS_TEST_TOKEN — bearer token (default "test-token")
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/api"
	"github.com/argus-foundry/argus/internal/clipboard"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/events"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/push"
)

func main() {
	port := flag.Int("port", envOrInt("ARGUS_TEST_PORT", 7744), "port to bind")
	token := flag.String("token", envOr("ARGUS_TEST_TOKEN", "test-token"), "bearer token")
	flag.Parse()

	// Hard-isolate from real ~/.argus.
	tmpHome, err := os.MkdirTemp("", "argus-test-home-*")
	if err != nil {
		log.Fatalf("mktemp: %v", err)
	}
	defer os.RemoveAll(tmpHome) //nolint:errcheck // best-effort cleanup
	if err := os.Setenv("HOME", tmpHome); err != nil {
		log.Fatalf("setenv HOME: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(tmpHome, ".argus"), 0o700); err != nil {
		log.Fatalf("mkdir argus: %v", err)
	}

	d, err := db.OpenInMemory()
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	defer d.Close() //nolint:errcheck // best-effort cleanup

	// Backend that runs `bash` interactively. PTY echo + prompt gives a
	// realistic terminal to exercise xterm.js with. Interactive bash normally
	// ignores SIGTERM, so let reset stop it without waiting for escalation.
	if err := os.WriteFile(filepath.Join(tmpHome, ".bashrc"), []byte("trap 'exit' TERM\n"), 0o600); err != nil {
		log.Fatalf("write bash fixture rc: %v", err)
	}
	if err := d.SetBackend("bash-test", config.Backend{
		Command:    "bash --noprofile -i",
		PromptFlag: "",
	}); err != nil {
		log.Fatalf("set backend: %v", err)
	}
	if err := d.SetConfigValue("defaults.backend", "bash-test"); err != nil {
		log.Fatalf("set default: %v", err)
	}

	// Project — git-init the tempdir so CreateAndStart's worktree step
	// succeeds. Used by the multipart create-task flow which exercises the
	// full agent.CreateAndStart pipeline (the legacy JSON path goes through
	// the local creator callback below and bypasses worktree creation).
	projDir := filepath.Join(tmpHome, "test-proj")
	if err := os.MkdirAll(projDir, 0o750); err != nil {
		log.Fatalf("mkdir proj: %v", err)
	}
	if err := initTestRepo(projDir); err != nil {
		log.Fatalf("init test repo: %v", err)
	}
	if err := d.SetProject("test-proj", config.Project{Path: projDir, Branch: "HEAD"}); err != nil {
		log.Fatalf("set project: %v", err)
	}

	// Seed a running task using the bash backend. Prompt is set AFTER
	// runner.Start so the bash session itself starts clean (no extra positional
	// argument that would make bash exit with 127), but the in-DB Prompt is
	// non-empty so PWA specs can exercise the "View prompt" modal's content
	// path. Specs needing the empty-prompt placeholder branch can clear it
	// via window.currentTask.prompt = ''.
	task := &model.Task{
		Name:     "echo-bash",
		Project:  "test-proj",
		Backend:  "bash-test",
		Worktree: projDir,
		Status:   model.StatusPending,
	}
	if err := d.Add(task); err != nil {
		log.Fatalf("db add: %v", err)
	}

	runner := agent.NewRunner(nil, d.IsResidentWorker)
	if _, err := runner.Start(task, d.Config(), 24, 80, false); err != nil {
		log.Fatalf("runner.Start: %v", err)
	}
	task.SetStatus(model.StatusInProgress)
	task.Prompt = "Investigate flaky CI runs and add retry logic."
	if err := d.Update(task); err != nil {
		log.Fatalf("db update: %v", err)
	}
	// Seed a cached PR review state (the daemon poller's job in production) so
	// the PWA PR-badge spec has something to assert without spawning gh.
	if err := d.SetMetaBatch(task.ID, "pr", map[string]string{
		"state": model.PRAwaitingReview.String(),
		"url":   "https://github.com/example/repo/pull/1",
	}); err != nil {
		log.Fatalf("seed pr meta: %v", err)
	}
	// Seed a Hera orchestrator with a coordinator role bound to the task so the
	// Hera-tab PWA spec can render a populated roster and drill into a live role.
	if err := seedHera(d, task); err != nil {
		log.Fatalf("seed hera: %v", err)
	}

	creator := func(name, prompt, project, backend, taskModel, sandboxOverride, account string, _ bool) (*model.Task, error) {
		if backend == "" {
			backend = "bash-test"
		}
		t := &model.Task{
			Name:            name,
			Prompt:          prompt,
			Project:         project,
			Backend:         backend,
			Model:           taskModel,
			Worktree:        projDir,
			Status:          model.StatusInProgress,
			SandboxOverride: sandboxOverride,
			Account:         account,
		}
		if err := d.Add(t); err != nil {
			return nil, err
		}
		if _, err := runner.Start(t, d.Config(), 24, 80, false); err != nil {
			return nil, err
		}
		return t, nil
	}

	pushMgr, err := push.New(d)
	if err != nil {
		log.Fatalf("push manager: %v", err)
	}
	srv := api.New(d, runner, *token, creator, pushMgr)
	var takkFixture *takkDecideFixture
	if os.Getenv("ARGUS_TEST_TAKK_DECIDE") == "1" {
		takkFixture, err = newTakkDecideFixture(d, srv, tmpHome, *port)
		if err != nil {
			log.Fatalf("start Takk Decide fixture: %v", err)
		}
		defer takkFixture.close()
	}
	decideFixture := os.Getenv("ARGUS_TEST_DECIDE_FIXTURE") == "1"
	if decideFixture {
		// Forward committed board changes to the Decide SSE stream, as the daemon does.
		previousSink := events.SetSink(srv)
		defer events.SetSink(previousSink)
	}
	srv.SetClipboard(clipboard.New())
	actualPort, err := srv.ListenAndServe(*port)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}

	// Test-only reset: stops all sessions, deletes all tasks, re-seeds the
	// echo-bash task. The unauthenticated controls are on a separate loopback port.
	resetMux := http.NewServeMux()
	if takkFixture != nil {
		resetMux.HandleFunc("POST /test/takk-decision", takkFixture.seed)
	}
	if decideFixture {
		resetMux.HandleFunc("POST /test/board-task-evidence", func(w http.ResponseWriter, r *http.Request) {
			var p struct {
				RoleID int64 `json:"role_id"`
				ItemID int64 `json:"item_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			items, err := d.ListHeraBoardItems(p.RoleID, false)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			for _, item := range items {
				if item.ID != p.ItemID || item.Task == nil {
					continue
				}
				changed, err := d.UpdateHeraBoardTaskEvidence(item, db.HeraBoardTaskObservation{PR: &db.HeraBoardTaskPRObservation{
					URL: item.Task.PRURL, State: "open", HeadSHA: "live-head", CIState: "passing", ObservedAt: time.Now(), Available: true,
				}})
				if err != nil || !changed {
					http.Error(w, fmt.Sprintf("evidence update changed=%t: %v", changed, err), 500)
					return
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			http.NotFound(w, r)
		})
		resetMux.HandleFunc("POST /test/board-revise", func(w http.ResponseWriter, r *http.Request) {
			var p struct {
				RoleID  int64  `json:"role_id"`
				ItemID  int64  `json:"item_id"`
				Kind    string `json:"kind"`
				Subject string `json:"subject"`
				Body    string `json:"body"`
			}
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			i, err := d.UpdateHeraBoardItem(p.RoleID, p.ItemID, p.Kind, p.Subject, p.Body)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(i)
		})
	}
	var resetMu sync.Mutex
	resetMux.HandleFunc("POST /test/reset", func(w http.ResponseWriter, r *http.Request) {
		resetMu.Lock()
		defer resetMu.Unlock()

		// StopAll permanently cancels the runner's launch context. The API
		// and task creator keep using this runner after reset.
		var stopped []agent.SessionHandle
		for _, id := range runner.Running() {
			if session := runner.Get(id); session != nil && session.Alive() {
				if err := runner.Stop(id); err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				stopped = append(stopped, session)
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		for _, session := range stopped {
			select {
			case <-session.Done():
			case <-ctx.Done():
				http.Error(w, fmt.Sprintf("waiting for test session %d: %v", session.PID(), ctx.Err()), http.StatusInternalServerError)
				return
			}
		}
		ts, err := d.Tasks()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		for _, t := range ts {
			if err := d.Delete(t.ID); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		nt := &model.Task{
			Name:     "echo-bash",
			Project:  "test-proj",
			Backend:  "bash-test",
			Worktree: projDir,
			Status:   model.StatusPending,
		}
		if err := d.Add(nt); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		if _, err := runner.Start(nt, d.Config(), 24, 80, false); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		nt.SetStatus(model.StatusInProgress)
		nt.Prompt = "Investigate flaky CI runs and add retry logic."
		d.Update(nt)                                   //nolint:errcheck
		d.SetMetaBatch(nt.ID, "pr", map[string]string{ //nolint:errcheck
			"state": model.PRAwaitingReview.String(),
			"url":   "https://github.com/example/repo/pull/1",
		})
		if err := seedHera(d, nt); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"reset":true,"task":%q}`, nt.ID) //nolint:errcheck
	})
	resetSrv := &http.Server{
		Addr:              fmt.Sprintf("127.0.0.1:%d", actualPort+10),
		Handler:           resetMux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	go func() {
		if err := resetSrv.ListenAndServe(); err != nil {
			log.Printf("reset port: %v", err)
		}
	}()

	log.Printf("argus-test on http://127.0.0.1:%d  token=%s  task=%s  reset=http://127.0.0.1:%d/test/reset", actualPort, *token, task.ID, actualPort+10)

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	<-sigs

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	srv.Shutdown(ctx) //nolint:errcheck
	log.Printf("shut down")
}

// seedHera (re)creates a single "demo-orch" orchestrator with one coordinator
// role bound to the given task, so the Hera-tab PWA spec has a populated roster
// to render and a live role to drill into. Idempotent across /test/reset: any
// prior demo-orch (and its now-stale roles) is dropped first via the cascade.
func seedHera(d *db.DB, task *model.Task) error {
	if existing, err := d.HeraOrchestratorByName("demo-child"); err == nil && existing != nil {
		if err := d.DeleteHeraOrchestrator(existing.ID); err != nil {
			return err
		}
	}
	if existing, err := d.HeraOrchestratorByName("demo-orch"); err == nil && existing != nil {
		if err := d.DeleteHeraOrchestrator(existing.ID); err != nil {
			return err
		}
	}
	orch, err := d.CreateHeraOrchestrator("demo-orch", "")
	if err != nil {
		return err
	}
	role, _, err := d.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{
		OrchestratorID: orch.ID,
		Name:           "coordinator",
		Kind:           db.HeraKindCoordinator,
		ArgusProject:   task.Project,
	}, task.ID, task.Worktree)
	if err != nil {
		return err
	}
	if os.Getenv("ARGUS_TEST_DECIDE_FIXTURE") == "1" {
		_, err = d.PostHeraBoardItem(role.ID, "decision", "Annotation fixture", "Hello **bold** 😀\n\n- First bullet\n  - Nested detail", &db.HeraBoardStructure{
			Options: []db.HeraBoardOption{
				{ID: "a", Label: "Ship", Summary: "Try this path", Upside: "Fast", Downside: "Risk"},
				{ID: "b", Label: "Wait", Summary: "Take more time", Upside: "Careful", Downside: "Slow"},
			},
			Recommended: "a", Reason: "A useful fixture",
		})
		if err != nil {
			return err
		}
		const prURL = "https://github.com/example/repo/pull/2"
		if _, err := d.PostHeraBoardItemWithMetadata(role.ID, db.HeraBoardKindTask, "Observed release", "Live evidence test", db.HeraBoardMetadataPatch{
			Task: &db.HeraBoardTaskPatch{State: new(db.HeraBoardTaskReadyToRelease), PRURL: db.HeraBoardTaskField[string]{Set: true, Value: new(prURL)}},
		}); err != nil {
			return err
		}
		child, err := d.CreateHeraOrchestrator("demo-child", "")
		if err != nil {
			return err
		}
		second, err := d.CreateHeraRole(db.CreateHeraRoleInput{OrchestratorID: child.ID, Name: "second", Kind: db.HeraKindCoordinator})
		if err != nil {
			return err
		}
		if err := d.CreateHeraOrchLink(orch.ID, child.ID, role.ID); err != nil {
			return err
		}
		for _, c := range []*db.HeraRole{role, second} {
			for _, subject := range []string{"Unchanged FYI", "Changed FYI"} {
				if _, err := d.PostHeraBoardItem(c.ID, "fyi", subject, "Review this context"); err != nil {
					return err
				}
			}
		}
	}
	return d.UpsertHeraRoleStatus(role.ID, db.HeraStatusWorking)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// initTestRepo creates a git repo with one commit so agent.CreateWorktree
// (which shells out to `git worktree add`) succeeds against this dir.
func initTestRepo(dir string) error {
	run := func(args ...string) error {
		c := exec.Command("git", args...) //nolint:gosec // test-only harness
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			return fmt.Errorf("git %v: %w: %s", args, err, out)
		}
		return nil
	}
	if err := run("init", "-q"); err != nil {
		return err
	}
	if err := run("config", "user.email", "test@test.com"); err != nil {
		return err
	}
	if err := run("config", "user.name", "Test"); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("test\n"), 0o600); err != nil {
		return err
	}
	if err := run("add", "."); err != nil {
		return err
	}
	return run("-c", "commit.gpgsign=false", "commit", "-q", "-m", "init")
}

func envOrInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		var n int
		_, err := fmt.Sscanf(v, "%d", &n)
		if err == nil && n > 0 {
			return n
		}
	}
	return fallback
}
