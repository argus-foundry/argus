package backendtier

import (
	"errors"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/usagebudget"
)

// Tests for fix-unreadable-account-routing's backend-tier-routing delta.

// healthFixture installs one usage snapshot (pct per Claude account; absent =
// no reading) with per-account health, and clears recall and the ledger.
func healthFixture(t *testing.T, pct map[string]float64, health map[string]usagebudget.HealthState) {
	t.Helper()
	ResetLastKnown()
	ResetSpawnLedger()
	t.Cleanup(func() { ResetLastKnown(); ResetSpawnLedger() })
	now := time.Now()
	u := Usage{Claude: map[string]usagebudget.Reading{}, ClaudeHealth: health}
	for name, p := range pct {
		u.Claude[name] = usagebudget.Reading{Percentage: p, LastProbedAt: now, ResetAt: now.Add(time.Hour)}
	}
	t.Cleanup(SetUsageSource(func() (Usage, error) { return u, nil }))
}

func twoAccountConfig(t *testing.T, strategy string) config.Config {
	t.Helper()
	return config.Config{
		Backends: testBackends(),
		Accounts: map[string]config.Account{"personal": {ClaudeConfigDir: t.TempDir()}},
		BackendRouting: config.BackendRoutingConfig{Strategy: strategy, Tiers: []config.BackendTier{
			{Backend: "claude", Probe: config.ProbeClaudeUsage, ThresholdPct: 50},
			{Backend: "claude", Account: "personal", Probe: config.ProbeClaudeUsage, ThresholdPct: 50},
		}},
	}
}

func TestHeadroom_AccountHealthRanking(t *testing.T) {
	const (
		ok         = usagebudget.HealthOK
		signedOut  = usagebudget.HealthSignedOut
		unreadable = usagebudget.HealthUnreadable
	)
	for _, tc := range []struct {
		name        string
		pct         map[string]float64
		health      map[string]usagebudget.HealthState
		wantAccount string
	}{
		// The 2026-12-04 incident: default known over threshold, personal unread.
		{"over-threshold beats unreadable", map[string]float64{"default": 54}, map[string]usagebudget.HealthState{"personal": unreadable}, "default"},
		{"healthy unread still beats over-threshold", map[string]float64{"default": 54}, nil, "personal"},
		{"signed out never picked", map[string]float64{"default": 98, "personal": 1}, map[string]usagebudget.HealthState{"personal": signedOut}, "default"},
		{"unreadable picked when nothing else", nil, map[string]usagebudget.HealthState{"default": signedOut, "personal": unreadable}, "personal"},
		{"only signed out returns empty", nil, map[string]usagebudget.HealthState{"default": signedOut, "personal": signedOut}, ""},
		{"known with room beats everything", map[string]float64{"personal": 10}, map[string]usagebudget.HealthState{"default": ok}, "personal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			healthFixture(t, tc.pct, tc.health)
			got := ResolveChoice(twoAccountConfig(t, config.StrategyHeadroom), "", "")
			testutil.Equal(t, got.Account, tc.wantAccount)
			if tc.wantAccount == "" {
				testutil.Equal(t, got.Backend, "")
			}
		})
	}
}

func TestOrdered_SkipsSignedOut(t *testing.T) {
	healthFixture(t, map[string]float64{"personal": 10}, map[string]usagebudget.HealthState{"default": usagebudget.HealthSignedOut})
	testutil.Equal(t, ResolveChoice(twoAccountConfig(t, config.StrategyOrdered), "", "").Account, "personal")

	// Unreadable is still "unknown" under ordered: the first tier wins.
	healthFixture(t, map[string]float64{"personal": 10}, map[string]usagebudget.HealthState{"default": usagebudget.HealthUnreadable})
	testutil.True(t, ResolveChoice(twoAccountConfig(t, config.StrategyOrdered), "", "").Account != "personal")
}

func TestSignedOut_NoRecall(t *testing.T) {
	cfg := twoAccountConfig(t, config.StrategyHeadroom)
	// First resolution remembers personal at 10%.
	healthFixture(t, map[string]float64{"default": 60, "personal": 10}, nil)
	testutil.Equal(t, ResolveChoice(cfg, "", "").Account, "personal")
	// Its reading is gone and it is signed out: the memory must not be used.
	now := time.Now()
	u := Usage{
		Claude:       map[string]usagebudget.Reading{"default": {Percentage: 60, LastProbedAt: now, ResetAt: now.Add(time.Hour)}},
		ClaudeHealth: map[string]usagebudget.HealthState{"personal": usagebudget.HealthSignedOut},
	}
	t.Cleanup(SetUsageSource(func() (Usage, error) { return u, nil }))
	testutil.Equal(t, ResolveChoice(cfg, "", "").Account, "default")
}

