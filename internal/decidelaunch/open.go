// Package decidelaunch opens the authenticated Argus Decide page in a browser.
package decidelaunch

import (
	"context"
	_ "embed"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/argus-foundry/argus/internal/uxlog"
)

//go:embed reuse.applescript
var reuseScript string

var deniedOnce sync.Once

// Open tries an iTerm2 browser tab beside Argus, then reuse of a Decide tab
// in the default browser, before passing the original URL to the standard
// browser opener. The URL contains a one-time ticket: never log it.
func Open(rawURL string, fallback func(string) error) error {
	return open(runtime.GOOS, rawURL, runScript, fallback)
}

func open(platform, rawURL string, run func(context.Context, string, string) (string, error), fallback func(string) error) error {
	if platform != "darwin" {
		return fallback(rawURL)
	}
	target, err := url.Parse(rawURL)
	if err != nil || target.Host == "" || target.User != nil || target.EscapedPath() != "/decide" ||
		(target.Scheme != "http" && target.Scheme != "https") {
		return fallback(rawURL)
	}
	fragment, err := url.ParseQuery(target.Fragment)
	if err != nil || fragment.Get("ticket") == "" {
		return fallback(rawURL)
	}
	if openITermTab(rawURL) {
		return nil
	}
	page := target.Scheme + "://" + target.Host + target.EscapedPath()
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	result, err := run(ctx, page, "#"+fragment.Encode())
	switch {
	case ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		uxlog.Log("[decide] tab reuse timed out")
	case err != nil:
		uxlog.Log("[decide] tab reuse script failed")
	default:
		switch strings.TrimSpace(result) {
		case "reused":
			uxlog.Log("[decide] reused browser tab")
			return nil
		case "denied":
			deniedOnce.Do(func() { uxlog.Log("[decide] browser automation denied; using standard opener") })
		case "no-match":
			uxlog.Log("[decide] no matching browser tab")
		case "unsupported":
			uxlog.Log("[decide] default browser does not support tab reuse")
		default:
			uxlog.Log("[decide] tab reuse unavailable")
		}
	}
	return fallback(rawURL)
}

// Environment variables carrying the launch to reuse.applescript. The
// fragment holds the one-time ticket, so it must never be an osascript
// argument: argv is visible to every local user in `ps`.
const (
	envDecidePage     = "ARGUS_DECIDE_PAGE"
	envDecideFragment = "ARGUS_DECIDE_FRAGMENT"
)

func runScript(ctx context.Context, page, fragment string) (string, error) {
	out, err := reuseCommand(ctx, page, fragment).Output()
	return string(out), err
}

// reuseCommand builds (without starting) the osascript child that runs the
// embedded reuse script, with the page and fragment in its environment.
func reuseCommand(ctx context.Context, page, fragment string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-")
	cmd.Stdin = strings.NewReader(reuseScript)
	cmd.Env = reuseEnv(os.Environ(), page, fragment)
	return cmd
}

// reuseEnv returns base plus the launch variables, without modifying base.
// os/exec keeps the last value of a duplicated key, so these win over any
// inherited value.
func reuseEnv(base []string, page, fragment string) []string {
	return append(slices.Clip(base), envDecidePage+"="+page, envDecideFragment+"="+fragment)
}
