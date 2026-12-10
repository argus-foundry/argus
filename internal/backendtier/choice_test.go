package backendtier

import (
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/usagebudget"
)

func TestLaunchRoutingLegacyShadowMatchesProductionRanking(t *testing.T) {
	for _, tc := range []struct {
		name, strategy, account, backend string
		claude, codex                    float64
		want                             string
	}{
		{"ordered caps out", config.StrategyOrdered, "", "", 90, 95, ""},
		{"ordered first eligible", config.StrategyOrdered, "", "", 70, 30, "claude"},
		{"headroom", config.StrategyHeadroom, "", "", 70, 30, "codex"},
		{"headroom least used", config.StrategyHeadroom, "", "", 90, 95, "claude"},
		{"backend pin", config.StrategyHeadroom, "", "claude", 70, 30, "claude"},
		{"account pin", config.StrategyHeadroom, "personal", "", 70, 30, "claude"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withCachedPct(t, unknown(), unknown())
			installSource(t, Usage{Claude: map[string]usagebudget.Reading{"default": {Percentage: tc.claude}, "personal": {Percentage: tc.claude}}, Codex: &usagebudget.Reading{Percentage: tc.codex}}, nil)
			cfg := personalCfg(tc.strategy, claudeAcct("", 80), config.BackendTier{Backend: "codex", Probe: config.ProbeCodexUsage, ThresholdPct: 80})
			legacy := ResolveChoice(cfg, tc.backend, tc.account)
			testutil.Equal(t, legacy.Backend, tc.want)
			for _, mode := range []string{"shadow", "unified"} {
				t.Run(mode, func(t *testing.T) {
					cfg.LaunchRouting.LegacyMode = mode
					testutil.Equal(t, ResolveChoice(cfg, tc.backend, tc.account), legacy)
				})
			}
		})
	}
}
