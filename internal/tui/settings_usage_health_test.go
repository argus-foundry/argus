package tui

import (
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

// fix-unreadable-account-routing: Usage Limits shows account health.
func TestUsageLimitLineHealth(t *testing.T) {
	now := time.Now()
	pct := 40.0
	reset := now.Add(time.Hour).UTC().Format(time.RFC3339)
	since := time.Date(2026, 12, 4, 15, 12, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		health model.ClaudeUsageAccount
		want   string
	}{
		{"signed out", model.ClaudeUsageAccount{Health: "signed_out", ConfigDir: "/Users/x/.claude-personal"}, "Signed out — run /login (CLAUDE_CONFIG_DIR=/Users/x/.claude-personal claude)"},
		{"unreadable", model.ClaudeUsageAccount{Health: "unreadable", HealthSince: since.Format(time.RFC3339)}, "Usage unreadable since " + since.In(now.Location()).Format("Jan 02 15:04 MST")},
		{"duplicate", model.ClaudeUsageAccount{Health: "duplicate", DuplicateOf: "default", ConfigDir: "/p"}, "Same Claude login as default — run /login (CLAUDE_CONFIG_DIR=/p claude) with the right account"},
		{"unreadable no time", model.ClaudeUsageAccount{Health: "unreadable"}, "Usage unreadable"},
		{"healthy shows reading", model.ClaudeUsageAccount{}, usageLimitReading(&pct, reset, now)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := usageLimitLine(usageLimitWindow{pct: &pct, reset: reset, health: tc.health}, now)
			testutil.Equal(t, got, tc.want)
		})
	}
}

func TestSetUsageLimitsCarriesHealth(t *testing.T) {
	sv := &SettingsView{}
	sv.setUsageLimits(model.ProviderUsage{Claude: []model.ClaudeUsageAccount{{Name: "personal", Health: "signed_out", ConfigDir: "/p"}}}, "")
	testutil.Equal(t, len(sv.usageWindows), 3)
	testutil.Equal(t, sv.usageWindows[0].health.Health, "signed_out")
	testutil.Equal(t, sv.usageWindows[1].health.Health, "signed_out")
	testutil.Equal(t, sv.usageWindows[2].health.Health, "")
}
