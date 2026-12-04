package browserproc

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

func inspectDirect(ctx context.Context, pid int) (Process, error) {
	return inspectDirectWith(ctx, pid, getOwnedProcess, syscall.Getpgid)
}

func inspectDirectWith(ctx context.Context, pid int, lookup func(context.Context, int32) (ownedProcess, error), group func(int) (int, error)) (Process, error) {
	if pid <= 1 || pid > math.MaxInt32 {
		return Process{}, ErrOwnedInspection
	}
	p, err := lookup(ctx, int32(pid)) //nolint:gosec // OS PID or validated owned record.
	if err != nil {
		return Process{}, err
	}
	started, err := p.CreateTimeWithContext(ctx)
	if err != nil {
		return Process{}, err
	}
	args, err := p.CmdlineSliceWithContext(ctx)
	if err != nil {
		return Process{}, err
	}
	cwd, err := p.CwdWithContext(ctx)
	if err != nil {
		return Process{}, err
	}
	parent, err := p.PpidWithContext(ctx)
	if err != nil {
		return Process{}, err
	}
	pgid, err := group(pid)
	if err != nil {
		return Process{}, err
	}
	return Process{PID: pid, PPID: int(parent), PGID: pgid, Started: started, Command: strings.Join(args, " "), CWD: cwd}, nil
}

func ownedRecordMatches(record OwnershipRecord, r InspectRequest, p Process) bool {
	return validOwnedRecord(record, r) && record.BrowserPID == p.PID && record.ProcessStart == strconv.FormatInt(p.Started, 10) && p.Started > 0 && physical(executable(p.Command)) == r.Executable && hasProfile(p.Command, record.Profile) && strings.Contains(p.Command, " --remote-debugging-pipe") && !strings.Contains(p.Command, " --type=") && (p.PPID == r.OwnerPID || p.PPID == 1)
}

func validOwnedRecord(record OwnershipRecord, r InspectRequest) bool {
	started, err := strconv.ParseInt(record.ProcessStart, 10, 64)
	return err == nil && started > 0 && record.Version == 1 && record.Ownership == "owned" && record.TaskID == r.TaskID && record.Generation == r.Generation && record.JobID == r.JobID && record.OwnerPID == r.OwnerPID && record.BrowserPID > 1 && record.BrowserPID <= math.MaxInt32 && record.Executable == r.Executable && filepath.IsAbs(record.Profile) && strings.HasPrefix(filepath.Base(record.Profile), "playwright_chromiumdev_profile-") && record.Engine == "chromium" && record.Revision == "1255" && record.Headed == r.Headed
}

type ownedCleanupOps struct {
	inspect func(context.Context, int) (Process, error)
	pids    func(context.Context) ([]int32, error)
	group   func(int) (int, error)
	stop    func([]Process, Options)
}

// CloseOwned is a bounded, job-specific fallback after browser.close fails.
// It never writes a generation-wide shutdown marker or discovers later jobs.
func CloseOwned(ctx context.Context, r InspectRequest, ownershipDir string) error {
	return closeOwned(ctx, r, ownershipDir, ownedCleanupOps{inspectDirect, process.PidsWithContext, syscall.Getpgid, Stop})
}

func closeOwned(ctx context.Context, r InspectRequest, ownershipDir string, ops ownedCleanupOps) error {
	if err := validateInspectRequest(r); err != nil {
		return err
	}
	if filepath.Base(r.JobID) != r.JobID || r.JobID == "." || r.JobID == ".." {
		return ErrOwnedInspection
	}
	path := filepath.Join(ownershipDir, r.JobID+".json")
	b, err := readOwnershipRecord(path)
	if err != nil {
		return ErrOwnedInspection
	}
	var record OwnershipRecord
	if json.Unmarshal(b, &record) != nil || !validOwnedRecord(record, r) {
		return ErrOwnedInspection
	}
	root, err := ops.inspect(ctx, record.BrowserPID)
	if goneProcess(err) {
		return nil
	}
	if err != nil || !ownedRecordMatches(record, r, root) {
		return ErrOwnedInspection
	}
	rel, err := filepath.Rel(physical(r.Worktree), physical(root.CWD))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ErrOwnedInspection
	}
	root.Root = true
	root.RecordPath, root.Record = path, string(b)
	captured := []Process{root}
	if root.PGID == root.PID {
		pids, err := ops.pids(ctx)
		if err != nil {
			return ErrOwnedInspection
		}
		for _, pid := range pids {
			group, err := ops.group(int(pid))
			if err != nil || group != root.PGID || int(pid) == root.PID {
				continue
			}
			p, err := ops.inspect(ctx, int(pid))
			if err != nil || p.CWD != root.CWD || !helperExe(p.Command) || !strings.Contains(p.Command, " --type=") {
				continue
			}
			p.RecordPath, p.Record = path, string(b)
			captured = append(captured, p)
		}
	}
	inspect := func(pid int) (Process, error) { return ops.inspect(ctx, pid) }
	ops.stop(captured, Options{Cancel: ctx.Done(), Inspect: inspect})
	// SIGKILL is asynchronous. Allow reaping before confirming that the old
	// identities are gone; uncertainty retains the ownership record for host cleanup.
	deadline := time.NewTimer(time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		remaining := false
		for _, p := range captured {
			live, err := inspect(p.PID)
			if goneProcess(err) {
				continue
			}
			if err != nil {
				return ErrOwnedInspection
			}
			if live.Started == p.Started && live.Command == p.Command && live.CWD == p.CWD {
				remaining = true
			}
		}
		if !remaining {
			return nil
		}
		select {
		case <-ctx.Done():
			return ErrOwnedInspection
		case <-deadline.C:
			return ErrOwnedInspection
		case <-tick.C:
		}
	}
}
