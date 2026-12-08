// Package prereq is the pure prerequisite-check engine behind `argus doctor`.
// Every external effect (PATH lookup, running a CLI, dialing the daemon) is an
// injected probe, so each branch is unit-testable. Checks only observe: they
// never install, modify, or sign in to anything.
package prereq

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Status is the outcome of one check. Only Fail makes `argus doctor` exit 1.
type Status string

const (
	OK      Status = "ok"
	Warn    Status = "warn"
	Fail    Status = "fail"
	Skip    Status = "skip"
	Unknown Status = "unknown"
)

// Result is one check outcome. ID is the stable contract (never the Detail).
type Result struct {
	ID     string `json:"id"`
	Status Status `json:"status"`
	Detail string `json:"detail"`
	Fix    string `json:"fix"`
}

// RunFunc runs a command and returns its combined stdout. A nil error means
// exit 0; the output is returned even when the error is non-nil.
type RunFunc func(ctx context.Context, name string, args ...string) (string, error)

// Probes are the injected side effects.
type Probes struct {
	GOOS            string
	LookPath        func(name string) (string, error)
	Run             RunFunc
	DaemonReachable func(ctx context.Context) error
}

// AuthState is a sign-in probe's verdict.
type AuthState int

const (
	AuthUnknown AuthState = iota
	AuthSignedIn
	AuthSignedOut
)

// AuthResult is what a backend's sign-in probe reports.
type AuthResult struct {
	State  AuthState
	Detail string
}

// AuthProbe checks sign-in with the CLI's own status command. It must never
// read credential files.
type AuthProbe func(ctx context.Context, run RunFunc) AuthResult

// Backend describes one selected backend CLI.
type Backend struct {
	Name       string
	Label      string
	Binaries   []string
	InstallFix string
	LoginFix   string
	Auth       AuthProbe // nil = sign-in can't be checked
	// Optional backends (configured but not the default) report Warn instead of
	// Fail, so a missing CLI you never use doesn't fail the run.
	Optional bool
}

// Selection is what to check beyond the fixed toolchain.
type Selection struct {
	Backends []Backend
}

const (
	probeTimeout  = 5 * time.Second
	daemonTimeout = 2 * time.Second
	minGitMajor   = 2
	minGitMinor   = 38
)

// Run evaluates the whole catalog in a stable order.
func Run(ctx context.Context, p Probes, sel Selection) []Result {
	var rs []Result
	rs = append(rs, checkPlatform(p))
	rs = append(rs, checkGit(ctx, p))
	rs = append(rs, checkOptional(p, "go", "go.toolchain", "Go is needed only to install or update Argus", "brew install go"))
	rs = append(rs, checkOptional(p, "sandbox-exec", "sandbox.exec", "agent sandboxing is unavailable", "sandbox-exec ships in /usr/bin on macOS; make sure /usr/bin is on PATH"))
	for _, b := range sel.Backends {
		for _, r := range checkBackend(ctx, p, b) {
			if b.Optional && r.Status == Fail {
				r.Status = Warn
				r.Detail += " (optional: only needed if you use this backend)"
			}
			rs = append(rs, r)
		}
	}
	rs = append(rs, checkDaemon(ctx, p))
	rs = append(rs, checkGh(ctx, p)...)
	rs = append(rs, checkOptional(p, "tailscale", "tailscale.installed", "remote access over Tailscale is unavailable", "brew install --cask tailscale"))
	return rs
}

// HasFail reports whether any result is a Fail.
func HasFail(rs []Result) bool {
	for _, r := range rs {
		if r.Status == Fail {
			return true
		}
	}
	return false
}

func checkPlatform(p Probes) Result {
	if p.GOOS == "darwin" {
		return Result{ID: "platform.macos", Status: OK, Detail: "macOS"}
	}
	return Result{ID: "platform.macos", Status: Fail, Detail: "Argus currently supports macOS only (running on " + p.GOOS + ")", Fix: "run Argus on a Mac"}
}

var gitVersionRE = regexp.MustCompile(`(\d+)\.(\d+)`)

func parseGitVersion(s string) (major, minor int, ok bool) {
	m := gitVersionRE.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, false
	}
	major, _ = strconv.Atoi(m[1])
	minor, _ = strconv.Atoi(m[2])
	return major, minor, true
}

func checkGit(ctx context.Context, p Probes) Result {
	const id = "git.version"
	if _, err := p.LookPath("git"); err != nil {
		return Result{ID: id, Status: Fail, Detail: "git not found on PATH", Fix: "xcode-select --install   (or: brew install git)"}
	}
	out, err := run(ctx, p, "git", "--version")
	if err != nil {
		return Result{ID: id, Status: Fail, Detail: "git --version failed: " + err.Error(), Fix: "brew reinstall git"}
	}
	maj, min, ok := parseGitVersion(out)
	if !ok {
		return Result{ID: id, Status: Fail, Detail: "could not parse git version from " + oneLine(out), Fix: "brew reinstall git"}
	}
	if maj < minGitMajor || (maj == minGitMajor && min < minGitMinor) {
		return Result{ID: id, Status: Fail, Detail: fmt.Sprintf("git %d.%d is too old; Argus needs 2.38+ for worktree add --orphan", maj, min), Fix: "brew install git   (or: brew upgrade git)"}
	}
	return Result{ID: id, Status: OK, Detail: fmt.Sprintf("git %d.%d", maj, min)}
}

