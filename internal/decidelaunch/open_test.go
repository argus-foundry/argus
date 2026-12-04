package decidelaunch

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestOpen(t *testing.T) {
	const target = "http://127.0.0.1:7743/decide?role=23&focus=17#t=secret"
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
				testutil.Equal(t, fragment, "#launch=role%3D23%26focus%3D17&t=secret")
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
		testutil.Equal(t, fragment, "#board=4&item=17&launch=&ticket=secret")
		return "reused", nil
	}
	testutil.NoError(t, open("darwin", target, run, func(string) error { return errors.New("unexpected fallback") }))
	testutil.True(t, reused)
}
