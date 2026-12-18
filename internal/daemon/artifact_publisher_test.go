package daemon

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/buildid"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestNewArtifactPublisher(t *testing.T) {
	cfg := config.Config{ArtifactTokens: map[string]string{"personal": "env://ARGUS_TEST_ARTIFACT_TOKEN"}}
	p := newArtifactPublisher(func() config.Config { return cfg })
	testutil.Equal(t, p.Config().ArtifactTokens["personal"], "env://ARGUS_TEST_ARTIFACT_TOKEN")
	testutil.True(t, p.Resolve != nil)
	testutil.True(t, p.Client != nil)
	testutil.Contains(t, p.Client.UserAgent, "claude-code/"+fallbackClaudeCodeVersion)
	testutil.True(t, p.Client.UserAgentFunc != nil)
}

func TestArtifactUserAgent(t *testing.T) {
	testutil.Equal(t, artifactUserAgent("2.1.353", "abc123"), "claude-code/2.1.353 (argus/abc123)")
	testutil.Equal(t, artifactUserAgent("2.1.353", ""), "claude-code/2.1.353 (argus)")
}

func TestArgusRevision(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   buildid.VCS
		want string
	}{
		{"no vcs", buildid.VCS{}, ""},
		{"short sha", buildid.VCS{Revision: "abc123"}, "abc123"},
		{"full sha truncated", buildid.VCS{Revision: "0123456789abcdef0123"}, "0123456789ab"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Equal(t, argusRevision(tc.in), tc.want)
		})
	}
}

func TestParseClaudeVersion(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		ok       bool
	}{
		{"2.1.353 (Claude Code)\n", "2.1.353", true},
		{"3.0.0", "3.0.0", true},
		{"", "", false},
		{"claude: command not found", "", false},
	} {
		t.Run(tc.in, func(t *testing.T) {
			got, err := parseClaudeVersion(tc.in)
			testutil.Equal(t, err == nil, tc.ok)
			testutil.Equal(t, got, tc.want)
		})
	}
}

func TestClaudeCodeVersion(t *testing.T) {
	now := time.Unix(1000, 0)
	out, runErr, runs := "2.1.400 (Claude Code)", error(nil), 0
	c := &claudeCodeVersion{
		run: func(context.Context) (string, error) { runs++; return out, runErr },
		now: func() time.Time { return now },
	}
	testutil.Equal(t, c.get(), "2.1.400")
	t.Run("cached within ttl", func(t *testing.T) {
		out = "2.1.500 (Claude Code)"
		testutil.Equal(t, c.get(), "2.1.400")
		testutil.Equal(t, runs, 1)
	})
	t.Run("refreshed after ttl", func(t *testing.T) {
		now = now.Add(claudeVersionTTL)
		testutil.Equal(t, c.get(), "2.1.500")
		testutil.Equal(t, runs, 2)
	})
	t.Run("failure keeps last good", func(t *testing.T) {
		now = now.Add(claudeVersionTTL)
		runErr = errors.New("boom")
		testutil.Equal(t, c.get(), "2.1.500")
	})
	t.Run("garbage keeps last good", func(t *testing.T) {
		now = now.Add(claudeVersionTTL)
		out, runErr = "nope", nil
		testutil.Equal(t, c.get(), "2.1.500")
	})
	t.Run("no value uses fallback", func(t *testing.T) {
		f := &claudeCodeVersion{
			run: func(context.Context) (string, error) { return "", errors.New("missing") },
			now: time.Now,
		}
		testutil.Equal(t, f.get(), fallbackClaudeCodeVersion)
	})
}
