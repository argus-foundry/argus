package launchrouting

import (
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestSnapshotExpiresAuthorityIndependently(t *testing.T) {
	now := time.Unix(200000, 0)
	k := QuotaKey{Domain: "claude", Account: "default"}
	target := Target{Backend: "pi", Model: "anthropic/claude-sonnet-5-5", Quota: k}
	for _, tc := range []struct {
		name            string
		usageAt, authAt time.Time
		usage, ready    bool
	}{
		{"both fresh", now, now, true, true},
		{"no auth", now, time.Time{}, true, false},
		{"stale usage", now.Add(-CacheLifetime - time.Second), now, false, true},
		{"future auth", now, now.Add(time.Second), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Telemetry{PublishedAt: tc.usageAt, Quotas: []QuotaReading{{Key: k, Windows: map[Window]Observation{}}}}
			got := s.Snapshot(AuthSnapshot{CheckedAt: tc.authAt, Ready: []Target{target}}, now)
			_, present := got.Usage[k]
			testutil.Equal(t, present, tc.usage)
			testutil.Equal(t, got.Ready[target], tc.ready)
		})
	}
}

func TestDisplaySeparatesWindowFreshnessAndFallback(t *testing.T) {
	now := time.Unix(200000, 0)
	k := QuotaKey{Domain: "claude", Account: "default"}
	target := Target{Backend: "pi", Model: "anthropic/claude-sonnet-5-5", Quota: k}
	fallback := Target{Backend: "pi", Model: "openai-codex/gpt-6.2-sol", Quota: QuotaKey{Domain: "codex", Account: "default"}}
	p := Projection{TelemetryAt: now, Decision: Decision{Target: fallback, Findings: []Finding{{target, Weekly, AtThreshold}}}, Evidence: []QuotaReading{
		{Key: k, Windows: map[Window]Observation{Weekly: {Percent: 82, ObservedAt: now.Add(-time.Minute), ValidUntil: now.Add(time.Hour)}}},
		{Key: fallback.Quota, Windows: map[Window]Observation{}},
	}}
	testutil.DeepEqual(t, WindowLines(p, now), []string{"claude five_hour · missing", "claude weekly 82% · read 1m0s ago", "codex weekly · missing"})
	testutil.Equal(t, Summary(p), "pi → openai-codex/gpt-6.2-sol (anthropic/claude-sonnet-5-5: weekly 82% at/above threshold)")
	p.TelemetryAt = now.Add(-CacheLifetime - time.Second)
	testutil.DeepEqual(t, WindowLines(p, now), []string{"claude five_hour · missing", "claude weekly · stale", "codex weekly · missing"})
	p.State = "preview_auth_unchecked"
	testutil.Equal(t, Summary(p), "Pi OAuth not checked yet; verified at launch")
}
