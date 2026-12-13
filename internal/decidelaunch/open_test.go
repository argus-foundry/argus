package decidelaunch

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestOpen(t *testing.T) {
	const target = "http://127.0.0.1:7743/decide#ticket=secret&board=23&item=17"
	for _, tc := range []struct {
		name, platform, result string
		runErr, openErr        error
		wantScript, wantOpen   bool
	}{
		{name: "found", platform: "darwin", result: "reused\n", wantScript: true},
		{name: "not found", platform: "darwin", result: "no-match\n", wantScript: true, wantOpen: true},
		{name: "denied", platform: "darwin", result: "denied\n", wantScript: true, wantOpen: true},
		{name: "timeout", platform: "darwin", runErr: context.DeadlineExceeded, wantScript: true, wantOpen: true},
		{name: "unsupported", platform: "darwin", result: "unsupported\n", wantScript: true, wantOpen: true},
		{name: "script failed", platform: "darwin", runErr: errors.New("script failed"), wantScript: true, wantOpen: true},
		{name: "other platform", platform: "linux", wantOpen: true},
		{name: "fallback failed", platform: "darwin", result: "no-match", wantScript: true, wantOpen: true, openErr: errors.New("open failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ran, opened bool
			run := func(ctx context.Context, page, fragment string) (string, error) {
				ran = true
				deadline, ok := ctx.Deadline()
				testutil.Equal(t, ok && time.Until(deadline) > 0 && time.Until(deadline) <= 1500*time.Millisecond, true)
				testutil.Equal(t, page, "http://127.0.0.1:7743/decide")
				testutil.Equal(t, fragment, "#board=23&item=17&ticket=secret")
				return tc.result, tc.runErr
			}
			fallback := func(rawURL string) error {
				opened = true
				testutil.Equal(t, rawURL, target)
				return tc.openErr
			}
			testutil.ErrorIs(t, open(tc.platform, target, run, fallback), tc.openErr)
			testutil.Equal(t, ran, tc.wantScript)
			testutil.Equal(t, opened, tc.wantOpen)
		})
	}
}

func TestReuseTakkDecideTab(t *testing.T) {
	const target = "http://127.0.0.1:7743/decide#ticket=secret&board=4&item=17"
	var reused bool
	run := func(_ context.Context, page, fragment string) (string, error) {
		reused = true
		testutil.Equal(t, page, "http://127.0.0.1:7743/decide")
		testutil.Equal(t, fragment, "#board=4&item=17&ticket=secret")
		return "reused", nil
	}
	testutil.NoError(t, open("darwin", target, run, func(string) error { return errors.New("unexpected fallback") }))
	testutil.True(t, reused)
}

// The default-browser reuse script gets the page and the ticketed fragment
// through its environment, never on the osascript command line (visible to
// every local user in `ps`).
func TestReuseCommand_KeepsTicketOffArgv(t *testing.T) {
	const (
		page     = "http://127.0.0.1:7743/decide"
		fragment = "#board=23&item=17&ticket=secret-ticket"
	)
	cmd := reuseCommand(context.Background(), page, fragment)
	testutil.DeepEqual(t, cmd.Args, []string{"/usr/bin/osascript", "-"})
	for _, a := range cmd.Args {
		testutil.False(t, strings.Contains(a, "ticket"))
		testutil.False(t, strings.Contains(a, "127.0.0.1"))
	}
	testutil.Equal(t, cmd.Path, "/usr/bin/osascript")
	n := len(cmd.Env)
	testutil.True(t, n >= 2)
	testutil.DeepEqual(t, cmd.Env[n-2:], []string{"ARGUS_DECIDE_PAGE=" + page, "ARGUS_DECIDE_FRAGMENT=" + fragment})
	script, err := io.ReadAll(cmd.Stdin)
	testutil.NoError(t, err)
	testutil.Equal(t, string(script), reuseScript)
}

func TestReuseEnv(t *testing.T) {
	base := []string{"HOME=/h", "ARGUS_DECIDE_PAGE=stale"}
	got := reuseEnv(base, "P", "#F")
	// Later entries win in os/exec, so a stale inherited value is overridden.
	testutil.DeepEqual(t, got, []string{"HOME=/h", "ARGUS_DECIDE_PAGE=stale", "ARGUS_DECIDE_PAGE=P", "ARGUS_DECIDE_FRAGMENT=#F"})
	testutil.DeepEqual(t, base, []string{"HOME=/h", "ARGUS_DECIDE_PAGE=stale"})
}

func TestReuseScript_ReadsEnvironment(t *testing.T) {
	testutil.False(t, strings.Contains(reuseScript, "argv"))
	testutil.Contains(t, reuseScript, `set decidePage to system attribute "ARGUS_DECIDE_PAGE"`)
	testutil.Contains(t, reuseScript, `set launchFragment to system attribute "ARGUS_DECIDE_FRAGMENT"`)
}
