package browserproc

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func closeFixture(t *testing.T) (InspectRequest, OwnershipRecord, Process, string) {
	t.Helper()
	r := InspectRequest{TaskID: "task", Generation: "generation", JobID: "job", OwnerPID: 19, Worktree: testWT, Executable: "/cache/chrome-headless-shell", Executables: []string{"/cache/chrome-headless-shell"}}
	record := OwnershipRecord{Version: 1, TaskID: r.TaskID, Generation: r.Generation, JobID: r.JobID, Ownership: "owned", OwnerPID: r.OwnerPID, BrowserPID: 20, ProcessStart: "12345", Executable: r.Executable, Profile: "/tmp/playwright_chromiumdev_profile-job", Engine: "chromium", Revision: "1255"}
	p := Process{PID: 20, PPID: r.OwnerPID, PGID: 20, Started: 12345, Command: r.Executable + " --remote-debugging-pipe --user-data-dir=" + record.Profile, CWD: r.Worktree}
	return r, record, p, t.TempDir()
}

func writeCloseRecord(t *testing.T, dir string, record OwnershipRecord) {
	t.Helper()
	b, err := json.Marshal(record)
	testutil.NoError(t, err)
	testutil.NoError(t, os.WriteFile(filepath.Join(dir, "job.json"), b, 0600))
}

func TestCloseOwnedRejectsUnverifiedRecordBeforeInspect(t *testing.T) {
	for _, tc := range []string{"missing", "malformed", "symlink", "attached", "generation", "job", "owner", "PID zero", "PID overflow", "start", "executable", "personal profile", "engine", "revision", "mode", "invalid request", "job escape"} {
		t.Run(tc, func(t *testing.T) {
			r, record, _, dir := closeFixture(t)
			switch tc {
			case "attached":
				record.Ownership = "attached"
			case "generation":
				record.Generation = "new"
			case "job":
				record.JobID = "other"
			case "owner":
				record.OwnerPID = 90
			case "PID zero":
				record.BrowserPID = 0
			case "PID overflow":
				record.BrowserPID = 1 << 32
			case "start":
				record.ProcessStart = "0"
			case "executable":
				record.Executable = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
			case "personal profile":
				record.Profile = "/personal/default"
			case "engine":
				record.Engine = "webkit"
			case "revision":
				record.Revision = "1217"
			case "mode":
				record.Headed = true
			case "invalid request":
				r.OwnerPID = 0
			case "job escape":
				r.JobID = "../job"
			}
			writeCloseRecord(t, dir, record)
			path := filepath.Join(dir, "job.json")
			switch tc {
			case "missing":
				testutil.NoError(t, os.Remove(path))
			case "malformed":
				testutil.NoError(t, os.WriteFile(path, []byte("{"), 0600))
			case "symlink":
				testutil.NoError(t, os.Rename(path, filepath.Join(dir, "other.json")))
				testutil.NoError(t, os.Symlink("other.json", path))
			}
			ops := ownedCleanupOps{inspect: func(context.Context, int) (Process, error) { t.Fatal("inspected untrusted PID"); return Process{}, nil }}
			testutil.ErrorIs(t, closeOwned(context.Background(), r, dir, ops), ErrOwnedInspection)
		})
	}
}

func TestCloseOwnedRejectsChangedLiveIdentity(t *testing.T) {
	for _, tc := range []string{"start reused", "new argv", "new profile", "parent", "cwd", "inspect unavailable", "enumeration unavailable", "already gone"} {
		t.Run(tc, func(t *testing.T) {
			r, record, p, dir := closeFixture(t)
			writeCloseRecord(t, dir, record)
			switch tc {
			case "start reused":
				p.Started++
			case "new argv":
				p.Command = "/personal/chrome"
			case "new profile":
				p.Command = r.Executable + " --remote-debugging-pipe --user-data-dir=/personal/profile"
			case "parent":
				p.PPID = 99
			case "cwd":
				p.CWD = "/personal"
			}
			ops := ownedCleanupOps{
				inspect: func(context.Context, int) (Process, error) {
					if tc == "already gone" {
						return Process{}, syscall.ESRCH
					}
					if tc == "inspect unavailable" {
						return Process{}, syscall.EPERM
					}
					return p, nil
				},
				pids: func(context.Context) ([]int32, error) { return nil, syscall.EPERM },
				stop: func([]Process, Options) { t.Fatal("signaled changed or unavailable identity") },
			}
			err := closeOwned(context.Background(), r, dir, ops)
			if tc == "already gone" {
				testutil.NoError(t, err)
			} else {
				testutil.ErrorIs(t, err, ErrOwnedInspection)
			}
		})
	}
}

