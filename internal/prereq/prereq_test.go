package prereq

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

// fakeProbes builds healthy probes; tests override single fields.
func fakeProbes() Probes {
	have := map[string]bool{"git": true, "go": true, "sandbox-exec": true, "claude": true, "gh": true, "tailscale": true}
	return Probes{
		GOOS: "darwin",
		LookPath: func(n string) (string, error) {
			if have[n] {
				return "/usr/bin/" + n, nil
			}
			return "", errors.New("not found")
		},
		Run: func(_ context.Context, name string, args ...string) (string, error) {
			if name == "git" {
				return "git version 2.43.0\n", nil
			}
			return "1.0\n", nil
		},
		DaemonReachable: func(context.Context) error { return nil },
	}
}

func byID(t *testing.T, rs []Result, id string) Result {
	t.Helper()
	for _, r := range rs {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no result %q in %v", id, rs)
	return Result{}
}

func claudeSel(auth AuthProbe) Selection {
	return Selection{Backends: []Backend{{
		Name: "claude", Label: "Claude Code", Binaries: []string{"claude"},
		InstallFix: "npm install -g @anthropic-ai/claude-code", LoginFix: "claude auth login", Auth: auth,
	}}}
}

func TestRun_Healthy(t *testing.T) {
	sel := claudeSel(func(context.Context, RunFunc) AuthResult { return AuthResult{State: AuthSignedIn, Detail: "a@b.c"} })
	rs := Run(context.Background(), fakeProbes(), sel)
	for _, r := range rs {
		testutil.Equal(t, r.Status, OK)
	}
	testutil.Equal(t, HasFail(rs), false)
	testutil.Equal(t, byID(t, rs, "backend.claude.auth").Detail, "signed in: a@b.c")
}

func TestRun_Platform(t *testing.T) {
	p := fakeProbes()
	p.GOOS = "linux"
	r := byID(t, Run(context.Background(), p, Selection{}), "platform.macos")
	testutil.Equal(t, r.Status, Fail)
	testutil.Contains(t, r.Detail, "Argus currently supports macOS only")
	testutil.Equal(t, r.Fix != "", true)
}

func TestGitVersion(t *testing.T) {
	cases := []struct {
		name   string
		out    string
		look   bool
		runErr error
		want   Status
	}{
		{"ok", "git version 2.38.0", true, nil, OK},
		{"apple suffix", "git version 2.39.5 (Apple Git-154)", true, nil, OK},
		{"newer major", "git version 3.0.1", true, nil, OK},
		{"old", "git version 2.30.1", true, nil, Fail},
		{"missing", "", false, nil, Fail},
		{"run error", "", true, errors.New("boom"), Fail},
		{"garbage", "hello", true, nil, Fail},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := fakeProbes()
			if !tc.look {
				p.LookPath = func(string) (string, error) { return "", errors.New("nf") }
			}
			p.Run = func(context.Context, string, ...string) (string, error) { return tc.out, tc.runErr }
			r := byID(t, Run(context.Background(), p, Selection{}), "git.version")
			testutil.Equal(t, r.Status, tc.want)
			if tc.want != OK {
				testutil.Equal(t, r.Fix != "", true)
			}
		})
	}
}

func TestGoAndSandboxAndOptionalWarnOnly(t *testing.T) {
	p := fakeProbes()
	p.LookPath = func(n string) (string, error) {
		if n == "git" {
			return "/usr/bin/git", nil
		}
		return "", errors.New("nf")
	}
	rs := Run(context.Background(), p, Selection{})
	for _, id := range []string{"go.toolchain", "sandbox.exec", "gh.installed", "tailscale.installed"} {
		r := byID(t, rs, id)
		testutil.Equal(t, r.Status, Warn)
		testutil.Equal(t, r.Fix != "", true)
	}
	testutil.Contains(t, byID(t, rs, "gh.installed").Detail, "PR")
	testutil.Equal(t, byID(t, rs, "gh.auth").Status, Skip)
	testutil.Equal(t, HasFail(rs), false)
}

func TestGhAuth(t *testing.T) {
	p := fakeProbes()
	p.Run = func(_ context.Context, name string, args ...string) (string, error) {
		if name == "gh" {
			return "", errors.New("exit 1")
		}
		return "git version 2.43.0", nil
	}
	r := byID(t, Run(context.Background(), p, Selection{}), "gh.auth")
	testutil.Equal(t, r.Status, Warn)
	testutil.Equal(t, r.Fix, "gh auth login")
}

