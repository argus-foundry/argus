package daemon

import (
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/backendtier"
	"github.com/argus-foundry/argus/internal/claudeenv"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/launchrouting"
	"github.com/argus-foundry/argus/internal/usagebudget"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// The supervisor already shares the daemon's task DB. The handoff contains
// bounded quota observations only, not credentials or executable input.
func (s *Supervisor) SetLaunchRoutingStore(database *db.DB) {
	if runner, ok := s.runner.(*agent.Runner); ok {
		runner.SetLaunchRouter(agent.NewLaunchRouter(database))
	}
}

func (d *Daemon) publishLaunchTelemetry() {
	if len(d.db.Config().LaunchRouting.Policies) == 0 {
		return
	}
	d.launchTelemetryMu.Lock()
	defer d.launchTelemetryMu.Unlock()
	reading := collectLaunchTelemetry(time.Now(), os.Environ())
	if err := d.db.PutLaunchTelemetry(reading); err != nil {
		uxlog.Log("[launch-routing] telemetry handoff failed: %v", err)
		slog.Warn("[launch-routing] telemetry handoff failed", "error", err)
	} else {
		uxlog.Log("[launch-routing] telemetry published quotas=%d", len(reading.Quotas))
		slog.Debug("[launch-routing] telemetry published", "quotas", len(reading.Quotas))
	}
}

func collectLaunchTelemetry(now time.Time, env []string) launchrouting.Telemetry {
	out := launchrouting.Telemetry{PublishedAt: now}
	// The default Claude probe retains some inherited auth overrides. Do not
	// attribute that reading to the operator's attested subscription.
	claudeDefault := true
	for _, entry := range env {
		key, value, _ := strings.Cut(entry, "=")
		if value != "" && (claudeenv.IsAuthOverride(key) || key == "ANTHROPIC_OAUTH_TOKEN" || key == "ANTHROPIC_BASE_URL") {
			claudeDefault = false
			break
		}
	}
	if claudeDefault && usagebudget.AccountHealth(config.DefaultAccountName).State == usagebudget.HealthOK {
		five, week := usagebudget.LatestLaunchWindows(config.DefaultAccountName, now)
		windows := make(map[launchrouting.Window]launchrouting.Observation)
		for w, data := range map[launchrouting.Window]*usagebudget.Window{launchrouting.FiveHour: five, launchrouting.Weekly: week} {
			if data != nil {
				windows[w] = launchrouting.Observation{Percent: data.Percentage, ObservedAt: data.LastProbedAt,
					ResetAt: data.ResetAt, ValidUntil: data.LastProbedAt.Add(usagebudget.CacheMaxAge), Source: "claude_usage"}
			}
		}
		out.Quotas = append(out.Quotas, launchrouting.QuotaReading{Key: launchrouting.QuotaKey{Domain: "claude", Account: config.DefaultAccountName}, Windows: windows})
	}
	if r, ok := backendtier.LatestReading(); ok {
		measured := r.MeasuredAt
		if measured.IsZero() {
			measured = r.LastProbedAt
		}
		until := r.ResetAt
		if !until.IsZero() && r.Percentage < 100 {
			// A known exhausted window stays exhausted until reset. Older
			// non-depleted data must not imply the account still has room.
			until = measured.Add(backendtier.NoResetHold)
		}
		if until.IsZero() {
			anchor := r.HeldFrom
			if anchor.IsZero() {
				anchor = r.LastProbedAt
			}
			until = anchor.Add(backendtier.NoResetHold)
		}
		out.Quotas = append(out.Quotas, launchrouting.QuotaReading{Key: launchrouting.QuotaKey{Domain: "codex", Account: config.DefaultAccountName}, Windows: map[launchrouting.Window]launchrouting.Observation{
			launchrouting.Weekly: {Percent: r.Percentage, ObservedAt: measured, ResetAt: r.ResetAt, ValidUntil: until, Source: "codex_usage"},
		}})
	}
	return out
}