func TestCloseOwnedCapturesOnlyOriginalRootAndHelpers(t *testing.T) {
	r, record, root, dir := closeFixture(t)
	writeCloseRecord(t, dir, record)
	helper := Process{PID: 21, PPID: 20, PGID: 20, Started: 12346, Command: "/cache/chrome-headless-shell --type=renderer", CWD: r.Worktree}
	unrelated := helper
	unrelated.PID, unrelated.Command = 22, "/bin/sleep --type=renderer"
	outside := helper
	outside.PID, outside.CWD = 23, "/personal"
	otherGroup := helper
	otherGroup.PID, otherGroup.PGID = 24, 24
	byPID := map[int]Process{20: root, 21: helper, 22: unrelated, 23: outside, 24: otherGroup}
	stopped := false
	ops := ownedCleanupOps{
		inspect: func(_ context.Context, pid int) (Process, error) {
			if stopped {
				return Process{}, syscall.ESRCH
			}
			p, ok := byPID[pid]
			if !ok {
				return Process{}, syscall.ESRCH
			}
			return p, nil
		},
		pids: func(context.Context) ([]int32, error) { return []int32{20, 21, 22, 23, 24, 25}, nil },
		group: func(pid int) (int, error) {
			p, ok := byPID[pid]
			if !ok {
				return 0, syscall.ESRCH
			}
			return p.PGID, nil
		},
		stop: func(captured []Process, o Options) {
			testutil.Equal(t, len(captured), 2)
			testutil.Equal(t, captured[0].PID, 20)
			testutil.Equal(t, captured[1].PID, 21)
			testutil.Equal(t, captured[0].RecordPath, filepath.Join(dir, "job.json"))
			testutil.Equal(t, captured[1].Record, captured[0].Record)
			testutil.Equal(t, o.Inspect != nil, true)
			stopped = true
		},
	}
	testutil.NoError(t, closeOwned(context.Background(), r, dir, ops))
	testutil.Equal(t, stopped, true)
}

func TestCloseOwnedRetainsFailureWhenPostSignalInspectionUncertain(t *testing.T) {
	for _, tc := range []string{"denied", "canceled", "reused"} {
		t.Run(tc, func(t *testing.T) {
			r, record, p, dir := closeFixture(t)
			p.PGID = 19 // no shared-group inspection.
			writeCloseRecord(t, dir, record)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			stopped := false
			ops := ownedCleanupOps{
				inspect: func(context.Context, int) (Process, error) {
					if stopped && tc == "denied" {
						return Process{}, syscall.EPERM
					}
					live := p
					if stopped && tc == "reused" {
						live.Started++
					}
					return live, nil
				},
				stop: func([]Process, Options) {
					stopped = true
					if tc == "canceled" {
						cancel()
					}
				},
			}
			err := closeOwned(ctx, r, dir, ops)
			if tc == "reused" {
				testutil.NoError(t, err)
			} else {
				testutil.ErrorIs(t, err, ErrOwnedInspection)
			}
			_, err = os.Stat(filepath.Join(dir, "job.json"))
			testutil.NoError(t, err) // caller owns removal only after verified closure.
		})
	}
}

func TestInspectDirectRejectsInvalidPID(t *testing.T) {
	for _, pid := range []int{0, 1, -1, 1 << 32} {
		t.Run(strconv.Itoa(pid), func(t *testing.T) {
			_, err := inspectDirect(context.Background(), pid)
			testutil.Equal(t, errors.Is(err, ErrOwnedInspection), true)
		})
	}
}