func TestBackendBinary(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		p := fakeProbes()
		orig := p.LookPath
		p.LookPath = func(n string) (string, error) {
			if n == "claude" {
				return "", errors.New("nf")
			}
			return orig(n)
		}
		rs := Run(context.Background(), p, claudeSel(nil))
		r := byID(t, rs, "backend.claude.binary")
		testutil.Equal(t, r.Status, Fail)
		testutil.Equal(t, r.Fix, "npm install -g @anthropic-ai/claude-code")
		testutil.Equal(t, byID(t, rs, "backend.claude.auth").Status, Skip)
		testutil.Equal(t, HasFail(rs), true)
	})
	t.Run("second binary name resolves", func(t *testing.T) {
		p := fakeProbes()
		sel := Selection{Backends: []Backend{{Name: "x", Binaries: []string{"nope", "claude"}}}}
		testutil.Equal(t, byID(t, Run(context.Background(), p, sel), "backend.x.binary").Status, OK)
	})
	t.Run("version fails", func(t *testing.T) {
		p := fakeProbes()
		p.Run = func(_ context.Context, name string, _ ...string) (string, error) {
			if name == "claude" || name == "/usr/bin/claude" {
				return "", errors.New("signal: killed")
			}
			return "git version 2.43.0", nil
		}
		r := byID(t, Run(context.Background(), p, claudeSel(nil)), "backend.claude.binary")
		testutil.Equal(t, r.Status, Fail)
		testutil.Contains(t, r.Fix, "--version")
	})
	t.Run("empty binaries", func(t *testing.T) {
		sel := Selection{Backends: []Backend{{Name: "blank", InstallFix: "x"}}}
		testutil.Equal(t, byID(t, Run(context.Background(), fakeProbes(), sel), "backend.blank.binary").Status, Fail)
	})
}

func TestBackendAuth(t *testing.T) {
	cases := []struct {
		name  string
		probe AuthProbe
		want  Status
		fix   string
	}{
		{"nil probe unknown", nil, Unknown, "claude"},
		{"signed out", func(context.Context, RunFunc) AuthResult { return AuthResult{State: AuthSignedOut} }, Fail, "claude auth login"},
		{"unknown state", func(context.Context, RunFunc) AuthResult { return AuthResult{State: AuthUnknown, Detail: "weird"} }, Unknown, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rs := Run(context.Background(), fakeProbes(), claudeSel(tc.probe))
			r := byID(t, rs, "backend.claude.auth")
			testutil.Equal(t, r.Status, tc.want)
			testutil.Contains(t, r.Fix, tc.fix)
		})
	}
	t.Run("unknown never fails run", func(t *testing.T) {
		testutil.Equal(t, HasFail(Run(context.Background(), fakeProbes(), claudeSel(nil))), false)
	})
	t.Run("probe uses run seam", func(t *testing.T) {
		called := false
		probe := func(ctx context.Context, run RunFunc) AuthResult {
			_, err := run(ctx, "claude", "auth", "status")
			called = true
			if err != nil {
				return AuthResult{State: AuthSignedOut}
			}
			return AuthResult{State: AuthSignedIn}
		}
		rs := Run(context.Background(), fakeProbes(), claudeSel(probe))
		testutil.Equal(t, called, true)
		testutil.Equal(t, byID(t, rs, "backend.claude.auth").Status, OK)
	})
}

func TestDaemonReachable(t *testing.T) {
	p := fakeProbes()
	p.DaemonReachable = func(context.Context) error { return errors.New("dial unix: no such file") }
	r := byID(t, Run(context.Background(), p, Selection{}), "daemon.reachable")
	testutil.Equal(t, r.Status, Warn)
	testutil.Equal(t, r.Fix, "argus daemon start")
	testutil.Contains(t, r.Detail, "no such file")
}

func TestRender(t *testing.T) {
	rs := []Result{
		{ID: "a", Status: OK, Detail: "fine"},
		{ID: "b", Status: Fail, Detail: "bad", Fix: "do x"},
		{ID: "c", Status: Skip, Detail: "n/a"},
	}
	out := Render(rs)
	testutil.Contains(t, out, "Prerequisites:")
	testutil.Contains(t, out, "FAIL")
	testutil.Contains(t, out, "fix: do x")
	testutil.Equal(t, strings.Count(out, "fix:"), 1)
}

func TestJSON(t *testing.T) {
	b, err := JSON([]Result{{ID: "a", Status: Warn, Detail: "d", Fix: "f"}})
	testutil.NoError(t, err)
	var got []map[string]string
	testutil.NoError(t, json.Unmarshal(b, &got))
	testutil.DeepEqual(t, got, []map[string]string{{"id": "a", "status": "warn", "detail": "d", "fix": "f"}})
	b, _ = JSON(nil)
	testutil.Equal(t, strings.TrimSpace(string(b)), "[]")
}

func TestVersionParse(t *testing.T) {
	cases := map[string][2]int{"git version 2.43.0": {2, 43}, "git version 2.39.5 (Apple Git-154)": {2, 39}}
	for in, want := range cases {
		maj, min, ok := parseGitVersion(in)
		testutil.Equal(t, ok, true)
		testutil.Equal(t, [2]int{maj, min}, want)
	}
	_, _, ok := parseGitVersion("nothing")
	testutil.Equal(t, ok, false)
}

func TestOptionalBackendWarnsInsteadOfFailing(t *testing.T) {
	p := fakeProbes()
	sel := Selection{Backends: []Backend{{Name: "opencode", Binaries: []string{"opencode"}, InstallFix: "npm i", Optional: true}}}
	rs := Run(context.Background(), p, sel)
	r := byID(t, rs, "backend.opencode.binary")
	testutil.Equal(t, r.Status, Warn)
	testutil.Contains(t, r.Detail, "optional")
	testutil.Equal(t, r.Fix, "npm i")
	testutil.Equal(t, HasFail(rs), false)
}
