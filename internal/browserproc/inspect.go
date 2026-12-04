package browserproc

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/shirou/gopsutil/v4/process"
)

// ErrOwnedInspection deliberately carries no upstream error or process data.
var ErrOwnedInspection = errors.New("owned browser identity could not be verified")

type ownedInspectionError struct{ stage string }

func (e ownedInspectionError) Error() string { return ErrOwnedInspection.Error() }
func (e ownedInspectionError) Unwrap() error { return ErrOwnedInspection }

// InspectionFailureStage exposes only internally selected reason codes, never
// process data or unfiltered platform errors.
func InspectionFailureStage(err error) string {
	var failure ownedInspectionError
	if errors.As(err, &failure) {
		return failure.stage
	}
	return "unavailable"
}

func inspectionFailure(ctx context.Context, stage string, p ownedProcess) error {
	if statusProcess, ok := p.(interface {
		StatusWithContext(context.Context) ([]string, error)
	}); ok {
		statuses, err := statusProcess.StatusWithContext(ctx)
		if err == nil {
			for _, status := range statuses {
				if status == process.Zombie {
					return ownedInspectionError{stage: stage + "_zombie"}
				}
			}
		}
	}
	return ownedInspectionError{stage: stage}
}

// InspectRequest binds discovery to the actual parent of the helper process.
// The CLI supplies OwnerPID from os.Getppid(), never from a user argument.
type InspectRequest struct {
	TaskID, Generation, JobID string
	OwnerPID                  int
	Executable                string
	Executables               []string
	Worktree                  string
	Headed, CheckEmpty        bool
}

type ownedCandidate struct {
	pid, parent     int
	started         int64
	executable, cwd string
	args            []string
}

type ownedProcess interface {
	PpidWithContext(context.Context) (int32, error)
	ExeWithContext(context.Context) (string, error)
	CmdlineSliceWithContext(context.Context) ([]string, error)
	CwdWithContext(context.Context) (string, error)
	CreateTimeWithContext(context.Context) (int64, error)
}

type ownedInspectionOps struct {
	pids   func(context.Context) ([]int32, error)
	get    func(context.Context, int32) (ownedProcess, error)
	exists func(context.Context, int32) (bool, error)
}

type ownedOSProcess struct{ *process.Process }

func getOwnedProcess(ctx context.Context, pid int32) (ownedProcess, error) {
	p, err := process.NewProcessWithContext(ctx, pid)
	if err != nil {
		return nil, err
	}
	return ownedOSProcess{p}, nil
}

// InspectOwned uses supported OS process APIs, not ps (which cannot execute in
// some nested agent sandboxes). Kernel restrictions still apply; any uncertain
// matching child fails closed. No listening socket or private Playwright API.
func InspectOwned(ctx context.Context, request InspectRequest) (OwnershipRecord, error) {
	return inspectOwned(ctx, request, ownedInspectionOps{process.PidsWithContext, getOwnedProcess, process.PidExistsWithContext})
}

func inspectOwned(ctx context.Context, request InspectRequest, ops ownedInspectionOps) (OwnershipRecord, error) {
	if err := validateInspectRequest(request); err != nil {
		return OwnershipRecord{}, err
	}
	pids, err := ops.pids(ctx)
	if err != nil {
		return OwnershipRecord{}, ownedInspectionError{stage: "enumerate"}
	}
	var children []ownedCandidate
	for _, pid := range pids {
		if ctx.Err() != nil {
			return OwnershipRecord{}, ownedInspectionError{stage: "cancelled"}
		}
		p, err := ops.get(ctx, pid)
		if err != nil {
			continue // unrelated inaccessible processes are not ownership evidence.
		}
		parent, err := p.PpidWithContext(ctx)
		if err != nil {
			continue
		}
		if int(parent) != request.OwnerPID {
			continue
		}
		started, err := p.CreateTimeWithContext(ctx)
		if err != nil {
			if goneProcess(err) || corroboratedGone(ctx, ops, pid, 0) {
				continue
			}
			return OwnershipRecord{}, inspectionFailure(ctx, "start", p)
		}
		exe, err := p.ExeWithContext(ctx)
		if err != nil {
			if goneProcess(err) || corroboratedGone(ctx, ops, pid, started) {
				continue
			}
			return OwnershipRecord{}, inspectionFailure(ctx, "executable", p)
		}
		if !selectedExecutable(request, physical(exe)) {
			continue
		}
		args, err := p.CmdlineSliceWithContext(ctx)
		if err != nil {
			if goneProcess(err) || corroboratedGone(ctx, ops, pid, started) {
				continue
			}
			return OwnershipRecord{}, inspectionFailure(ctx, "arguments", p)
		}
		cwd, err := p.CwdWithContext(ctx)
		if err != nil {
			if goneProcess(err) || corroboratedGone(ctx, ops, pid, started) {
				continue
			}
			return OwnershipRecord{}, inspectionFailure(ctx, "cwd", p)
		}
		children = append(children, ownedCandidate{pid: int(pid), parent: int(parent), executable: physical(exe), cwd: cwd, started: started, args: args})
	}
	if ctx.Err() != nil {
		return OwnershipRecord{}, ownedInspectionError{stage: "cancelled"}
	}
	return selectOwned(request, children)
}

