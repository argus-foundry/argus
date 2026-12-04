package browserproc

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/shirou/gopsutil/v4/process"
)

// Opt-in diagnostic: inspect only this test process through supported OS APIs.
// Never enumerates or opens another user's/agent's process.
func TestOwnProcessInspectionProbe(t *testing.T) {
	if os.Getenv("ARGUS_BROWSER_INSPECT_PROBE") != "1" {
		t.Skip("explicit own-process probe only")
	}
	pid := os.Getpid()
	if pid <= 0 || pid > math.MaxInt32 {
		t.Fatal("invalid test PID")
		return
	}
	p, err := process.NewProcess(int32(pid))
	testutil.NoError(t, err)
	started, err := p.CreateTime()
	testutil.NoError(t, err)
	testutil.Equal(t, started > 0, true)
	_, err = p.Exe()
	testutil.NoError(t, err)
	_, err = p.CmdlineSlice()
	testutil.NoError(t, err)
	_, err = p.Cwd()
	testutil.NoError(t, err)
	_, err = p.Ppid()
	testutil.NoError(t, err)
	statuses, err := (ownedOSProcess{p}).StatusWithContext(context.Background())
	testutil.NoError(t, err)
	for _, status := range statuses {
		testutil.Equal(t, status == process.Zombie, false)
	}

	// Check that descendant discovery works too, without mistaking a blanket
	// process-enumeration denial for a successful negative identity check.
	r := InspectRequest{TaskID: "probe", Generation: "probe", JobID: "probe", OwnerPID: os.Getpid(), Worktree: t.TempDir(), Executable: "/not-installed-probe", Executables: []string{"/not-installed-probe"}, CheckEmpty: true}
	_, err = InspectOwned(context.Background(), r)
	testutil.NoError(t, err)
	child := exec.Command("sleep", "30")
	testutil.NoError(t, child.Start())
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
	pid = child.Process.Pid
	if pid <= 0 || pid > math.MaxInt32 {
		t.Fatal("invalid child PID")
		return
	}
	cp, err := process.NewProcess(int32(pid))
	testutil.NoError(t, err)
	exe, err := cp.Exe()
	testutil.NoError(t, err)
	r.Executable, err = filepath.EvalSymlinks(exe)
	testutil.NoError(t, err)
	r.Executables = []string{r.Executable}
	_, err = InspectOwned(context.Background(), r)
	testutil.ErrorIs(t, err, ErrOwnedInspection)
}
