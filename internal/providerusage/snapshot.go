// Package providerusage assembles display snapshots from daemon-owned caches.
package providerusage

import (
	"time"

	"github.com/argus-foundry/argus/internal/backendtier"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/usagebudget"
)

var (
	cachedCodex  = backendtier.CachedReading
	cachedClaude = usagebudget.CachedDisplayReadingForAccount
	// accountHealth is a test seam; it reads daemon-held health only.
	accountHealth = usagebudget.AccountHealth
)

// storedName maps the default account's name to the "" key health uses.
func storedName(name string) string {
	if name == config.DefaultAccountName {
		return ""
	}
	return name
}

// Cached reads currently valid windows without triggering probes or sign-in checks.
func Cached(cfg config.Config) model.ProviderUsage {
	now := time.Now()
	out := model.ProviderUsage{Claude: make([]model.ClaudeUsageAccount, 0)}
	for _, name := range cfg.AccountNamesFor("claude") {
		label := cfg.Accounts[name].Label
		if label == "" {
			label = name
		}
		account := model.ClaudeUsageAccount{Name: name, Label: label}
		if reading, ok := cachedClaude(name, now); ok {
			account.Usage = ClaudeWindows(reading, now)
		}
		if h := accountHealth(storedName(name)); h.State != usagebudget.HealthOK {
			account.Health, account.HealthSince = string(h.State), timestamp(h.Since)
			account.DuplicateOf = h.DuplicateOf
			if h.State == usagebudget.HealthSignedOut || h.State == usagebudget.HealthDuplicate {
				account.ConfigDir = cfg.Accounts[name].ClaudeConfigDir
				if account.ConfigDir == "" {
					account.ConfigDir = "~/.claude"
				}
			}
		}
		out.Claude = append(out.Claude, account)
	}
	if reading, ok := cachedCodex(); ok {
		out.Codex = &model.CodexUsageWindow{
			WeeklyPct:      reading.Percentage,
			WeeklyResetsAt: timestamp(reading.ResetAt),
			LastProbedAt:   timestamp(reading.LastProbedAt),
		}
	}
	return out
}

// ClaudeWindows projects only the still-valid windows from an account reading.
func ClaudeWindows(reading usagebudget.Reading, now time.Time) *model.ClaudeUsageWindows {
	five, week := usagebudget.LiveWindows(reading, now)
	if five == nil && week == nil {
		return nil
	}
	out := &model.ClaudeUsageWindows{}
	if five != nil {
		pct := five.Percentage
		out.FiveHourPct, out.FiveHourResetsAt = &pct, timestamp(five.ResetAt)
	}
	if week != nil {
		pct := week.Percentage
		out.WeeklyPct, out.WeeklyResetsAt = &pct, timestamp(week.ResetAt)
	}
	return out
}

func timestamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
