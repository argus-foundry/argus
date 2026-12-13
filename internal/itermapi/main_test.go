package itermapi

import (
	"context"
	"os"
	"testing"

	"github.com/argus-foundry/argus/internal/testenv"
	"github.com/argus-foundry/argus/internal/testutil"
)

// disarmedOsascriptBin is a path that never exists, so even a direct
// defaultRunOsascript call cannot reach the real osascript.
const disarmedOsascriptBin = "/nonexistent/argus-test-osascript"

// TestMain disarms every seam that could reach the host: the real
// osascript (which would prompt iTerm2 for a cookie) and the real iTerm2 API
// socket under $HOME. The stubs panic so a test that forgets to install its
// own fake fails loudly instead of quietly talking to iTerm2. Tests that
// need a seam set it explicitly (stubOsascript, useSocketPath).
func TestMain(m *testing.M) {
	osascriptBin = disarmedOsascriptBin
	runOsascript = func(context.Context, string) ([]byte, error) {
		panic("itermapi test: runOsascript seam not stubbed (use stubOsascript)")
	}
	socketPathFunc = func() (string, error) {
		panic("itermapi test: socketPathFunc seam not stubbed (use useSocketPath)")
	}
	os.Exit(testenv.Main(m))
}

func TestEnvScrubbed(t *testing.T) { testenv.AssertScrubbed(t) }

func TestSeamsDisarmed(t *testing.T) {
	testutil.Equal(t, osascriptBin, disarmedOsascriptBin)
	for name, call := range map[string]func(){
		"runOsascript":   func() { _, _ = runOsascript(context.Background(), authScript) },
		"socketPathFunc": func() { _, _ = socketPathFunc() },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() { testutil.True(t, recover() != nil) }()
			call()
		})
	}
}
