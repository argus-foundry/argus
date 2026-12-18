package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/buildid"
	"github.com/argus-foundry/argus/internal/claudeartifacts"
	"github.com/argus-foundry/argus/internal/config"
)

// newArtifactPublisher builds the daemon's claude.ai artifact publisher, the
// one instance the MCP artifact_publish tool and POST /api/artifacts/publish
// share. Tokens come from [artifact_tokens] through agent.Resolve, inside the
// daemon process at publish time (add-argus-artifact-publish D1/D2): they are
// never exported to an agent. Resolve memoizes only successes, so a token
// rotated in its secret store needs a daemon restart to be picked up.
func newArtifactPublisher(cfgFn func() config.Config) *claudeartifacts.Publisher {
	rev := argusRevision(buildid.Current())
	cc := &claudeCodeVersion{run: runClaudeVersion, now: time.Now}
	return &claudeartifacts.Publisher{
		Client: &claudeartifacts.Client{
			UserAgent:     artifactUserAgent(fallbackClaudeCodeVersion, rev),
			UserAgentFunc: func() string { return artifactUserAgent(cc.get(), rev) },
			ClientVersion: rev,
		},
		Config:  cfgFn,
		Resolve: agent.Resolve,
	}
}

// artifactUserAgent is the User-Agent for the artifacts endpoint. A Team
// organization serves the artifact tools only to a recent Claude Code client
// (an argus/... agent, or claude-code/2.0.0, is answered "aren't available to
// this session"), so the header names the installed Claude Code version, and
// argus identifies itself in the comment and in the MCP clientInfo. The
// tokens are Claude Code setup tokens either way.
func artifactUserAgent(ccVersion, rev string) string {
	self := "argus"
	if rev != "" {
		self += "/" + rev
	}
	return "claude-code/" + ccVersion + " (" + self + ")"
}

// argusRevision is this build's short revision, or "" when unknown.
func argusRevision(v buildid.VCS) string {
	if !v.Present() {
		return ""
	}
	rev := v.Revision
	if len(rev) > 12 {
		rev = rev[:12]
	}
	return rev
}

// fallbackClaudeCodeVersion is used until `claude --version` answers. It
// must stay at or above the version the artifacts endpoint accepts.
const fallbackClaudeCodeVersion = "2.1.353"

const claudeVersionTTL = time.Hour

var claudeVersionRE = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// claudeCodeVersion caches the installed Claude Code version for an hour, so
// an upgrade reaches the User-Agent without a daemon restart. A failed lookup
// keeps the last good value (else the fallback) and retries after the TTL.
type claudeCodeVersion struct {
	run func(context.Context) (string, error)
	now func() time.Time

	mu      sync.Mutex
	value   string
	checked time.Time
}

func (c *claudeCodeVersion) get() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.checked.IsZero() && c.now().Sub(c.checked) < claudeVersionTTL {
		return c.orFallback()
	}
	c.checked = c.now()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := c.run(ctx)
	if err == nil {
		var v string
		v, err = parseClaudeVersion(out)
		if err == nil {
			c.value = v
			slog.Info("[artifacts] claude code version", "version", v)
			return v
		}
	}
	slog.Warn("[artifacts] claude --version failed; keeping previous version", "err", err, "version", c.orFallback())
	return c.orFallback()
}

func (c *claudeCodeVersion) orFallback() string {
	if c.value == "" {
		return fallbackClaudeCodeVersion
	}
	return c.value
}

// parseClaudeVersion reads "2.1.353 (Claude Code)".
func parseClaudeVersion(out string) (string, error) {
	fields := strings.Fields(out)
	if len(fields) == 0 || !claudeVersionRE.MatchString(fields[0]) {
		return "", fmt.Errorf("unrecognized claude --version output %q", strings.TrimSpace(out))
	}
	return fields[0], nil
}

func runClaudeVersion(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "claude", "--version").Output()
	return string(out), err
}
