package daemon

import (
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/launchrouting"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/usagebudget"
)

func TestLaunchTelemetryUsesOnlyAttestedDefaultClaudeAccount(t *testing.T) {
	now := time.Now()
	usagebudget.ResetHealthForTest()
	t.Cleanup(usagebudget.ResetHealthForTest)
	accounts := map[string]int{}
	defer usagebudget.SetBridgeReader(func(account string) (usagebudget.Reading, bool) {
		accounts[account]++
		return usagebudget.Reading{FiveHour: &usagebudget.Window{Percentage: 12, LastProbedAt: now, ResetAt: now.Add(time.Hour)}, SevenDay: &usagebudget.Window{Percentage: 78, LastProbedAt: now.Add(-time.Minute), ResetAt: now.Add(24 * time.Hour)}}, true
	})()
	quota := launchrouting.QuotaKey{Domain: "claude", Account: config.DefaultAccountName}
	snap := collectLaunchTelemetry(now, []string{"ANTHROPIC_API_KEY="}).Snapshot(launchrouting.AuthSnapshot{}, now)
	short := snap.Usage[quota][launchrouting.FiveHour]
	week := snap.Usage[quota][launchrouting.Weekly]
	testutil.Equal(t, short.Percent, 12.0)
	testutil.Equal(t, week.Percent, 78.0)
	testutil.Equal(t, week.ObservedAt.Equal(now.Add(-time.Minute)), true)
	testutil.Equal(t, week.ResetAt.Equal(now.Add(24*time.Hour)), true)
	testutil.Equal(t, len(accounts), 1)
	for _, override := range []string{"ANTHROPIC_API_KEY=override", "ANTHROPIC_BASE_URL=https://example.invalid"} {
		t.Run(override, func(t *testing.T) {
			s := collectLaunchTelemetry(now, []string{override}).Snapshot(launchrouting.AuthSnapshot{}, now)
			_, present := s.Usage[quota]
			testutil.Equal(t, present, false)
		})
	}
}
