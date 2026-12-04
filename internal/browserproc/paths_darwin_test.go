package browserproc

import (
	"context"
	"fmt"
	"math"
	"os"
	"runtime"
	"sync"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/shirou/gopsutil/v4/process"
)

//go:noinline
func readPathsAtDepth(depth int, p ownedOSProcess) (string, string, error) {
	var padding [128]byte
	if depth > 0 {
		return readPathsAtDepth(depth-1, p)
	}
	exe, err := p.ExeWithContext(context.Background())
	if err != nil {
		return "", "", err
	}
	cwd, err := p.CwdWithContext(context.Background())
	runtime.KeepAlive(padding)
	return exe, cwd, err
}

func TestOwnedDarwinPathsSurviveStackGrowth(t *testing.T) {
	pid := os.Getpid()
	if pid <= 0 || pid > math.MaxInt32 {
		t.Fatal("invalid test PID")
		return
	}
	p, err := process.NewProcess(int32(pid))
	testutil.NoError(t, err)
	exe, err := os.Executable()
	testutil.NoError(t, err)
	cwd, err := os.Getwd()
	testutil.NoError(t, err)
	for depth := 0; depth < 100; depth++ {
		var wg sync.WaitGroup
		for i := 0; i < 30; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				gotExe, gotCWD, err := readPathsAtDepth(depth, ownedOSProcess{p})
				testutil.NoError(t, err)
				testutil.Equal(t, physical(gotExe), physical(exe))
				testutil.Equal(t, physical(gotCWD), physical(cwd))
			}()
		}
		wg.Wait()
	}
}

func TestOwnedDarwinPathsFailClosed(t *testing.T) {
	for _, cwd := range []bool{false, true} {
		t.Run(fmt.Sprint(cwd), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			_, err := readDarwinPath(ctx, 12345, cwd)
			testutil.ErrorIs(t, err, context.Canceled)
			// -1 cannot identify a process and never broadens to another PID.
			_, err = readDarwinPath(context.Background(), -1, cwd)
			testutil.ErrorIs(t, err, ErrOwnedInspection)
		})
	}
}
