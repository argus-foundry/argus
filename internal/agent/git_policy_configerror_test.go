package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/gitsign"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

// fail-closed-signing-on-bad-config: a rejected config.toml never launches a
// session with the default inherit policy. Whatever policy the base config
// names, signing routes through the helper with the load error exported, and
// no key is resolved.
func TestBuildCmd_ConfigRejectedFailsClosed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const exe = "/opt/argus/bin/argus"
	const loadErr = "parsing /home/u/.argus/config.toml: toml: line 3: expected '='"
	for _, policy := range []string{"", config.GitSigningInherit, config.GitSigningUnsigned, config.GitSigningAgentKey} {
		t.Run("policy="+policy, func(t *testing.T) {
			_, priv := testAgentSigningKey(t)
			sources := stubAgentSigning(t, "unused", priv, true, exe)
			logText := captureUXLog(t)
			cfg := testConfig()
			cfg.Git = config.GitConfig{AgentCommitSigning: policy, AgentSigningKey: testAgentKeyRef}
			cfg.ConfigFileError = loadErr

			got := agentKeyCmdEnv(t, cfg)

			testutil.Equal(t, len(*sources), 0)
			testutil.Equal(t, gitConfigGet(t, got, "commit.gpgsign"), "true")
			testutil.Equal(t, gitConfigGet(t, got, "gpg.format"), "ssh")
			testutil.Equal(t, gitConfigGet(t, got, "gpg.ssh.program"), exe)
			v, ok := envValue(got, gitsign.ConfigErrorEnv)
			testutil.True(t, ok)
			testutil.Equal(t, v, loadErr)
			testutil.Contains(t, logText(), `task "agent-key": config.toml rejected; commit signing fails closed`)
		})
	}
}

// The exported error is one bounded line: a multi-line or huge parse error
// cannot spill into the child env as-is.
func TestConfigRejectedSigningEnv_Sanitizes(t *testing.T) {
	stubAgentSigning(t, "", "", false, "/x/argus")
	got := configRejectedSigningEnv("line one\nline\ttwo\x1b[31m"+strings.Repeat("y", 2000), "t1")
	testutil.False(t, strings.ContainsAny(got.ConfigError, "\n\t\x1b"))
	testutil.True(t, strings.HasPrefix(got.ConfigError, "line one line two [31myyy"))
	testutil.True(t, len(got.ConfigError) <= maxConfigErrorLen)
	testutil.True(t, strings.HasSuffix(got.ConfigError, "…"))
	testutil.Equal(t, got.Program, "/x/argus")
	testutil.Equal(t, got.PublicKey, "")
}

// Without a rejection, an inherited ARGUS_GIT_SIGN_CONFIG_ERROR (say from a
// daemon started inside a fail-closed session) is stripped under every
// policy, so it can never fail a healthy session's commits.
func TestBuildCmd_InheritedConfigErrorStripped(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(gitsign.ConfigErrorEnv, "stale")
	pub, priv := testAgentSigningKey(t)
	stubAgentSigning(t, pub, priv, true, "/opt/argus/bin/argus")
	for _, policy := range []string{"", config.GitSigningInherit, config.GitSigningUnsigned, config.GitSigningAgentKey} {
		t.Run("policy="+policy, func(t *testing.T) {
			cfg := testConfig()
			cfg.Git = config.GitConfig{AgentCommitSigning: policy, AgentSigningKey: testAgentKeyRef}
			_, ok := envValue(agentKeyCmdEnv(t, cfg), gitsign.ConfigErrorEnv)
			testutil.False(t, ok)
		})
	}
}

// End to end: a real git commit in a session launched under a rejected
// config.toml fails in the helper and creates no commit. The helper here is a
// stand-in that fails when the config error is present, as argus -Y sign
// does (cmd/argus covers the real helper's message).
func TestBuildCmd_ConfigRejectedCommitFails(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	helper := filepath.Join(dir, "helper.sh")
	testutil.NoError(t, os.WriteFile(helper, []byte("#!/bin/sh\n[ -n \"$"+gitsign.ConfigErrorEnv+"\" ] && { echo \"refused: $"+gitsign.ConfigErrorEnv+"\" >&2; exit 1; }\nexit 0\n"), 0o755))
	stubAgentSigning(t, "", "", false, helper)
	cfg := testConfig()
	cfg.Git.AgentCommitSigning = config.GitSigningUnsigned
	cfg.ConfigFileError = "parsing config.toml: bad"
	cmd, cleanup, err := BuildCmd(&model.Task{ID: "e2e", Backend: "bare", Worktree: t.TempDir()}, cfg, false)
	testutil.NoError(t, err)
	if cleanup != nil {
		t.Cleanup(cleanup)
	}
	repo := filepath.Join(dir, "repo")
	base := []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "HOME=" + dir}
	run := func(env []string, args ...string) (string, error) {
		c := exec.Command("git", args...)
		c.Dir = repo
		c.Env = env
		out, err := c.CombinedOutput()
		return string(out), err
	}
	testutil.NoError(t, os.MkdirAll(repo, 0o755))
	_, err = run(base, "init", "-q")
	testutil.NoError(t, err)
	var sessionEnv []string
	for _, e := range cmd.Env {
		if strings.HasPrefix(e, "GIT_CONFIG_") || strings.HasPrefix(e, gitsign.ConfigErrorEnv+"=") {
			sessionEnv = append(sessionEnv, e)
		}
	}
	out, err := run(append(append([]string(nil), base...), sessionEnv...), "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "--allow-empty", "-m", "x")
	if err == nil {
		t.Fatalf("commit under a rejected config.toml succeeded: %s", out)
	}
	testutil.Contains(t, out, "refused: parsing config.toml: bad")
	_, err = run(base, "rev-parse", "--verify", "HEAD")
	if err == nil {
		t.Fatal("a commit was created")
	}
}
