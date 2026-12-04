package agent

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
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
	oldCapture, oldRaw, oldStop, oldWait := captureManagedBrowsers, captureBrowsers, stopCapturedBrowsers, browserCloseGrace
	t.Cleanup(func() {
		captureManagedBrowsers, captureBrowsers, stopCapturedBrowsers, browserCloseGrace = oldCapture, oldRaw, oldStop, oldWait
	})
	captureBrowsers = func(string, string) []browserproc.Process { return nil }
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
			oldCapture, oldRaw, oldWait := captureManagedBrowsers, captureBrowsers, browserCloseGrace
			t.Cleanup(func() { captureManagedBrowsers, captureBrowsers, browserCloseGrace = oldCapture, oldRaw, oldWait })
			captures := 0
			captureManagedBrowsers = func(string, string, string, string, string) []browserproc.Process { captures++; return nil }
			captureBrowsers = func(string, string) []browserproc.Process { return nil }
			browserCloseGrace = func() {}
			testutil.NoError(t, s.StopScoped(scope))
			s.closeBrowsersOnExit()
			testutil.Equal(t, captures, 1)
			_, markerErr := os.Stat(filepath.Join(filepath.Dir(path), "owners", "close-request"))
			testutil.Equal(t, markerErr == nil, scope == StopTree)
		})
	}
}

func TestManagedScopedStopPublishesPreservationBeforeSnapshot(t *testing.T) {
	for _, scope := range []StopScope{StopAgentOnly, StopRerender} {
		t.Run(scope.String(), func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			wt := t.TempDir()
			policy := browserPolicyFixture(t, "task", "old", wt)
			cmd := exec.Command("unused")
			cmd.Dir, cmd.Env = wt, []string{"ARGUS_BROWSER_POLICY_FILE=" + policy}
			done := make(chan struct{})
			close(done)
			s := &Session{TaskID: "task", Cmd: cmd, done: done, browsers: newSessionBrowserOwner("task", cmd)}
			oldManaged, oldRaw, oldStop, oldWait := captureManagedBrowsers, captureBrowsers, stopCapturedBrowsers, browserCloseGrace
			t.Cleanup(func() {
				captureManagedBrowsers, captureBrowsers, stopCapturedBrowsers, browserCloseGrace = oldManaged, oldRaw, oldStop, oldWait
			})
			entered, release := make(chan struct{}), make(chan struct{})
			captureManagedBrowsers = func(string, string, string, string, string) []browserproc.Process {
				close(entered)
				<-release
				return []browserproc.Process{{PID: 20, Started: 100}}
			}
			captureBrowsers = func(string, string) []browserproc.Process { return nil }
			stopped := make(chan struct{}, 1)
			stopCapturedBrowsers = func([]browserproc.Process, browserproc.Options) { stopped <- struct{}{} }
			browserCloseGrace = func() {}
			stopDone := make(chan error, 1)
			go func() { stopDone <- s.StopScoped(scope) }()
			<-entered
			// The stop is blocked inside snapshot. Natural exit must already
			// see the preservation intent when it joins the same once gate.
			testutil.Equal(t, s.browsers.preserve.Load(), true)
			exitStarted, exitDone := make(chan struct{}), make(chan struct{})
			go func() {
				close(exitStarted)
				s.closeBrowsersOnExit()
				close(exitDone)
			}()
			<-exitStarted
			close(release)
			testutil.NoError(t, <-stopDone)
			<-exitDone
			_, err := os.Stat(filepath.Join(filepath.Dir(policy), "owners", "close-request"))
			testutil.Equal(t, os.IsNotExist(err), true)
			if err == nil {
				// Drain an erroneous asynchronous cleanup before restoring hooks.
				<-stopped
				t.Error("natural exit stopped the preserved browser")
			}
			select {
			case <-stopped:
				t.Error("scoped stop signaled the preserved browser")
			default:
			}
		})
	}
}

