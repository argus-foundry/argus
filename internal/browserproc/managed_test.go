package browserproc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func managedFixture(t *testing.T) (string, OwnershipRecord) {
	t.Helper()
	dir := t.TempDir()
	record := OwnershipRecord{Version: 1, TaskID: "task", Generation: "old", JobID: "job", Ownership: "owned", OwnerPID: 19, BrowserPID: 20, ProcessStart: "1000", Executable: chrome, Profile: "/tmp/playwright_chromiumdev_profile-abc"}
	b, err := json.Marshal(record)
	testutil.NoError(t, err)
	testutil.NoError(t, os.WriteFile(filepath.Join(dir, "job.json"), b, 0600))
	return dir, record
}

func fakeStartOutput(t *testing.T, start string) {
	t.Helper()
	prior := output
	output = func(name string, args ...string) ([]byte, error) {
		if name == "ps" && len(args) == 4 && args[3] == "lstart=" {
			return []byte(start + "\n"), nil
		}
		return prior(name, args...)
	}
}

func TestManagedCaptureFiltersGenerationAndOwnership(t *testing.T) {
	for _, tc := range []string{"owned", "other generation", "attached", "reused pid", "changed executable", "changed profile", "wrong task", "wrong owner", "malformed", "symlink"} {
		t.Run(tc, func(t *testing.T) {
			procs, _ := fakeInspection(t)
			dir, record := managedFixture(t)
			p := (*procs)[20]
			p.PPID = record.OwnerPID
			(*procs)[20] = p
			fakeStartOutput(t, record.ProcessStart)
			switch tc {
			case "other generation":
				record.Generation = "new"
			case "attached":
				record.Ownership = "attached"
			case "reused pid":
				record.ProcessStart = "Sat Nov 21 01:02:03 2026"
			case "changed executable":
				record.Executable = "/personal/chrome"
			case "changed profile":
				record.Profile = "/personal/profile"
			case "wrong task":
				record.TaskID = "other"
			case "wrong owner":
				record.OwnerPID = 333
			}
			b, err := json.Marshal(record)
			testutil.NoError(t, err)
			if tc == "malformed" {
				b = []byte("{")
			}
			path := filepath.Join(dir, "job.json")
			testutil.NoError(t, os.WriteFile(path, b, 0600))
			if tc == "symlink" {
				target := filepath.Join(t.TempDir(), "record.json")
				testutil.NoError(t, os.Rename(path, target))
				testutil.NoError(t, os.Symlink(target, path))
			}
			found := CaptureManaged(testWT, testRoot, "task", "old", dir)
			want := 0
			if tc == "owned" {
				want = 2
			}
			testutil.Equal(t, len(found), want)
		})
	}
}

func TestManagedSnapshotNeverSignalsNewGeneration(t *testing.T) {
	fakeInspection(t)
	dir, record := managedFixture(t)
	fakeStartOutput(t, record.ProcessStart)
	found := CaptureManaged(testWT, testRoot, "task", "old", dir)
	testutil.Equal(t, len(found), 2) // PPID1 after natural exit remains attributable.
	oldSignal, oldWait := signal, wait
	t.Cleanup(func() { signal, wait = oldSignal, oldWait })
	var sent []syscall.Signal
	signal = func(_ int, sig syscall.Signal) error { sent = append(sent, sig); return nil }
	wait = func(time.Duration, <-chan struct{}) bool {
		record.Generation = "new"
		b, err := json.Marshal(record)
		testutil.NoError(t, err)
		testutil.NoError(t, os.WriteFile(filepath.Join(dir, "job.json"), b, 0600))
		return true
	}
	Stop(found, Options{})
	testutil.DeepEqual(t, sent, []syscall.Signal{syscall.SIGTERM, syscall.SIGTERM})
}

func TestManagedGracefulClosureInvalidatesSnapshot(t *testing.T) {
	fakeInspection(t)
	dir, record := managedFixture(t)
	fakeStartOutput(t, record.ProcessStart)
	found := CaptureManaged(testWT, testRoot, "task", "old", dir)
	testutil.Equal(t, len(found), 2)
	testutil.NoError(t, os.Remove(filepath.Join(dir, "job.json")))
	oldSignal, oldWait := signal, wait
	t.Cleanup(func() { signal, wait = oldSignal, oldWait })
	var sent int
	signal = func(int, syscall.Signal) error { sent++; return nil }
	wait = func(time.Duration, <-chan struct{}) bool { return true }
	Stop(found, Options{})
	testutil.Equal(t, sent, 0)
}
