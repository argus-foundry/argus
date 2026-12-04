package browserproc

import (
	"errors"
	"syscall"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestStopRejectsReusedPIDWithIdenticalArguments(t *testing.T) {
	for _, phase := range []string{"before TERM", "before KILL", "unavailable"} {
		t.Run(phase, func(t *testing.T) {
			fakeInspection(t)
			oldStart, oldSignal, oldWait := processStarted, signal, wait
			t.Cleanup(func() { processStarted, signal, wait = oldStart, oldSignal, oldWait })
			started := int64(1000)
			processStarted = func(int) (int64, error) { return started, nil }
			found, err := Scan(testRoot)
			testutil.NoError(t, err)
			var sent []syscall.Signal
			signal = func(_ int, sig syscall.Signal) error { sent = append(sent, sig); return nil }
			wait = func(time.Duration, <-chan struct{}) bool { started++; return true }
			if phase == "before TERM" {
				started++
			} else if phase == "unavailable" {
				processStarted = func(int) (int64, error) { return 0, errors.New("unavailable") }
			}
			Stop(found, Options{})
			want := 0
			if phase == "before KILL" {
				want = 2
			}
			testutil.Equal(t, len(sent), want)
			for _, sig := range sent {
				testutil.Equal(t, sig, syscall.SIGTERM)
			}
		})
	}
}

func TestScanStartIdentityFailureIsCandidateLocal(t *testing.T) {
	fakeInspection(t)
	old := processStarted
	t.Cleanup(func() { processStarted = old })
	processStarted = func(pid int) (int64, error) {
		if pid == 21 {
			return 0, errors.New("vanished")
		}
		return 1000, nil
	}
	found, err := Scan(testRoot)
	var partial *PartialInspectionError
	testutil.Equal(t, errors.As(err, &partial), true)
	testutil.DeepEqual(t, partial.PIDs, []int{21})
	testutil.Equal(t, len(found), 1)
	testutil.Equal(t, found[0].Started, int64(1000))
}

func TestExactBundledExecutables(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		root, helper  bool
	}{
		{"full mac", "/cache/chromium-1255/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing", true, true},
		{"shell mac", "/cache/chromium_headless_shell-1255/chrome-headless-shell-mac-arm64/chrome-headless-shell", true, true},
		{"full linux", "/cache/chromium-1255/chrome-linux64/chrome", true, true},
		{"helper", "/cache/Google Chrome for Testing.app/Contents/Frameworks/Google Chrome for Testing Framework.framework/Versions/159.0.8154.6/Helpers/Google Chrome for Testing Helper.app/Contents/MacOS/Google Chrome for Testing Helper", false, true},
		{"renderer", "/cache/Google Chrome for Testing.app/Contents/Frameworks/Google Chrome for Testing Framework.framework/Versions/159.0.8154.6/Helpers/Google Chrome for Testing Helper (Renderer).app/Contents/MacOS/Google Chrome for Testing Helper (Renderer)", false, true},
		{"suffix impostor", "/cache/Google Chrome.app/Contents/MacOS/Google Chrome Helper malware", false, false},
		{"argument mention", "node /cache/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Equal(t, browserExe(tc.command+" --type=renderer"), tc.root)
			testutil.Equal(t, helperExe(tc.command+" --type=renderer"), tc.helper)
		})
	}
}
