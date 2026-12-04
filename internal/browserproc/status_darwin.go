package browserproc

import (
	"context"

	"github.com/shirou/gopsutil/v4/process"
	"golang.org/x/sys/unix"
)

// gopsutil's Darwin Status shells out to ps, unlike its other identity APIs.
// Read the kernel status directly so nested sandboxes keep enforcing their
// normal restrictions without needing that executable.
func (p ownedOSProcess) StatusWithContext(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	k, err := unix.SysctlKinfoProc("kern.proc.pid", int(p.Pid))
	if err != nil {
		return nil, err
	}
	if k.Proc.P_pid != p.Pid {
		return nil, ErrOwnedInspection
	}
	const darwinZombie = 5 // SZOMB in Darwin's sys/proc.h: awaiting parent collection.
	if k.Proc.P_stat == darwinZombie {
		return []string{process.Zombie}, nil
	}
	return nil, nil
}
