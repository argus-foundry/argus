package config

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/BurntSushi/toml"
)

// Agent commit-signing policies for GitConfig.AgentCommitSigning.
const (
	GitSigningInherit  = "inherit"
	GitSigningUnsigned = "unsigned"
	GitSigningAgentKey = "agent-key"
)

// GitConfig controls Git defaults in agent child processes only. These are
// config.toml-only settings; host Git and shared repository config are untouched.
type GitConfig struct {
	AgentCommitSigning string `toml:"agent_commit_signing"`
	// AgentSigningKey is the op:// reference to a 1Password SSH Key item
	// (e.g. "op://claude/Argus agent signing key"). Used only by agent-key;
	// ignored for every other policy.
	AgentSigningKey string `toml:"agent_signing_key"`
}

// Validate rejects a misspelled policy instead of silently invoking a signer.
// The zero value is equivalent to inherit for programmatically built configs.
func (g GitConfig) Validate() error {
	switch g.AgentCommitSigning {
	case "", GitSigningInherit, GitSigningUnsigned:
		return nil
	case GitSigningAgentKey:
		key := strings.TrimSpace(g.AgentSigningKey)
		if key == "" {
			return fmt.Errorf("git.agent_signing_key is required when git.agent_commit_signing is agent-key")
		}
		if !strings.HasPrefix(key, "op://") || len(key) == len("op://") {
			return fmt.Errorf("git.agent_signing_key must be an op:// reference to a 1Password SSH Key item")
		}
		return nil
	default:
		return fmt.Errorf("git.agent_commit_signing must be inherit, unsigned or agent-key")
	}
}

// SelectsAgentKey reports whether raw config.toml bytes ask for the agent-key
// policy, decoding only [git] so an unrelated bad table does not hide it. On a
// TOML syntax error nothing decodes, so it falls back to whether the text
// names "agent-key" at all. `argus doctor` uses it to report a rejected
// overlay as BROKEN rather than OFF (FileLoader.Apply then runs inherit).
func SelectsAgentKey(raw []byte) bool {
	var f struct {
		Git struct {
			AgentCommitSigning string `toml:"agent_commit_signing"`
		} `toml:"git"`
	}
	if _, err := toml.Decode(string(raw), &f); err != nil {
		return bytes.Contains(raw, []byte(GitSigningAgentKey))
	}
	return strings.TrimSpace(f.Git.AgentCommitSigning) == GitSigningAgentKey
}
