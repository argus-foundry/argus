package agent

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/browserproc"
	"github.com/argus-foundry/argus/internal/browserruntime"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

// Opt-in integration uses only disposable headless browsers and fake agent
// shells. Discovery is disabled: cleanup must work through the real generation
// marker, without enumerating or signaling any existing user process.
func TestManagedBrowserLifecycleSmoke(t *testing.T) {
	cache, helper := os.Getenv("BROWSER_LIFECYCLE_SMOKE_CACHE"), os.Getenv("BROWSER_LIFECYCLE_SMOKE_HELPER")
	if cache == "" || helper == "" {
		t.Skip("requires explicit task-local browser cache and helper")
	}
	if testing.Short() {
		t.Skip("real disposable browser integration")
	}
	runtime, err := filepath.Abs("../browserruntime/assets/cli.mjs")
	testutil.NoError(t, err)
	t.Setenv("HOME", t.TempDir())
	oldRaw, oldManaged := captureBrowsers, captureManagedBrowsers
	t.Cleanup(func() { captureBrowsers, captureManagedBrowsers = oldRaw, oldManaged })
	captureBrowsers = func(string, string) []browserproc.Process { return nil }
	captureManagedBrowsers = func(string, string, string, string, string) []browserproc.Process { return nil }
	for _, trigger := range []string{"full stop", "natural exit", "replacement", "removal"} {
		t.Run(trigger, func(t *testing.T) {
			worktree, err := filepath.EvalSymlinks(t.TempDir())
			testutil.NoError(t, err)
			old := startLifecycleBrowser(t, runtime, cache, helper, worktree, "old")
			exitFile := filepath.Join(worktree, "exit")
			cmd := exec.Command("sh", "-c", `while [ ! -e "$1" ]; do sleep 0.05; done`, "fixture", exitFile)
			cmd.Dir, cmd.Env = worktree, append(os.Environ(), browserruntime.PolicyEnv+"="+old.policy)
			session, err := StartSession("smoke", cmd, 24, 80)
			testutil.NoError(t, err)
			t.Cleanup(func() { _ = session.Stop() })
			switch trigger {
			case "full stop":
				testutil.NoError(t, session.Stop())
			case "natural exit", "replacement":
				testutil.NoError(t, os.WriteFile(exitFile, nil, 0600))
				select {
				case <-session.Done():
				case <-time.After(10 * time.Second):
					t.Fatal("fake agent did not exit")
				}
			case "removal":
				stopBrowsersFor(worktree)
			}
			awaitLifecycle(t, "owned browser exits", func() bool { return errors.Is(syscall.Kill(old.pid, 0), syscall.ESRCH) })
			_, err = os.Stat(filepath.Join(filepath.Dir(old.policy), "owners", "close-request"))
			testutil.NoError(t, err)
			if trigger == "replacement" {
				fresh := startLifecycleBrowser(t, runtime, cache, helper, worktree, "new")
				freshCmd := exec.Command("sleep", "60")
				freshCmd.Dir, freshCmd.Env = worktree, append(os.Environ(), browserruntime.PolicyEnv+"="+fresh.policy)
				replacement, err := StartSession("smoke", freshCmd, 24, 80)
				testutil.NoError(t, err)
				t.Cleanup(func() { _ = replacement.Stop() })
				// Repeated cleanup of the old Session must retain its frozen
				// generation even when a replacement owns the same worktree.
				testutil.NoError(t, session.Stop())
				testutil.Equal(t, replacement.Alive(), true)
				testutil.NoError(t, syscall.Kill(fresh.pid, 0))
				_, err = os.Stat(filepath.Join(filepath.Dir(fresh.policy), "owners", "close-request"))
				testutil.Equal(t, os.IsNotExist(err), true)
				testutil.NoError(t, replacement.Stop())
				awaitLifecycle(t, "replacement closes on its own stop", func() bool { return errors.Is(syscall.Kill(fresh.pid, 0), syscall.ESRCH) })
			}
		})
	}
}

type lifecycleBrowser struct {
	policy string
	pid    int
}

func startLifecycleBrowser(t *testing.T, runtime, cache, helper, worktree, generation string) lifecycleBrowser {
	t.Helper()
	// Production removal resolves these exact directories through temporary HOME.
	dir := filepath.Join(db.DataDir(), "cache", "browser-jobs", "smoke", generation)
	testutil.NoError(t, os.MkdirAll(dir, 0700))
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	policy := filepath.Join(dir, "policy.json")
	owners := filepath.Join(dir, "owners")
	b, err := json.Marshal(browserruntime.Policy{Version: 1, TaskID: "smoke", Generation: generation, Worktree: worktree, Sandboxed: true, IdleTimeoutSeconds: 60, BrowsersPath: cache, OwnershipDir: owners})
	testutil.NoError(t, err)
	testutil.NoError(t, os.WriteFile(policy, b, 0600))
	script := filepath.Join(dir, "job.mjs")
	testutil.NoError(t, os.WriteFile(script, []byte("export default async ({context}) => { await context.newPage(); setInterval(() => {}, 100); await new Promise(() => {}); };\n"), 0600))
	cmd := exec.Command("node", runtime, "run", script)
	cmd.Dir, cmd.Env = worktree, append(os.Environ(), browserruntime.PolicyEnv+"="+policy, "ARGUS_BROWSER_HELPER="+helper)
	// The independent process models a browser adapter surviving its agent PTY.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	testutil.NoError(t, cmd.Start())
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	})
	var record browserproc.OwnershipRecord
	awaitLifecycle(t, "runtime publishes verified browser identity", func() bool {
		files, _ := filepath.Glob(filepath.Join(owners, "*.json"))
		if len(files) != 1 {
			return false
		}
		b, err := os.ReadFile(files[0])
		return err == nil && json.Unmarshal(b, &record) == nil && record.BrowserPID > 1
	})
	testutil.NoError(t, syscall.Kill(record.BrowserPID, 0))
	return lifecycleBrowser{policy: policy, pid: record.BrowserPID}
}

func awaitLifecycle(t *testing.T, description string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal(description + " timed out")
}
