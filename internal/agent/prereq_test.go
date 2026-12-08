package agent

import (
	"context"
	"errors"
	"testing"

	"github.com/argus-foundry/argus/internal/prereq"
	"github.com/argus-foundry/argus/internal/testutil"
)

func fakeRun(out string, err error) prereq.RunFunc {
	return func(context.Context, string, ...string) (string, error) { return out, err }
}

func TestClaudeAuthProbe(t *testing.T) {
	cases := []struct {
		name string
		out  string
		err  error
		want prereq.AuthState
	}{
		{"signed in", `{"loggedIn":true,"email":"a@b.c"}`, nil, prereq.AuthSignedIn},
		{"signed out nonzero exit", `{"loggedIn":false}`, errors.New("exit 1"), prereq.AuthSignedOut},
		{"not json", "boom", errors.New("exit 1"), prereq.AuthUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := claudeAuthProbe(context.Background(), fakeRun(tc.out, tc.err))
			testutil.Equal(t, r.State, tc.want)
		})
	}
	testutil.Equal(t, claudeAuthProbe(context.Background(), fakeRun(`{"loggedIn":true,"email":"a@b.c"}`, nil)).Detail, "a@b.c")
}

func TestCodexAuthProbe(t *testing.T) {
	testutil.Equal(t, codexAuthProbe(context.Background(), fakeRun("", nil)).State, prereq.AuthSignedIn)
	testutil.Equal(t, codexAuthProbe(context.Background(), fakeRun("", errors.New("exit 1"))).State, prereq.AuthSignedOut)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	testutil.Equal(t, codexAuthProbe(ctx, fakeRun("", errors.New("killed"))).State, prereq.AuthUnknown)
}

func TestOpencodeAuthProbe(t *testing.T) {
	cases := []struct {
		name string
		out  string
		err  error
		want prereq.AuthState
	}{
		{"credentials", "┌  Credentials\n│\n└  2 credentials\n", nil, prereq.AuthSignedIn},
		{"one", "└  1 credential", nil, prereq.AuthSignedIn},
		{"none", "└  0 credentials", nil, prereq.AuthSignedOut},
		{"unrecognized", "hello", nil, prereq.AuthUnknown},
		{"error", "", errors.New("x"), prereq.AuthUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Equal(t, opencodeAuthProbe(context.Background(), fakeRun(tc.out, tc.err)).State, tc.want)
		})
	}
}

func TestPrereqBackend(t *testing.T) {
	b := PrereqBackend("claude", "claude")
	testutil.DeepEqual(t, b.Binaries, []string{"claude"})
	testutil.Equal(t, b.LoginFix, "claude auth login")
	testutil.Equal(t, b.Auth != nil, true)

	b = PrereqBackend("codex", "codex --dangerously-bypass-approvals-and-sandbox")
	testutil.DeepEqual(t, b.Binaries, []string{"codex"})

	b = PrereqBackend("pi", "pi")
	testutil.Equal(t, b.Auth == nil, true)

	b = PrereqBackend("mine", "/opt/bin/my-agent --flag")
	testutil.DeepEqual(t, b.Binaries, []string{"/opt/bin/my-agent"})
	testutil.Equal(t, b.Label, "mine")

	b = PrereqBackend("empty", "")
	testutil.Equal(t, len(b.Binaries), 0)
	testutil.Equal(t, backendFirstWord("solo"), "solo")
}
