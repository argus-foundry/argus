package daemon

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/api"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/gitsign"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// errGitSigningOff is the named cause POST /api/git/sign answers (HTTP 503)
// while the live policy is not agent-key. It matches the route's own
// unset-signer message.
var errGitSigningOff = errors.New("agent commit signing not configured (git.agent_commit_signing is not agent-key)")

// gitSignResolve is the daemon key holder's resolver: uncached, so neither
// key field lands in the process-wide secret memo (add-agent-signing-key,
// "Daemon-held agent signing key").
var gitSignResolve = agent.ResolveSigningSecret

const maxGitSignPayload = 12 << 20

// GitSignReq carries only public signing inputs and the host's existing
// local API authorization. The private key stays inside the supervisor.
type GitSignReq struct {
	Token, TaskID, Namespace string
	Data                     []byte
}

type GitSignResp struct {
	Signature []byte
	Failure   string
}

// GitSignFailureReq reports helper-only failures using the local master token
// and a fixed diagnostic code, without any untrusted message body.
type GitSignFailureReq struct {
	Token, TaskID string
	Step          gitsign.FailureStep
	Reason        gitsign.FailureReason
}

func (s *RPCService) ReportGitSignFailure(req GitSignFailureReq, _ *Empty) error {
	token, err := readGitSignToken()
	if err != nil || !gitSignAuthorized(token, req.Token) {
		return errors.New("REST auth: local master token required for signing diagnostics")
	}
	if !req.Step.Valid() || !req.Reason.Valid() {
		return errors.New("invalid signing diagnostic step")
	}
	task := req.TaskID
	if _, err := strconv.ParseUint(task, 10, 64); err != nil || len(task) > 20 {
		task = "-"
	}
	slog.Warn("[agent-git] helper signing failed", "task", task, "step", req.Step, "reason", req.Reason)
	uxlog.Log("[agent-git] helper signing failed task=%s step=%s reason=%s", task, req.Step, req.Reason)
	return nil
}

type gitSignRPC func(context.Context, GitSignReq) (GitSignResp, error)

func readGitSignToken() (string, error) {
	raw, err := os.ReadFile(filepath.Join(db.DataDir(), "api-token"))
	return strings.TrimSpace(string(raw)), err
}

func gitSignAuthorized(expected, provided string) bool {
	return expected != "" && subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) == 1
}

// GitSign signs in the supervisor process. RPC application errors travel in
// the reply so transport failures stay distinguishable at the daemon.
func (s *supervisorRPC) GitSign(req GitSignReq, resp *GitSignResp) error {
	token, err := s.sup.gitSignToken()
	switch {
	case err != nil || token == "":
		resp.Failure = "supervisor auth: local master token unavailable"
	case !gitSignAuthorized(token, req.Token):
		resp.Failure = "supervisor auth: local master token required"
	default:
		resp.Signature, err = s.sup.signGit(context.Background(), req.TaskID, req.Namespace, req.Data)
		if err != nil {
			resp.Failure = err.Error()
		}
	}
	if resp.Failure != "" {
		slog.Warn("[agent-git] supervisor signing failed", "reason", resp.Failure)
	}
	return nil
}

func gitSigningPolicyError(cfg config.Config) error {
	if cfg.ConfigFileError != "" {
		return errors.New("signing policy: config.toml rejected; run argus doctor")
	}
	if cfg.Git.AgentCommitSigning != config.GitSigningAgentKey {
		return errGitSigningOff
	}
	return nil
}

func routeGitSigning(cfgFn func() config.Config, token string, remote gitSignRPC, local api.GitSignFunc) api.GitSignFunc {
	return func(ctx context.Context, taskID, namespace string, data []byte) ([]byte, error) {
		cfg := cfgFn()
		if err := gitSigningPolicyError(cfg); err != nil {
			return nil, err
		}
		if !cfg.Supervisor.Enabled {
			return local(ctx, taskID, namespace, data)
		}
		if remote == nil {
			return nil, errors.New("supervisor connection: signing owner unavailable; check the session-supervisor")
		}
		reply, err := remote(ctx, GitSignReq{Token: token, TaskID: taskID, Namespace: namespace, Data: data})
		if err != nil {
			return nil, err
		}
		if reply.Failure != "" {
			return nil, errors.New(reply.Failure)
		}
		return reply.Signature, nil
	}
}

// newGitSigner returns the daemon's POST /api/git/sign signer
// (add-agent-signing-key D5).
//
// Config live-reload: the policy and key reference are read from cfgFn() on
// EVERY request instead of once at startup, so switching
// git.agent_commit_signing in config.toml (mtime live-reload) takes effect on
// the next commit without a daemon restart, in both directions. The signer is
// therefore always wired; while the policy is off it answers the same named
// 503 the route gives for an unset signer.
//
// Only the current reference's gitsign.KeyHolder is kept: its private key is
// resolved once (success-only) and held while the reference is unchanged. A
// changed reference replaces the holder; the old holder (and its parsed key)
// becomes unreachable, and because the key fields are resolved through
// gitSignResolve (never agent.Resolve's process-wide memo) no copy of the old
// key's text is retained either. The holder's resolver reads [secrets] live
// too, so fixing the 1Password bootstrap after a failed resolve needs no
// restart. Rotating the key behind an UNCHANGED reference still needs a
// signing-owner restart, because the holder keeps its parsed signer; the helper's
// verify-before-write turns a stale key into a loud failure.
func newGitSigner(cfgFn func() config.Config, resolve func(config.SecretsConfig, string) (string, error)) api.GitSignFunc {
	var (
		mu        sync.Mutex
		holderRef string
		holder    *gitsign.KeyHolder
	)
	holderFor := func() (*gitsign.KeyHolder, error) {
		mu.Lock()
		defer mu.Unlock()
		cfg := cfgFn()
		if err := gitSigningPolicyError(cfg); err != nil {
			return nil, err
		}
		ref := strings.TrimSpace(cfg.Git.AgentSigningKey)
		if holder == nil || holderRef != ref {
			holder, holderRef = gitsign.NewKeyHolder(func(source string) (string, error) {
				return resolve(cfgFn().Secrets, source)
			}, ref), ref
		}
		return holder, nil
	}
	return func(_ context.Context, _, namespace string, data []byte) ([]byte, error) {
		if namespace != gitsign.Namespace {
			return nil, gitsign.ErrNamespace
		}
		if len(data) > maxGitSignPayload {
			return nil, errors.New("sign request: payload is too large")
		}
		h, err := holderFor()
		if err != nil {
			return nil, err
		}
		s, err := h.Signer()
		if err != nil {
			return nil, err
		}
		active, err := holderFor()
		if err != nil {
			return nil, err
		}
		if active != h {
			return nil, errors.New("key resolution: signing key reference changed; retry the signed commit")
		}
		sig, err := gitsign.Sign(s, namespace, data)
		if err != nil {
			return nil, fmt.Errorf("SSHSIG signing: %w", err)
		}
		return sig, nil
	}
}
