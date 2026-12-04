package daemon

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/browserproc"
	"github.com/argus-foundry/argus/internal/browserruntime"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

// browserSupervisorConnection omits the socket transport, which is exercised
// in client/sup_reattach_test.go. Every session operation, including StopAll,
// reaches the real supervisor-owned runner: a daemon cleanup regression really
// stops the browser owner, rather than merely changing a mock call counter.
type browserSupervisorConnection struct {
	*agent.Runner
	closed bool
}

func (c *browserSupervisorConnection) Close() error                       { c.closed = true; return nil }
func (*browserSupervisorConnection) OnSessionExit(func(string, ExitInfo)) {}
func (*browserSupervisorConnection) Hello() (HelloResp, error) {
	return HelloResp{ProtocolVersion: ProtocolVersion}, nil
}

var _ SupervisorClient = (*browserSupervisorConnection)(nil)

// TestSupBrowserBounce is opt-in because it launches the pinned browser. Use
// BROWSER_LIFECYCLE_SMOKE_{CACHE,HELPER,RUNTIME}; ARGUS_* names are deliberately
// scrubbed by TestMain. Set BROWSER_LIFECYCLE_SMOKE_SANDBOXED=1 only when this
// test itself runs inside an outer sandbox.
func TestSupBrowserBounce(t *testing.T) {
	cache := os.Getenv("BROWSER_LIFECYCLE_SMOKE_CACHE")
	helper := os.Getenv("BROWSER_LIFECYCLE_SMOKE_HELPER")
	runtimeDir := os.Getenv("BROWSER_LIFECYCLE_SMOKE_RUNTIME")
	if cache == "" || helper == "" || runtimeDir == "" {
		t.Skip("requires explicit disposable browser cache, helper and runtime")
	}
	if testing.Short() {
		t.Skip("real browser lifecycle smoke")
	}
	t.Setenv("HOME", t.TempDir())
	for _, path := range []string{cache, helper, runtimeDir} {
		testutil.True(t, filepath.IsAbs(path))
	}
	node, err := exec.LookPath("node")
	testutil.NoError(t, err)
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })

	worktree := t.TempDir()
	task := &model.Task{ID: "browser-bounce", Name: "browser-bounce", Worktree: worktree, Status: model.StatusInProgress}
	testutil.NoError(t, database.Add(task))
	policy, policyPath, err := browserruntime.CreatePolicy(db.DataDir(), task.ID, worktree, 60, os.Getenv("BROWSER_LIFECYCLE_SMOKE_SANDBOXED") == "1")
	testutil.NoError(t, err)
	policy.BrowsersPath = cache
	policyJSON, err := json.Marshal(policy)
	testutil.NoError(t, err)
	testutil.NoError(t, os.WriteFile(policyPath, policyJSON, 0600))

	ready := filepath.Join(worktree, "ready")
	resume := filepath.Join(worktree, "resume")
	resumed := filepath.Join(worktree, "resumed")
	finish := filepath.Join(worktree, "finish")
	paths, err := json.Marshal(map[string]string{"ready": ready, "resume": resume, "resumed": resumed, "finish": finish})
	testutil.NoError(t, err)
	script := `import { access, writeFile } from 'node:fs/promises';
import { setTimeout as pause } from 'node:timers/promises';
const paths = ` + string(paths) + `;
async function waitFor(path, signal) {
  while (!signal.aborted) {
    try { await access(path); return; } catch (error) { if (error.code !== 'ENOENT') throw error; }
    await pause(20, undefined, { signal });
  }
  throw new Error('test interrupted');
}
export default async ({ context, signal }) => {
  const page = await context.newPage();
  await page.evaluate(() => { globalThis.bounceCounter = 41; });
  await writeFile(paths.ready, 'active');
  await waitFor(paths.resume, signal);
  const counter = await page.evaluate(() => ++globalThis.bounceCounter);
  await writeFile(paths.resumed, String(counter));
  await waitFor(paths.finish, signal);
};
`
	scriptPath := filepath.Join(worktree, "bounce.mjs")
	testutil.NoError(t, os.WriteFile(scriptPath, []byte(script), 0600))
	cmd := exec.Command(node, filepath.Join(runtimeDir, "cli.mjs"), "run", scriptPath)
	cmd.Dir = worktree
	cmd.Env = append(os.Environ(), browserruntime.PolicyEnv+"="+policyPath, "ARGUS_BROWSER_HELPER="+helper)
	session, err := agent.StartSession(task.ID, cmd, 24, 80)
	testutil.NoError(t, err)
	supervisor := NewSupervisor(database.Config)
	runner := supervisor.runner.(*agent.Runner)
	runner.SetSessionForTest(task.ID, session)
	t.Cleanup(func() {
		// The runtime receives a generation-local close marker or SIGTERM and
		// closes its own browser. Browserproc's test guard disables global scans.
		runner.StopAll()
		select {
		case <-session.Done():
		case <-time.After(10 * time.Second):
			t.Error("test-owned browser adapter did not exit")
		}
	})
	waitBrowserBounceFile(t, ready, session)
	entries, err := filepath.Glob(filepath.Join(policy.OwnershipDir, "*.json"))
	testutil.NoError(t, err)
	testutil.Equal(t, len(entries), 1)
	recordBytes, err := os.ReadFile(entries[0])
	testutil.NoError(t, err)
	var record browserproc.OwnershipRecord
	testutil.NoError(t, json.Unmarshal(recordBytes, &record))
	testutil.Equal(t, record.OwnerPID, session.PID())
	testutil.Equal(t, record.Generation, policy.Generation)
	testutil.Equal(t, record.Ownership, "owned")
	testutil.NoError(t, syscall.Kill(record.BrowserPID, 0))
	marker := filepath.Join(policy.OwnershipDir, "close-request")
	_, err = os.Stat(marker)
	testutil.True(t, errors.Is(err, os.ErrNotExist))

	first := &browserSupervisorConnection{Runner: runner}
	d1 := New(database)
	d1.UseSupervisorRunner(first)
	d1.cleanup() // the actual daemon shutdown path, without any live socket
	testutil.True(t, first.closed)
	_, err = os.Stat(marker)
	testutil.True(t, errors.Is(err, os.ErrNotExist))
	testutil.NoError(t, syscall.Kill(record.BrowserPID, 0))
	select {
	case <-session.Done():
		t.Fatal("daemon cleanup stopped the browser owner")
	default:
	}

	second := &browserSupervisorConnection{Runner: runner}
	d2 := New(database)
	d2.UseSupervisorRunner(second)
	d2.ReconcileOnStartup()
	t.Cleanup(d2.cleanup)
	testutil.Equal(t, d2.runner.Get(task.ID).PID(), session.PID())
	got, err := database.Get(task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, got.Status, model.StatusInProgress)
	testutil.NoError(t, os.WriteFile(resume, []byte("continue"), 0600))
	waitBrowserBounceFile(t, resumed, session)
	value, err := os.ReadFile(resumed)
	testutil.NoError(t, err)
	testutil.Equal(t, string(value), "42") // same page state, not merely a new browser
	stillOwned, err := os.ReadFile(entries[0])
	testutil.NoError(t, err)
	testutil.Equal(t, string(stillOwned), string(recordBytes))
	testutil.NoError(t, syscall.Kill(record.BrowserPID, 0))

	testutil.NoError(t, os.WriteFile(finish, []byte("done"), 0600))
	select {
	case <-session.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("test-owned browser work did not finish")
	}
	testutil.True(t, errors.Is(syscall.Kill(record.BrowserPID, 0), syscall.ESRCH))
}

func waitBrowserBounceFile(t *testing.T, path string, session *agent.Session) {
	t.Helper()
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		if _, err := os.Stat(path); err == nil {
			return
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		select {
		case <-session.Done():
			t.Fatal("browser adapter exited before the test checkpoint")
		case <-deadline.C:
			t.Fatal("browser adapter did not reach the test checkpoint")
		case <-tick.C:
		}
	}
}
