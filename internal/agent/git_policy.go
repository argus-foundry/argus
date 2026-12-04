package agent

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/gitsign"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// AgentSigningEnv carries what the agent-key policy needs in the child env:
// the agent key's PUBLIC half (authorized_keys form) and the absolute path of
// the argus executable acting as gpg.ssh.program. It never holds private key
// material — the private half stays with the host signer.
type AgentSigningEnv struct {
	PublicKey, Program string
	// ConfigError, when set, is a rejected config.toml's load error. It is
	// exported as gitsign.ConfigErrorEnv so the helper refuses every
	// signature with that cause (fail-closed-signing-on-bad-config).
	ConfigError string
	// PublicKeyError records why Git will receive an empty public key file.
	PublicKeyError string
}

// agentGitPolicy appends command-scope Git config to the child environment.
// Existing entries retain order and contents. A legacy GIT_CONFIG_PARAMETERS
// value is parsed by Git after COUNT, so append there too when it is present.
// Neither command-line flags (-S / -c) nor repository files are changed.
//
// unsigned appends commit.gpgsign=false. agent-key appends commit.gpgsign=true,
// gpg.format=ssh, user.signingkey=key::<PublicKey> and
// gpg.ssh.program=<Program>; an empty PublicKey still routes signing through
// the helper so commits fail loudly there instead of going unsigned. Every
// other policy (inherit, "") ignores sign. Under agent-key a non-empty
// sign.ConfigError is exported as gitsign.ConfigErrorEnv; an inherited copy
// of that variable is dropped under every policy so a stale value can never
// fail a healthy session's commits.
func agentGitPolicy(env []string, policy string, sign AgentSigningEnv) ([]string, error) {
	env = withoutEnv(env, gitsign.ConfigErrorEnv)
	env = withoutEnv(env, gitsign.PublicKeyErrorEnv)
	var entries [][2]string
	switch policy {
	case config.GitSigningUnsigned:
		entries = [][2]string{{"commit.gpgsign", "false"}}
	case config.GitSigningAgentKey:
		entries = [][2]string{
			{"commit.gpgsign", "true"},
			{"gpg.format", "ssh"},
			{"user.signingkey", "key::" + sign.PublicKey},
			{"gpg.ssh.program", sign.Program},
		}
	default:
		return env, nil
	}
	var count, parameters string
	for _, entry := range env {
		name, value, _ := strings.Cut(entry, "=")
		switch name {
		case "GIT_CONFIG_COUNT":
			count = value
		case "GIT_CONFIG_PARAMETERS":
			parameters = value
		}
	}
	n := 0
	if count != "" {
		parsed, err := strconv.Atoi(count)
		if err != nil || parsed < 0 || parsed > int(^uint(0)>>1)-len(entries) {
			return nil, fmt.Errorf("agent Git policy: invalid GIT_CONFIG_COUNT")
		}
		n = parsed
	}
	out := append([]string(nil), env...)
	out = append(out, "GIT_CONFIG_COUNT="+strconv.Itoa(n+len(entries)))
	for i, kv := range entries {
		idx := strconv.Itoa(n + i)
		out = append(out, "GIT_CONFIG_KEY_"+idx+"="+kv[0], "GIT_CONFIG_VALUE_"+idx+"="+kv[1])
	}
	if parameters != "" {
		extended := parameters
		for _, kv := range entries {
			extended += " " + gitConfigParameter(kv[0]+"="+kv[1])
		}
		out = append(out, "GIT_CONFIG_PARAMETERS="+extended)
	}
	if policy == config.GitSigningAgentKey && sign.ConfigError != "" {
		out = append(out, gitsign.ConfigErrorEnv+"="+sign.ConfigError)
	}
	if policy == config.GitSigningAgentKey && sign.PublicKeyError != "" {
		out = append(out, gitsign.PublicKeyErrorEnv+"="+sign.PublicKeyError)
	}
	return out, nil
}

// withoutEnv returns env without any NAME=... entry for name. env is never
// modified; when nothing matches it is returned as is.
func withoutEnv(env []string, name string) []string {
	prefix := name + "="
	for i, e := range env {
		if strings.HasPrefix(e, prefix) {
			out := append([]string(nil), env[:i]...)
			for _, rest := range env[i+1:] {
				if !strings.HasPrefix(rest, prefix) {
					out = append(out, rest)
				}
			}
			return out
		}
	}
	return env
}

