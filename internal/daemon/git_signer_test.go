package daemon

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/gitsign"
	"github.com/argus-foundry/argus/internal/testutil"
)

const gsRef = "op://claude/Argus agent signing key"

func gsKey(t *testing.T) (pub, priv string) {
	t.Helper()
	pk, sk, err := ed25519.GenerateKey(rand.Reader)
	testutil.NoError(t, err)
	sp, err := ssh.NewPublicKey(pk)
	testutil.NoError(t, err)
	block, err := ssh.MarshalPrivateKey(sk, "")
	testutil.NoError(t, err)
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sp))), string(pem.EncodeToMemory(block))
}

// gsEnv is a mutable live config plus a counting resolver.
type gsEnv struct {
	mu     sync.Mutex
	cfg    config.Config
	values map[string]string
	calls  map[string]int
	sc     []config.SecretsConfig
}

func (e *gsEnv) cfgFn() config.Config { e.mu.Lock(); defer e.mu.Unlock(); return e.cfg }

func (e *gsEnv) resolve(sc config.SecretsConfig, src string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls[src]++
	e.sc = append(e.sc, sc)
	v, ok := e.values[src]
	if !ok {
		return "", errors.New("test field not found")
	}
	return v, nil
}

func newGSEnv(policy, ref string, values map[string]string) *gsEnv {
	return &gsEnv{
		cfg:    config.Config{Git: config.GitConfig{AgentCommitSigning: policy, AgentSigningKey: ref}},
		values: values,
		calls:  map[string]int{},
	}
}

func TestNewGitSigner(t *testing.T) {
	pub, priv := gsKey(t)
	good := map[string]string{gitsign.PublicKeyRef(gsRef): pub, gitsign.PrivateKeyRef(gsRef): priv}

	t.Run("policy off answers named error without resolving", func(t *testing.T) {
		for _, policy := range []string{"", "inherit", "unsigned"} {
			e := newGSEnv(policy, gsRef, good)
			sig, err := newGitSigner(e.cfgFn, e.resolve)(context.Background(), "t1", "git", []byte("x"))
			testutil.ErrorIs(t, err, errGitSigningOff)
			testutil.Equal(t, len(sig), 0)
			testutil.Equal(t, len(e.calls), 0)
		}
	})

	t.Run("agent-key signs and memoizes the key", func(t *testing.T) {
		e := newGSEnv("agent-key", "  "+gsRef+" ", good)
		e.cfg.Secrets = config.SecretsConfig{Op: config.OpConfig{BootstrapSource: "keychain://x"}}
		f := newGitSigner(e.cfgFn, e.resolve)
		for range 2 {
			sig, err := f(context.Background(), "t1", "git", []byte("data"))
			testutil.NoError(t, err)
			testutil.True(t, strings.HasPrefix(string(sig), "-----BEGIN SSH SIGNATURE-----"))
		}
		testutil.Equal(t, e.calls[gitsign.PrivateKeyRef(gsRef)], 1)
		// The resolver received the live [secrets] config.
		testutil.Equal(t, e.sc[0].Op.BootstrapSource, "keychain://x")
	})

	t.Run("non-git namespace refused", func(t *testing.T) {
		e := newGSEnv("agent-key", gsRef, good)
		_, err := newGitSigner(e.cfgFn, e.resolve)(context.Background(), "t1", "file", []byte("data"))
		testutil.ErrorIs(t, err, gitsign.ErrNamespace)
	})

	t.Run("unresolved then recovered", func(t *testing.T) {
		e := newGSEnv("agent-key", gsRef, map[string]string{})
		f := newGitSigner(e.cfgFn, e.resolve)
		_, err := f(context.Background(), "t1", "git", []byte("data"))
		testutil.ErrorIs(t, err, gitsign.ErrUnresolved)
		e.mu.Lock()
		e.values = good
		e.mu.Unlock()
		_, err = f(context.Background(), "t1", "git", []byte("data"))
		testutil.NoError(t, err)
	})

	t.Run("live policy toggle needs no restart", func(t *testing.T) {
		e := newGSEnv("unsigned", gsRef, good)
		f := newGitSigner(e.cfgFn, e.resolve)
		_, err := f(context.Background(), "t1", "git", []byte("data"))
		testutil.ErrorIs(t, err, errGitSigningOff)
		e.mu.Lock()
		e.cfg.Git.AgentCommitSigning = "agent-key"
		e.mu.Unlock()
		_, err = f(context.Background(), "t1", "git", []byte("data"))
		testutil.NoError(t, err)
		e.mu.Lock()
		e.cfg.Git.AgentCommitSigning = "inherit"
		e.mu.Unlock()
		_, err = f(context.Background(), "t1", "git", []byte("data"))
		testutil.ErrorIs(t, err, errGitSigningOff)
	})

	t.Run("changed key reference replaces the holder", func(t *testing.T) {
		pub2, priv2 := gsKey(t)
		ref2 := "op://claude/Other key"
		vals := map[string]string{
			gitsign.PublicKeyRef(gsRef): pub, gitsign.PrivateKeyRef(gsRef): priv,
			gitsign.PublicKeyRef(ref2): pub2, gitsign.PrivateKeyRef(ref2): priv2,
		}
		e := newGSEnv("agent-key", gsRef, vals)
		f := newGitSigner(e.cfgFn, e.resolve)
		_, err := f(context.Background(), "t1", "git", []byte("data"))
		testutil.NoError(t, err)
		e.mu.Lock()
		e.cfg.Git.AgentSigningKey = ref2
		e.mu.Unlock()
		_, err = f(context.Background(), "t1", "git", []byte("data"))
		testutil.NoError(t, err)
		testutil.Equal(t, e.calls[gitsign.PrivateKeyRef(ref2)], 1)
		// Only the current reference's holder is kept: switching back
		// resolves the first key again.
		e.mu.Lock()
		e.cfg.Git.AgentSigningKey = gsRef
		e.mu.Unlock()
		_, err = f(context.Background(), "t1", "git", []byte("data"))
		testutil.NoError(t, err)
		testutil.Equal(t, e.calls[gitsign.PrivateKeyRef(gsRef)], 2)
	})
}