func TestManagedFullStopIncludesRecordlessSnapshot(t *testing.T) {
	for _, mode := range []string{"full stop", "natural exit", "PID scoped stop"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			wt := t.TempDir()
			policyPath := browserPolicyFixture(t, "task", "old", wt)
			cmd := exec.Command("unused")
			cmd.Dir = wt
			cmd.Env = []string{"ARGUS_BROWSER_POLICY_FILE=" + policyPath}
			done := make(chan struct{})
			close(done)
			s := &Session{TaskID: "task", Cmd: cmd, done: done, browsers: newSessionBrowserOwner("task", cmd)}
			managed := browserproc.Process{PID: 20, Started: 100, Root: true, RecordPath: "old/job.json", Record: "old generation"}
			raw := browserproc.Process{PID: 21, Started: 101, Root: true}
			oldManaged, oldRaw, oldStop, oldWait := captureManagedBrowsers, captureBrowsers, stopCapturedBrowsers, browserCloseGrace
			t.Cleanup(func() {
				captureManagedBrowsers, captureBrowsers, stopCapturedBrowsers, browserCloseGrace = oldManaged, oldRaw, oldStop, oldWait
			})
			managedScans, rawScans := 0, 0
			captureManagedBrowsers = func(string, string, string, string, string) []browserproc.Process {
				managedScans++
				return []browserproc.Process{managed}
			}
			captureBrowsers = func(string, string) []browserproc.Process {
				rawScans++
				_, err := os.Stat(filepath.Join(filepath.Dir(policyPath), "owners", "close-request"))
				testutil.Equal(t, os.IsNotExist(err), true)
				// A scanner root without record metadata must not replace the
				// managed generation's stricter captured identity.
				return []browserproc.Process{{PID: 20, Started: 100, Root: true}, raw}
			}
			stopped := make(chan []browserproc.Process, 1)
			stopCapturedBrowsers = func(p []browserproc.Process, _ browserproc.Options) { stopped <- p }
			browserCloseGrace = func() {}
			switch mode {
			case "full stop":
				testutil.NoError(t, s.Stop())
			case "PID scoped stop":
				testutil.NoError(t, s.stopScoped(StopTree, false))
			default:
				s.closeBrowsersOnExit()
			}
			// A replacement generation appears after the fixed snapshot.
			raw = browserproc.Process{PID: 22, Started: 102, Root: true}
			s.closeBrowsersOnExit()
			select {
			case got := <-stopped:
				testutil.Equal(t, got[0].Record, "old generation")
				if mode == "full stop" {
					testutil.Equal(t, len(got), 2)
					testutil.Equal(t, got[1].PID, 21)
				} else {
					testutil.Equal(t, len(got), 1)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("browser cleanup did not run")
			}
			testutil.Equal(t, managedScans, 1)
			testutil.Equal(t, rawScans, 1)
		})
	}
}

func TestManagedLaterFullStopUsesOriginalSnapshot(t *testing.T) {
	for _, first := range []string{"natural exit", "PID scoped stop", "agent only", "rerender", "natural exit race"} {
		t.Run(first, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			wt := t.TempDir()
			policy := browserPolicyFixture(t, "task", "old", wt)
			cmd := exec.Command("unused")
			cmd.Dir, cmd.Env = wt, []string{"ARGUS_BROWSER_POLICY_FILE=" + policy}
			done := make(chan struct{})
			close(done)
			s := &Session{TaskID: "task", Cmd: cmd, done: done, browsers: newSessionBrowserOwner("task", cmd)}
			oldManaged, oldRaw, oldStop, oldWait := captureManagedBrowsers, captureBrowsers, stopCapturedBrowsers, browserCloseGrace
			t.Cleanup(func() {
				captureManagedBrowsers, captureBrowsers, stopCapturedBrowsers, browserCloseGrace = oldManaged, oldRaw, oldStop, oldWait
			})
			managed := browserproc.Process{PID: 20, Started: 100, RecordPath: "old/job.json", Record: "old generation"}
			raw := browserproc.Process{PID: 21, Started: 101}
			managedScans, rawScans := 0, 0
			captureManagedBrowsers = func(string, string, string, string, string) []browserproc.Process {
				managedScans++
				return []browserproc.Process{managed}
			}
			captureBrowsers = func(string, string) []browserproc.Process {
				rawScans++
				return []browserproc.Process{{PID: 20, Started: 100}, raw}
			}
			stopped := make(chan []browserproc.Process, 3)
			stopCapturedBrowsers = func(p []browserproc.Process, _ browserproc.Options) { stopped <- p }
			browserCloseGrace = func() {}
			switch first {
			case "natural exit":
				s.closeBrowsersOnExit()
			case "PID scoped stop":
				testutil.NoError(t, s.stopScoped(StopTree, false))
			case "agent only":
				testutil.NoError(t, s.StopScoped(StopAgentOnly))
			case "rerender":
				testutil.NoError(t, s.StopScoped(StopRerender))
			case "natural exit race":
				var done sync.WaitGroup
				done.Add(2)
				go func() { defer done.Done(); s.closeBrowsersOnExit() }()
				go func() { defer done.Done(); testutil.NoError(t, s.Stop()) }()
				done.Wait()
			}
			// Runner only publishes the replacement after the outgoing Done.
			// A later Stop on the stale handle must never scan these new roots.
			managed = browserproc.Process{PID: 30, Started: 200, Record: "new generation"}
			raw = browserproc.Process{PID: 31, Started: 201}
			testutil.NoError(t, s.Stop())
			testutil.NoError(t, s.Stop())
			got := make(map[int]browserproc.Process)
			for len(got) < 2 {
				select {
				case processes := <-stopped:
					for _, process := range processes {
						got[process.PID] = process
					}
				case <-time.After(5 * time.Second):
					t.Fatal("full stop did not clean the original complete snapshot")
				}
			}
			testutil.Equal(t, len(got), 2)
			testutil.Equal(t, got[20].Record, "old generation")
			testutil.Equal(t, got[21].Started, int64(101))
			testutil.Equal(t, managedScans, 1)
			testutil.Equal(t, rawScans, 1)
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
		dir := filepath.Join(db.DataDir(), "cache", "browser-jobs", "task", generation)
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
		_, err := os.Stat(filepath.Join(db.DataDir(), "cache", "browser-jobs", "task", generation, "owners", "close-request"))
		testutil.Equal(t, err == nil, generation != "unrelated")
	}
}
