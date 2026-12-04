package agent

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/browserproc"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func browserPolicyFixture(t *testing.T, taskID, generation, worktree string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), taskID, generation)
	owners := filepath.Join(dir, "owners")
	testutil.NoError(t, os.MkdirAll(owners, 0700))
	p := sessionBrowserPolicy{Version: 1, TaskID: taskID, Generation: generation, OwnershipDir: owners, Worktree: worktree}
	b, err := json.Marshal(p)
	testutil.NoError(t, err)
	path := filepath.Join(dir, "policy.json")
	testutil.NoError(t, os.WriteFile(path, b, 0600))
	return path
}

func TestManagedSessionNaturalExitClosesGeneration(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	oldCapture, oldStop, oldWait := captureManagedBrowsers, stopCapturedBrowsers, browserCloseGrace
	t.Cleanup(func() { captureManagedBrowsers, stopCapturedBrowsers, browserCloseGrace = oldCapture, oldStop, oldWait })
	wt := t.TempDir()
	path := browserPolicyFixture(t, "task", "old", wt)
	var captured atomic.Int32
	captureManagedBrowsers = func(worktree, root, task, generation, owners string) []browserproc.Process {
		testutil.Equal(t, worktree, wt)
		testutil.Equal(t, task, "task")
		testutil.Equal(t, generation, "old")
		captured.Add(1)
		_, err := os.Stat(filepath.Join(owners, "close-request"))
		testutil.Equal(t, os.IsNotExist(err), true)
		return []browserproc.Process{{PID: 20, Started: 1234}}
	}
	stopped := make(chan []browserproc.Process, 1)
	stopCapturedBrowsers = func(p []browserproc.Process, _ browserproc.Options) { stopped <- p }
	browserCloseGrace = func() {}
	cmd := exec.Command("true")
	cmd.Dir = wt
	cmd.Env = append(os.Environ(), "ARGUS_BROWSER_POLICY_FILE="+path)
	s, err := StartSession("task", cmd, 24, 80)
	testutil.NoError(t, err)
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("session did not exit")
	}
	select {
	case p := <-stopped:
		testutil.Equal(t, p[0].PID, 20)
	case <-time.After(5 * time.Second):
		t.Fatal("managed cleanup did not run")
	}
	testutil.NoError(t, s.Stop()) // natural exit + explicit stop are idempotent.
	testutil.Equal(t, captured.Load(), int32(1))
	_, err = os.Stat(filepath.Join(filepath.Dir(path), "owners", "close-request"))
	testutil.NoError(t, err)
}

func TestManagedScopedStopPreservesSurvivingOwner(t *testing.T) {
	for _, scope := range []StopScope{StopAgentOnly, StopRerender, StopTree} {
		t.Run(scope.String(), func(t *testing.T) {
			path := browserPolicyFixture(t, "task", "generation", t.TempDir())
			cmd := exec.Command("unused")
			cmd.Env = []string{"ARGUS_BROWSER_POLICY_FILE=" + path}
			done := make(chan struct{})
			close(done)
			s := &Session{TaskID: "task", Cmd: cmd, done: done, browsers: newSessionBrowserOwner("task", cmd)}
			oldCapture, oldWait := captureManagedBrowsers, browserCloseGrace
			t.Cleanup(func() { captureManagedBrowsers, browserCloseGrace = oldCapture, oldWait })
			captures := 0
			captureManagedBrowsers = func(string, string, string, string, string) []browserproc.Process { captures++; return nil }
			browserCloseGrace = func() {}
			testutil.NoError(t, s.StopScoped(scope))
			s.closeBrowsersOnExit()
			want := 0
			if scope == StopTree {
				want = 1
			}
			testutil.Equal(t, captures, want)
		})
	}
}

func TestManagedOwnerRejectsUntrustedPolicy(t *testing.T) {
	for _, tc := range []string{"task mismatch", "directory escape", "malformed", "missing", "duplicate env"} {
		t.Run(tc, func(t *testing.T) {
			path := browserPolicyFixture(t, "task", "old", t.TempDir())
			cmd := exec.Command("unused")
			cmd.Env = []string{"ARGUS_BROWSER_POLICY_FILE=" + path}
			switch tc {
			case "task mismatch":
				path = browserPolicyFixture(t, "other", "old", t.TempDir())
				cmd.Env = []string{"ARGUS_BROWSER_POLICY_FILE=" + path}
			case "directory escape":
				b, err := json.Marshal(sessionBrowserPolicy{Version: 1, TaskID: "task", Generation: "old", OwnershipDir: t.TempDir()})
				testutil.NoError(t, err)
				testutil.NoError(t, os.WriteFile(path, b, 0600))
			case "malformed":
				testutil.NoError(t, os.WriteFile(path, []byte("{"), 0600))
			case "missing":
				testutil.NoError(t, os.Remove(path))
			case "duplicate env":
				cmd.Env = append(cmd.Env, "ARGUS_BROWSER_POLICY_FILE=/missing")
			}
			owner := newSessionBrowserOwner("task", cmd)
			testutil.Equal(t, owner != nil, true) // never fall back to broad worktree cleanup.
			testutil.Equal(t, owner.valid, false)
		})
	}
}

func TestRemovalRequestsOnlyMatchingWorktreeGenerations(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	wt := t.TempDir()
	for _, generation := range []string{"old", "new", "unrelated"} {
		dir := filepath.Join(db.DataDir(), "browser-jobs", "task", generation)
		owners := filepath.Join(dir, "owners")
		testutil.NoError(t, os.MkdirAll(owners, 0700))
		worktree := wt
		if generation == "unrelated" {
			worktree = t.TempDir()
		}
		b, err := json.Marshal(sessionBrowserPolicy{Version: 1, TaskID: "task", Generation: generation, OwnershipDir: owners, Worktree: worktree})
		testutil.NoError(t, err)
		testutil.NoError(t, os.WriteFile(filepath.Join(dir, "policy.json"), b, 0600))
	}
	procs := []browserproc.Process{{PID: 20, Started: 1000}}
	got, requested := requestWorktreeBrowserClose(wt, procs)
	testutil.Equal(t, requested, true)
	testutil.DeepEqual(t, got, procs) // discovery must not widen the captured PID set.
	for _, generation := range []string{"old", "new", "unrelated"} {
		_, err := os.Stat(filepath.Join(db.DataDir(), "browser-jobs", "task", generation, "owners", "close-request"))
		testutil.Equal(t, err == nil, generation != "unrelated")
	}
}
