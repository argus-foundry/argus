package backendtier

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/launchrouting"
	"github.com/argus-foundry/argus/internal/usagebudget"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// Choice carries the identity scored by routing through to task creation.
type Choice struct{ Backend, Account, Reason, Step string }

// ResolveChoice optionally restricts selection to a backend and an account
// pin. A blank account permits each tier to select its own identity.
func ResolveChoice(cfg config.Config, backend, account string) Choice {
	return resolveChoice(cfg, backend, account, true)
}

// ResolveChoicePreview must not change last-known usage or reservations.
func ResolveChoicePreview(cfg config.Config, backend, account string) Choice {
	return resolveChoice(cfg, backend, account, false)
}

func resolveChoice(cfg config.Config, backend, account string, remember bool) Choice {
	strategy := cfg.BackendRouting.Strategy
	if strategy != "" && strategy != config.StrategyOrdered && strategy != config.StrategyHeadroom {
		warnUnknownStrategy(strategy)
	}
	var best, unread, over, unhealthy Choice
	headroomStrategy := strategy == config.StrategyHeadroom
	mode := cfg.LaunchRouting.LegacyMode
	compare := mode == "shadow" || mode == "unified"
	var scored []launchrouting.LegacyTier
	var choices []Choice
	unreadSpawns, unhealthySpawns := 0, 0
	var score, overPct float64
	var rd readings
	haveReadings := false
	for _, tier := range cfg.BackendRouting.Tiers {
		b, ok := cfg.Backends[tier.Backend]
		if !ok || (backend != "" && tier.Backend != backend) {
			continue
		}
		if tier.Account != "" {
			err := cfg.ValidateAccount(tier.Account)
			if err == nil && !cfg.AccountSupports(tier.Account, b.Command) {
				err = fmt.Errorf("account does not support backend")
			}
			if err != nil {
				msg := fmt.Sprintf("[backendtier] skipping backend=%q account=%q: %v", tier.Backend, tier.Account, err)
				uxlog.Log("%s", msg)
				slog.Warn(msg)
				continue
			}
		}
		selected := account
		if selected == "" {
			selected = tier.Account
		}
		if selected == "" {
			selected = cfg.ResolveAccount("", "")
		}
		choice := Choice{Backend: tier.Backend, Account: selected}
		var pct float64
		var known bool
		var at readingTimes
		health := usagebudget.HealthOK
		switch tier.Probe {
		case config.ProbeNone:
		case config.ProbeClaudeUsage, config.ProbeCodexUsage:
			if !haveReadings {
				rd, haveReadings = currentReadings(), true
			}
			if tier.Probe == config.ProbeClaudeUsage {
				health = rd.claudeHealth(selected)
				if health == usagebudget.HealthSignedOut || health == usagebudget.HealthDuplicate {
					// Sessions on a signed-out account fail at once, and a
					// duplicate login would spend another account's budget
					// under this name: never pick either, under any strategy,
					// and never recall its old reading
					// (fix-unreadable-account-routing).
					why := "signed out (run /login for that account)"
					if health == usagebudget.HealthDuplicate {
						why = fmt.Sprintf("same Claude login as %q (run /login with the right account)", rd.claudeDuplicateOf(selected))
					}
					msg := fmt.Sprintf("[routing] skipping backend=%q account=%q: %s", tier.Backend, selected, why)
					uxlog.Log("%s", msg)
					slog.Warn(msg)
					continue
				}
				pct, known = rd.claude(selected)
				if rd.claudeAt != nil {
					at = rd.claudeAt(selected)
				}
			} else if selected == "" || selected == config.DefaultAccountName {
				pct, known = rd.codex()
				if rd.codexAt != nil {
					at = rd.codexAt()
				}
			}
		default:
			continue
		}
		if tier.Probe == config.ProbeClaudeUsage || tier.Probe == config.ProbeCodexUsage {
			if known {
				if remember {
					rememberReading(string(tier.Probe), selected, pct, at)
				}
			} else if stale, _, ok := recallReading(string(tier.Probe), selected); ok {
				pct, known = stale, true
			}
		}
		if known {
			adj, n := penalized(tier.Backend, selected, pct, at.probed, remember)
			if n > 0 {
				uxlog.Log("[routing] burst penalty backend=%q account=%q spawns=%d usage=%.2f->%.2f", tier.Backend, selected, n, pct, adj)
				pct = adj
			}
		}
		choice.Reason = fmt.Sprintf("strategy=%s probe=%s known=%t usage=%.2f threshold=%d", strategy, tier.Probe, known, pct, tier.ThresholdPct)
		pending := 0
		if headroomStrategy && !known {
			pending = countRecentSpawns(tier.Backend, selected, time.Time{}, remember)
		}
		unreadable := headroomStrategy && !known && health == usagebudget.HealthUnreadable
		if unreadable {
			choice.Reason += " health=unreadable"
		}
		if compare {
			cmpChoice := choice
			if unreadable {
				cmpChoice.Reason += " (only unreadable tiers left)"
			}
			if headroomStrategy && known && !(float64(tier.ThresholdPct)-pct > 0) {
				cmpChoice.Reason += " (all tiers over threshold; least-used)"
			}
			choices = append(choices, cmpChoice)
			scored = append(scored, launchrouting.LegacyTier{Known: known, Uncapped: tier.Probe == config.ProbeNone,
				Percent: pct, Threshold: tier.ThresholdPct, Pending: pending, Unreadable: unreadable})
		}
		if !headroomStrategy {
			if tier.Probe == config.ProbeNone || !known || pct < float64(tier.ThresholdPct) {
				best = choice
				break
			}
			continue
		}
		if unreadable {
			// Probes keep failing on this account: rank it below every
			// account known to work, over-threshold ones included.
			if n := pending; unhealthy.Backend == "" || n < unhealthySpawns {
				unhealthy, unhealthySpawns = choice, n
			}
			continue
		}
		if !known {
			// Fewest recent spawns wins so a burst of unread tiers rotates;
			// list order breaks ties (strict <).
			if n := pending; unread.Backend == "" || n < unreadSpawns {
				unread, unreadSpawns = choice, n
			}
			continue
		}
		headroom := float64(tier.ThresholdPct) - pct
		if headroom > 0 {
			if best.Backend == "" || headroom > score {
				best, score = choice, headroom
			}
		} else if over.Backend == "" || pct < overPct {
			over, overPct = choice, pct
		}
	}
	// Preference under headroom: a known tier with room > a tier with no
	// reading (unknown fails open) > the least-used tier when every known tier
	// is at/over its threshold. The last case must still pick a tier: returning
	// empty would let callers fall back to the default backend on the default
	// account, which is the most likely to be the depleted one.
	legacy := best
	if legacy.Backend == "" {
		legacy = unread
	}
	if legacy.Backend == "" && over.Backend != "" {
		over.Reason += " (all tiers over threshold; least-used)"
		msg := fmt.Sprintf("[backendtier] all tiers over threshold; least-used backend=%q account=%q usage=%.2f", over.Backend, over.Account, overPct)
		uxlog.Log("%s", msg)
		slog.Warn(msg)
		legacy = over
	}
	if legacy.Backend == "" && unhealthy.Backend != "" {
		unhealthy.Reason += " (only unreadable tiers left)"
		msg := fmt.Sprintf("[backendtier] only unreadable tiers left; chose backend=%q account=%q", unhealthy.Backend, unhealthy.Account)
		uxlog.Log("%s", msg)
		slog.Warn(msg)
		legacy = unhealthy
	}
	if !compare {
		return legacy
	}
	var unified Choice
	if idx := launchrouting.RankLegacy(scored, headroomStrategy); idx >= 0 {
		unified = choices[idx]
	}
	if unified != legacy {
		if remember {
			slog.Warn("[launch-routing] legacy ranking divergence; preserving old route", "mode", mode, "strategy", strategy,
				"legacy_backend", legacy.Backend, "legacy_account", legacy.Account, "unified_backend", unified.Backend, "unified_account", unified.Account)
			uxlog.Log("[launch-routing] legacy ranking divergence mode=%s strategy=%s", mode, strategy)
		}
		return legacy
	}
	if remember && mode == "shadow" {
		slog.Info("[launch-routing] legacy ranking shadow match", "strategy", strategy, "backend", legacy.Backend, "account", legacy.Account, "candidates", len(scored))
	}
	if mode == "unified" {
		return unified
	}
	return legacy
}