// An unreadable account keeps its last-known recall: a recent real reading is
// better evidence than the failure streak.
func TestUnreadable_KeepsRecall(t *testing.T) {
	cfg := twoAccountConfig(t, config.StrategyHeadroom)
	healthFixture(t, map[string]float64{"default": 60, "personal": 10}, nil)
	testutil.Equal(t, ResolveChoice(cfg, "", "").Account, "personal")
	now := time.Now()
	u := Usage{
		Claude:       map[string]usagebudget.Reading{"default": {Percentage: 60, LastProbedAt: now, ResetAt: now.Add(time.Hour)}},
		ClaudeHealth: map[string]usagebudget.HealthState{"personal": usagebudget.HealthUnreadable},
	}
	t.Cleanup(SetUsageSource(func() (Usage, error) { return u, nil }))
	testutil.Equal(t, ResolveChoice(cfg, "", "").Account, "personal")
}

func TestLocalUsage_CarriesHealth(t *testing.T) {
	usagebudget.ResetHealthForTest()
	t.Cleanup(usagebudget.ResetHealthForTest)
	usagebudget.SetHealthForTest("personal", usagebudget.Health{State: usagebudget.HealthSignedOut})
	cfg := twoAccountConfig(t, config.StrategyHeadroom)
	u := LocalUsage(cfg)
	testutil.DeepEqual(t, u.ClaudeHealth, map[string]usagebudget.HealthState{"personal": usagebudget.HealthSignedOut})

	usagebudget.ResetHealthForTest()
	testutil.Nil(t, LocalUsage(cfg).ClaudeHealth)
}

func TestLocalReadings_UseProcessHealth(t *testing.T) {
	usagebudget.ResetHealthForTest()
	t.Cleanup(usagebudget.ResetHealthForTest)
	usagebudget.SetHealthForTest("", usagebudget.Health{State: usagebudget.HealthUnreadable})
	rd := currentReadings()
	testutil.Equal(t, rd.claudeHealth(""), usagebudget.HealthUnreadable)
	testutil.Equal(t, readings{}.claudeHealth("x"), usagebudget.HealthOK)
}

func TestDuplicateSkippedLikeSignedOut(t *testing.T) {
	read := captureSlog(t)
	cfg := twoAccountConfig(t, config.StrategyHeadroom)
	healthFixture(t, map[string]float64{"default": 60, "personal": 10}, nil)
	testutil.Equal(t, ResolveChoice(cfg, "", "").Account, "personal") // remembers personal at 10%
	now := time.Now()
	u := Usage{
		Claude:            map[string]usagebudget.Reading{"default": {Percentage: 60, LastProbedAt: now, ResetAt: now.Add(time.Hour)}},
		ClaudeHealth:      map[string]usagebudget.HealthState{"personal": usagebudget.HealthDuplicate},
		ClaudeDuplicateOf: map[string]string{"personal": "default"},
	}
	t.Cleanup(SetUsageSource(func() (Usage, error) { return u, nil }))
	testutil.Equal(t, ResolveChoice(cfg, "", "").Account, "default")
	testutil.Contains(t, read(), `same Claude login as \"default\"`)
	testutil.True(t, ResolveChoice(twoAccountConfig(t, config.StrategyOrdered), "", "").Account != "personal")
}

func TestLocalUsage_CarriesDuplicateOf(t *testing.T) {
	usagebudget.ResetHealthForTest()
	t.Cleanup(usagebudget.ResetHealthForTest)
	rd := readings{}
	testutil.Equal(t, rd.claudeDuplicateOf("personal"), "")
	rd.duplicateOf = func(a string) string { return a + "-of" }
	testutil.Equal(t, rd.claudeDuplicateOf(""), "default-of")
}

func TestHealthSource(t *testing.T) {
	src := HealthSource(func() (Usage, error) {
		return Usage{
			ClaudeHealth:      map[string]usagebudget.HealthState{"default": usagebudget.HealthDuplicate, "work": usagebudget.HealthSignedOut},
			ClaudeDuplicateOf: map[string]string{"default": "work"},
		}, nil
	})
	testutil.Equal(t, src(""), usagebudget.Health{State: usagebudget.HealthDuplicate, DuplicateOf: "work"})
	testutil.Equal(t, src("work").State, usagebudget.HealthSignedOut)
	testutil.Equal(t, src("personal"), usagebudget.Health{})
	failing := HealthSource(func() (Usage, error) { return Usage{}, errors.New("down") })
	testutil.Equal(t, failing("work"), usagebudget.Health{})
}