func TestSigBounce(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	pub, priv := gsKey(t)
	e := newGSEnv("agent-key", gsRef, map[string]string{
		gitsign.PublicKeyRef(gsRef): pub, gitsign.PrivateKeyRef(gsRef): priv,
	})
	e.cfg.Supervisor.Enabled = true
	sup := NewSupervisor(e.cfgFn)
	sup.signGit = newGitSigner(e.cfgFn, e.resolve)
	sup.gitSignToken = func() (string, error) { return "master", nil }
	sock := filepath.Join(t.TempDir(), "s.sock")
	serveTestServer(t, sup, sock)
	<-sup.ready
	info, err := os.Stat(sock)
	testutil.NoError(t, err)
	testutil.Equal(t, info.Mode().Perm(), os.FileMode(0o600))
	payload := []byte("commit contents")
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(pub))
	testutil.NoError(t, err)

	badClient := dialRPC(t, sock)
	var refused GitSignResp
	testutil.NoError(t, badClient.Call("Daemon.GitSign", &GitSignReq{Namespace: "git", Data: payload, Token: "wrong"}, &refused))
	testutil.Contains(t, refused.Failure, "supervisor auth")
	testutil.Equal(t, len(refused.Signature), 0)
	testutil.Equal(t, len(e.calls), 0)

	for _, taskID := range []string{"coord-one", "coord-two"} {
		// Reconnect and recreate daemon-side signing state while keeping
		// the same listening supervisor.
		c := dialRPC(t, sock)
		bridge := func(_ context.Context, req GitSignReq) (GitSignResp, error) {
			var reply GitSignResp
			err := c.Call("Daemon.GitSign", &req, &reply)
			return reply, err
		}
		f := routeGitSigning(e.cfgFn, "master", bridge, nil)
		sig, err := f(context.Background(), taskID, "git", payload)
		testutil.NoError(t, err)
		testutil.NoError(t, gitsign.Verify(key, "git", payload, sig))
	}
	testutil.Equal(t, e.calls[gitsign.PrivateKeyRef(gsRef)], 1)
}

func TestGitSigningDoesNotFallBackFromSupervision(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Git.AgentCommitSigning = config.GitSigningAgentKey
	called := false
	local := func(context.Context, string, string, []byte) ([]byte, error) {
		called = true
		return []byte("local"), nil
	}
	sign := routeGitSigning(func() config.Config { return cfg }, "master", nil, local)
	sig, err := sign(context.Background(), "1", "git", nil)
	testutil.Contains(t, err.Error(), "supervisor connection")
	testutil.Equal(t, len(sig), 0)
	testutil.False(t, called)

	cfg.Supervisor.Enabled = false
	sig, err = sign(context.Background(), "1", "git", nil)
	testutil.NoError(t, err)
	testutil.Equal(t, string(sig), "local")
	testutil.True(t, called)
}

func TestReportGitSignFailure(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	testutil.NoError(t, os.MkdirAll(db.DataDir(), 0o700))
	testutil.NoError(t, os.WriteFile(filepath.Join(db.DataDir(), "api-token"), []byte("test-master-token"), 0o600))
	logFile, err := os.CreateTemp(t.TempDir(), "signing-log")
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = logFile.Close() })
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logFile, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	svc := &RPCService{}
	req := GitSignFailureReq{Token: "bad-token", TaskID: "123", Step: gitsign.FailureRead, Reason: gitsign.ReasonMissing}
	testutil.Contains(t, svc.ReportGitSignFailure(req, &Empty{}).Error(), "master token required")
	req.Token = "test-master-token"
	testutil.NoError(t, svc.ReportGitSignFailure(req, &Empty{}))
	req.Reason = "raw untrusted text"
	testutil.Contains(t, svc.ReportGitSignFailure(req, &Empty{}).Error(), "invalid signing diagnostic step")
	logs, err := os.ReadFile(logFile.Name())
	testutil.NoError(t, err)
	testutil.Contains(t, string(logs), `task=123 step="read data file" reason="required input not found"`)
	testutil.False(t, strings.Contains(string(logs), "test-master-token"))
	testutil.False(t, strings.Contains(string(logs), "raw untrusted text"))
}