// checkOptional is a found-on-PATH check that warns at most.
func checkOptional(p Probes, bin, id, degraded, fix string) Result {
	path, err := p.LookPath(bin)
	if err != nil {
		return Result{ID: id, Status: Warn, Detail: bin + " not found; " + degraded, Fix: fix}
	}
	return Result{ID: id, Status: OK, Detail: path}
}

func checkGh(ctx context.Context, p Probes) []Result {
	inst := checkOptional(p, "gh", "gh.installed", "the PR-status indicator and open-PR key are unavailable", "brew install gh")
	if inst.Status != OK {
		return []Result{inst, {ID: "gh.auth", Status: Skip, Detail: "gh is not installed"}}
	}
	if _, err := run(ctx, p, "gh", "auth", "status"); err != nil {
		return []Result{inst, {ID: "gh.auth", Status: Warn, Detail: "gh is not signed in; PR features are unavailable", Fix: "gh auth login"}}
	}
	return []Result{inst, {ID: "gh.auth", Status: OK, Detail: "signed in"}}
}

func checkDaemon(ctx context.Context, p Probes) Result {
	ctx, cancel := context.WithTimeout(ctx, daemonTimeout)
	defer cancel()
	if err := p.DaemonReachable(ctx); err != nil {
		return Result{ID: "daemon.reachable", Status: Warn, Detail: "daemon not reachable: " + err.Error(), Fix: "argus daemon start"}
	}
	return Result{ID: "daemon.reachable", Status: OK, Detail: "daemon socket accepts connections"}
}

func checkBackend(ctx context.Context, p Probes, b Backend) []Result {
	binID := "backend." + b.Name + ".binary"
	authID := "backend." + b.Name + ".auth"
	var path, bin string
	for _, name := range b.Binaries {
		if pa, err := p.LookPath(name); err == nil {
			path, bin = pa, name
			break
		}
	}
	if path == "" {
		fix := b.InstallFix
		if fix == "" {
			fix = "install " + b.Label + " and make sure it is on PATH"
		}
		return []Result{
			{ID: binID, Status: Fail, Detail: strings.Join(b.Binaries, "/") + " not found on PATH", Fix: fix},
			{ID: authID, Status: Skip, Detail: "CLI not installed"},
		}
	}
	if out, err := run(ctx, p, path, "--version"); err != nil {
		return []Result{
			{ID: binID, Status: Fail, Detail: bin + " --version failed: " + err.Error(), Fix: "run `" + bin + " --version` in a terminal to see the error, then reinstall"},
			{ID: authID, Status: Skip, Detail: "CLI not runnable"},
		}
	} else {
		return []Result{
			{ID: binID, Status: OK, Detail: path + " (" + oneLine(out) + ")"},
			checkAuth(ctx, p, b, bin, authID),
		}
	}
}

func checkAuth(ctx context.Context, p Probes, b Backend, bin, id string) Result {
	unknownFix := "run `" + bin + "` once in a terminal and sign in"
	if b.Auth == nil {
		return Result{ID: id, Status: Unknown, Detail: "sign-in can't be checked; run `" + bin + "` once in a terminal", Fix: unknownFix}
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	switch r := b.Auth(ctx, p.Run); r.State {
	case AuthSignedIn:
		d := "signed in"
		if r.Detail != "" {
			d += ": " + r.Detail
		}
		return Result{ID: id, Status: OK, Detail: d}
	case AuthSignedOut:
		fix := b.LoginFix
		if fix == "" {
			fix = unknownFix
		}
		return Result{ID: id, Status: Fail, Detail: "not signed in", Fix: fix}
	default:
		d := "sign-in state could not be determined"
		if r.Detail != "" {
			d += ": " + r.Detail
		}
		return Result{ID: id, Status: Unknown, Detail: d, Fix: unknownFix}
	}
}

// run applies the per-probe 5s timeout.
func run(ctx context.Context, p Probes, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	return p.Run(ctx, name, args...)
}

func oneLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

var marks = map[Status]string{OK: "ok  ", Warn: "WARN", Fail: "FAIL", Skip: "skip", Unknown: "?   "}

// Render formats results as the doctor Prerequisites section; every non-ok row
// with a fix prints it on its own line.
func Render(rs []Result) string {
	w := 0
	for _, r := range rs {
		w = max(w, len(r.ID))
	}
	var b strings.Builder
	b.WriteString("Prerequisites:\n")
	for _, r := range rs {
		fmt.Fprintf(&b, "  [%s] %-*s  %s\n", marks[r.Status], w, r.ID, r.Detail)
		if r.Status != OK && r.Fix != "" {
			fmt.Fprintf(&b, "         %*s  fix: %s\n", w, "", r.Fix)
		}
	}
	return b.String()
}

// JSON renders results as an indented JSON array ([] when empty).
func JSON(rs []Result) ([]byte, error) {
	if rs == nil {
		rs = []Result{}
	}
	return json.MarshalIndent(rs, "", "  ")
}