// Darwin libproc can report a generic error when a child exits between reads.
// Treat that as disappearance only when a fresh OS check proves the original
// process is absent or its creation identity changed. A live unreadable process
// remains an error; error text is never used as evidence.
func corroboratedGone(ctx context.Context, ops ownedInspectionOps, pid int32, started int64) bool {
	if ops.exists == nil || ctx.Err() != nil {
		return false
	}
	exists, err := ops.exists(ctx, pid)
	if err != nil {
		return false
	}
	if !exists {
		return true
	}
	if started <= 0 {
		return false
	}
	fresh, err := ops.get(ctx, pid)
	if goneProcess(err) {
		return true
	}
	if err != nil {
		return false
	}
	now, err := fresh.CreateTimeWithContext(ctx)
	return err == nil && now > 0 && now != started
}

func validateInspectRequest(r InspectRequest) error {
	if r.OwnerPID <= 1 || r.OwnerPID > math.MaxInt32 || r.TaskID == "" || r.Generation == "" || r.JobID == "" || !filepath.IsAbs(r.Worktree) || !filepath.IsAbs(r.Executable) || !selectedExecutable(r, r.Executable) {
		return ownedInspectionError{stage: "request"}
	}
	return nil
}

func selectedExecutable(r InspectRequest, exe string) bool {
	for _, allowed := range r.Executables {
		if exe == allowed {
			return true
		}
	}
	return false
}

func selectOwned(r InspectRequest, candidates []ownedCandidate) (OwnershipRecord, error) {
	if err := validateInspectRequest(r); err != nil {
		return OwnershipRecord{}, err
	}
	var found []OwnershipRecord
	for _, p := range candidates {
		if p.parent != r.OwnerPID || !selectedExecutable(r, p.executable) {
			continue
		}
		// Any pre-existing selected browser child blocks a new launch, even
		// when its profile or operation state cannot be proven.
		if r.CheckEmpty {
			return OwnershipRecord{}, ownedInspectionError{stage: "preexisting"}
		}
		if p.executable != r.Executable || p.pid <= 1 || p.started <= 0 {
			return OwnershipRecord{}, ownedInspectionError{stage: "identity"}
		}
		rel, err := filepath.Rel(physical(r.Worktree), physical(p.cwd))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return OwnershipRecord{}, ownedInspectionError{stage: "worktree"}
		}
		var profile string
		pipe := false
		for _, arg := range p.args {
			if arg == "--remote-debugging-pipe" {
				pipe = true
			}
			if strings.HasPrefix(arg, "--type=") {
				return OwnershipRecord{}, ownedInspectionError{stage: "helper"}
			}
			if value, ok := strings.CutPrefix(arg, "--user-data-dir="); ok {
				if profile != "" {
					return OwnershipRecord{}, ownedInspectionError{stage: "profile"}
				}
				profile = value
			}
		}
		if !pipe || !filepath.IsAbs(profile) || !strings.HasPrefix(filepath.Base(profile), "playwright_chromiumdev_profile-") {
			return OwnershipRecord{}, ownedInspectionError{stage: "profile"}
		}
		found = append(found, OwnershipRecord{Version: 1, TaskID: r.TaskID, Generation: r.Generation, JobID: r.JobID, Ownership: "owned", OwnerPID: r.OwnerPID, BrowserPID: p.pid, ProcessStart: strconv.FormatInt(p.started, 10), Executable: p.executable, Profile: profile, Engine: "chromium", Revision: "1255", Headed: r.Headed})
	}
	if r.CheckEmpty {
		return OwnershipRecord{}, nil
	}
	if len(found) != 1 {
		return OwnershipRecord{}, ownedInspectionError{stage: "root_count"}
	}
	return found[0], nil
}

func goneProcess(err error) bool {
	return err != nil && (errors.Is(err, process.ErrorProcessNotRunning) || errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH))
}
