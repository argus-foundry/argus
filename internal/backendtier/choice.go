package backendtier

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/usagebudget"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// Choice carries the identity scored by routing through to task creation.
type Choice struct{ Backend, Account, Reason, Step string }

// ResolveChoice optionally restricts selection to a backend and an account
// pin. A blank account permits each tier to select its own identity.
func ResolveChoice(cfg config.Config, backend, account string) Choice {
	strategy := cfg.BackendRouting.Strategy
	if strategy != "" && strategy != config.StrategyOrdered && strategy != config.StrategyHeadroom {
		warnUnknownStrategy(strategy)
	}
	var best, unread, over, unhealthy Choice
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
				rememberReading(string(tier.Probe), selected, pct, at)
			} else if stale, _, ok := recallReading(string(tier.Probe), selected); ok {
				pct, known = stale, true
			}
		}
		if known {
			adj, n := penalized(tier.Backend, selected, pct, at.probed)
			if n > 0 {
				uxlog.Log("[routing] burst penalty backend=%q account=%q spawns=%d usage=%.2f->%.2f", tier.Backend, selected, n, pct, adj)
				pct = adj
			}
		}
		choice.Reason = fmt.Sprintf("strategy=%s probe=%s known=%t usage=%.2f threshold=%d", strategy, tier.Probe, known, pct, tier.ThresholdPct)
		if strategy != config.StrategyHeadroom {
			if tier.Probe == config.ProbeNone || !known || pct < float64(tier.ThresholdPct) {
				return choice
			}
			continue
		}
		if !known && health == usagebudget.HealthUnreadable {
			// Probes keep failing on this account: rank it below every
			// account known to work, over-threshold ones included.
			choice.Reason += " health=unreadable"
			if n := recentSpawns(tier.Backend, selected, time.Time{}); unhealthy.Backend == "" || n < unhealthySpawns {
				unhealthy, unhealthySpawns = choice, n
			}
			continue
		}
		if !known {
			// Fewest recent spawns wins so a burst of unread tiers rotates;
			// list order breaks ties (strict <).
			if n := recentSpawns(tier.Backend, selected, time.Time{}); unread.Backend == "" || n < unreadSpawns {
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
	if best.Backend != "" {
		return best
	}
	if unread.Backend != "" {
		return unread
	}
	if over.Backend != "" {
		over.Reason += " (all tiers over threshold; least-used)"
		msg := fmt.Sprintf("[backendtier] all tiers over threshold; least-used backend=%q account=%q usage=%.2f", over.Backend, over.Account, overPct)
		uxlog.Log("%s", msg)
		slog.Warn(msg)
		return over
	}
	if unhealthy.Backend != "" {
		unhealthy.Reason += " (only unreadable tiers left)"
		msg := fmt.Sprintf("[backendtier] only unreadable tiers left; chose backend=%q account=%q", unhealthy.Backend, unhealthy.Account)
		uxlog.Log("%s", msg)
		slog.Warn(msg)
		return unhealthy
	}
	return Choice{}
}
