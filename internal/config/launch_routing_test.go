package config

import (
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestLaunchPolicySelectionAndValidation(t *testing.T) {
	good := LaunchTarget{Model: "anthropic/claude-sonnet-5-5", OAuthAccount: DefaultAccountName, FiveHourBelow: 80, WeeklyBelow: 80}
	neg, off := -1, 0
	for _, tc := range []struct {
		name     string
		policies []LaunchPolicy
		err      string
		limit    int
	}{
		{name: "default burst guard", policies: []LaunchPolicy{{Backend: "pi", Targets: []LaunchTarget{good}}}, limit: 1},
		{name: "explicit zero", policies: []LaunchPolicy{{Backend: "pi", Targets: []LaunchTarget{good}, MaxUnsettled: &off}}},
		{name: "unrelated backend", policies: []LaunchPolicy{{Backend: "alias"}}},
		{name: "duplicate backend", policies: []LaunchPolicy{{Backend: "pi"}, {Backend: "pi"}}, err: "multiple policies"},
		{name: "no targets", policies: []LaunchPolicy{{Backend: "pi"}}, err: "needs targets"},
		{name: "negative burst guard", policies: []LaunchPolicy{{Backend: "pi", Targets: []LaunchTarget{good}, MaxUnsettled: &neg}}, err: "nonnegative"},
		{name: "Claude requires both windows", policies: []LaunchPolicy{{Backend: "pi", Targets: []LaunchTarget{{Model: good.Model, OAuthAccount: DefaultAccountName, WeeklyBelow: 80}}}}, err: "invalid target"},
		{name: "Codex does not have a supported short window", policies: []LaunchPolicy{{Backend: "pi", Targets: []LaunchTarget{{Model: "openai-codex/gpt-6.2-sol", OAuthAccount: DefaultAccountName, WeeklyBelow: 100, FiveHourBelow: 80}}}}, err: "invalid target"},
		{name: "API-key provider cannot replace Codex OAuth", policies: []LaunchPolicy{{Backend: "pi", Targets: []LaunchTarget{{Model: "openai/gpt-6.2-sol", OAuthAccount: DefaultAccountName, WeeklyBelow: 100}}}}, err: "invalid target"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policy, err := (LaunchRoutingConfig{Policies: tc.policies}).PolicyFor("pi")
			if tc.err != "" {
				testutil.True(t, err != nil)
				testutil.Contains(t, err.Error(), tc.err)
				testutil.Nil(t, policy)
				return
			}
			testutil.NoError(t, err)
			if tc.name == "unrelated backend" {
				testutil.Nil(t, policy)
				return
			}
			testutil.Equal(t, policy.Backend, "pi")
			testutil.Equal(t, policy.UnsettledLimit(), tc.limit)
		})
	}
}