// gitConfigParameter single-quotes s the way Git's sq_quote does for
// GIT_CONFIG_PARAMETERS: each embedded quote closes the string, emits an
// escaped quote, and reopens it.
func gitConfigParameter(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// resolveAgentSigningPublicKey resolves a secret source (always the agent
// key's "/public key" field) for agentSigningEnvFor. A test seam; production
// reads the field fresh on every spawn via ResolveSigningSecret (op:// through the
// memoized service-account bootstrap), so a key rotated behind the same
// reference reaches new sessions without a session-supervisor restart.
var resolveAgentSigningPublicKey = func(cfg config.Config, source string) (string, error) {
	return ResolveSigningSecret(cfg.Secrets, source)
}

// argusExecutable returns the absolute path of the running argus binary,
// which Git invokes as gpg.ssh.program. Symlinks are deliberately NOT
// resolved: a symlink-resolved, version-pinned target can vanish on upgrade,
// while the invoked path keeps pointing at the installed argus. A test seam.
var argusExecutable = func() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Abs(exe)
}

// unavailableSigningHelper is gpg.ssh.program when the argus executable cannot
// be located. It never resolves on PATH, so every commit fails loudly with a
// self-describing name instead of running a possibly stale argus from PATH.
const unavailableSigningHelper = "argus-signing-helper-unavailable"

// agentSigningFor picks the effective signing policy and env for one spawn.
// A rejected config.toml (cfg.ConfigFileError) overrides whatever policy the
// fallback config names: signing routes through the helper, which refuses it
// with the load error, so the session never inherits the personal-key setup
// and never goes unsigned (fail-closed-signing-on-bad-config).
func agentSigningFor(cfg config.Config, taskID string) (string, AgentSigningEnv) {
	if cfg.ConfigFileError != "" {
		return config.GitSigningAgentKey, configRejectedSigningEnv(cfg.ConfigFileError, taskID)
	}
	if cfg.Git.AgentCommitSigning == config.GitSigningAgentKey {
		return config.GitSigningAgentKey, agentSigningEnvFor(cfg, taskID)
	}
	return cfg.Git.AgentCommitSigning, AgentSigningEnv{}
}

// maxConfigErrorLen bounds the load error exported to the child env.
const maxConfigErrorLen = 512

// configRejectedSigningEnv builds the fail-closed signing env: the helper as
// gpg.ssh.program, no public key, and the load error flattened to one bounded
// line. No key is resolved.
func configRejectedSigningEnv(loadErr, taskID string) AgentSigningEnv {
	sign := AgentSigningEnv{Program: unavailableSigningHelper}
	if exe, err := argusExecutable(); err != nil {
		uxlog.Log("[agent-git] task %q: cannot locate argus executable for gpg.ssh.program: %v", taskID, err)
		slog.Warn("[agent-git] signing helper unavailable", "task", taskID, "err", err)
	} else {
		sign.Program = exe
	}
	msg := strings.Join(strings.FieldsFunc(loadErr, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
	if len(msg) > maxConfigErrorLen {
		cut := maxConfigErrorLen - len("…")
		for cut > 0 && !utf8RuneStart(msg[cut]) {
			cut--
		}
		msg = msg[:cut] + "…"
	}
	sign.ConfigError = msg
	return sign
}

// utf8RuneStart reports whether b can begin a UTF-8 encoded rune.
func utf8RuneStart(b byte) bool { return b&0xC0 != 0x80 }

// logConfigRejectedSigning records a fail-closed launch where a human can
// find it: ux.log for the TUI's in-process runner and slog for the daemon
// and supervisor (neither initializes uxlog). Never logs key material.
func logConfigRejectedSigning(taskID, loadErr string) {
	uxlog.Log("[agent-git] task %q: config.toml rejected; commit signing fails closed: %s", taskID, loadErr)
	slog.Warn("[agent-git] config.toml rejected; agent commit signing fails closed until it loads (run `argus doctor`)", "task", taskID, "err", loadErr)
}

// agentSigningEnvFor builds the agent-key signing env for one spawn. Failures
// never abort the spawn: Program is still set so commits fail loudly inside
// the helper with a named cause instead of silently going unsigned. Only the
// public half is ever resolved here.
func agentSigningEnvFor(cfg config.Config, taskID string) AgentSigningEnv {
	var sign AgentSigningEnv
	if exe, err := argusExecutable(); err != nil {
		uxlog.Log("[agent-git] task %q: cannot locate argus executable for gpg.ssh.program: %v", taskID, err)
		sign.Program = unavailableSigningHelper
	} else {
		sign.Program = exe
	}
	pub, err := resolveAgentSigningPublicKey(cfg, gitsign.PublicKeyRef(strings.TrimSpace(cfg.Git.AgentSigningKey)))
	pub = strings.TrimSpace(pub)
	if err != nil || pub == "" {
		sign.PublicKeyError = "key field was empty"
		if err != nil {
			sign.PublicKeyError = err.Error()
		}
		uxlog.Log("[agent-git] task %q: agent signing public key did not resolve; commits will fail in the signing helper", taskID)
		slog.Warn("[agent-git] launch public key resolution failed", "task", taskID, "reason", sign.PublicKeyError)
		return sign
	}
	sign.PublicKey = pub
	return sign
}
