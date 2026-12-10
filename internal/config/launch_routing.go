package config

import (
	"fmt"
	"regexp"
	"strings"
)

// LaunchRoutingConfig is opt-in. Policies are scoped to a concrete backend;
// legacy backend/account tiers still select that backend independently.
type LaunchRoutingConfig struct {
	Policies   []LaunchPolicy `toml:"policy"`
	LegacyMode string         `toml:"legacy_mode"` // empty/legacy, shadow, unified
}

type LaunchPolicy struct {
	Backend string         `toml:"backend"`
	Targets []LaunchTarget `toml:"target"`
	// MaxUnsettled is a per-subscription burst guard. Unset defaults to one;
	// zero disables the guard without changing measured quota thresholds.
	MaxUnsettled *int `toml:"max_unsettled"`
}

type LaunchTarget struct {
	Model string `toml:"model"`
	// OAuthAccount is the operator's attestation that Pi's OAuth login uses
	// this Argus quota account. V1 accepts only the default account.
	OAuthAccount  string `toml:"oauth_account"`
	FiveHourBelow int    `toml:"five_hour_below"`
	WeeklyBelow   int    `toml:"weekly_below"`
	AllowUnknown  bool   `toml:"allow_unknown_usage"`
}

var launchModelID = regexp.MustCompile(`^(anthropic|openai-codex)/[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

// PolicyFor returns only the requested concrete policy. Invalid opt-in rules
// error on use (rather than discarding the TOML overlay and launching legacy).
func (c LaunchRoutingConfig) PolicyFor(backend string) (*LaunchPolicy, error) {
	var found *LaunchPolicy
	for i := range c.Policies {
		p := &c.Policies[i]
		if p.Backend != backend {
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("launch routing: multiple policies for backend %q", backend)
		}
		found = p
	}
	if found == nil {
		return nil, nil
	}
	if len(found.Targets) == 0 || (found.MaxUnsettled != nil && *found.MaxUnsettled < 0) {
		return nil, fmt.Errorf("launch routing: backend %q needs targets and a nonnegative max_unsettled", backend)
	}
	for i, t := range found.Targets {
		if !launchModelID.MatchString(t.Model) || t.OAuthAccount != DefaultAccountName ||
			t.WeeklyBelow < 1 || t.WeeklyBelow > 100 || t.FiveHourBelow < 0 || t.FiveHourBelow > 100 ||
			(strings.HasPrefix(t.Model, "openai-codex/") && t.FiveHourBelow != 0) ||
			(strings.HasPrefix(t.Model, "anthropic/") && t.FiveHourBelow == 0) {
			return nil, fmt.Errorf("launch routing: invalid target %d for backend %q (use an exact provider/model, default OAuth account and supported quota gates)", i+1, backend)
		}
	}
	return found, nil
}

func (p LaunchPolicy) UnsettledLimit() int {
	if p.MaxUnsettled != nil {
		return *p.MaxUnsettled
	}
	return 1
}
