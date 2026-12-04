package providerusage

import (
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/backendtier"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/usagebudget"
)

func TestCached(t *testing.T) {
	oldClaude, oldCodex := cachedClaude, cachedCodex
	t.Cleanup(func() { cachedClaude, cachedCodex = oldClaude, oldCodex })

	now := time.Now().UTC().Truncate(time.Second)
	claude := usagebudget.Reading{
		FiveHour:     &usagebudget.Window{Percentage: 0, ResetAt: now.Add(time.Hour)},
		SevenDay:     &usagebudget.Window{Percentage: 88, ResetAt: now.Add(-time.Hour)},
		LastProbedAt: now,
	}
	cfg := config.Config{Accounts: map[string]config.Account{
		"work":       {Label: "Work", ClaudeConfigDir: "/unused/work"},
		"codex-only": {CodexHome: "/unused/codex"},
	}}
	cachedClaude = func(name string, _ time.Time) (usagebudget.Reading, bool) {
		return claude, name == "work"
	}
	depleted := backendtier.Reading{Percentage: 100, LastProbedAt: now}
	for _, tc := range []struct {
		name   string
		codex  backendtier.Reading
		ok     bool
		window *model.CodexUsageWindow
	}{
		{"depleted hold", depleted, true, &model.CodexUsageWindow{WeeklyPct: 100, LastProbedAt: timestamp(now)}},
		{"weekly", backendtier.Reading{Percentage: 84, ResetAt: now.Add(time.Hour)}, true, &model.CodexUsageWindow{WeeklyPct: 84, WeeklyResetsAt: timestamp(now.Add(time.Hour))}},
		{"missing", backendtier.Reading{}, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cachedCodex = func() (backendtier.Reading, bool) { return tc.codex, tc.ok }
			got := Cached(cfg)
			zero := 0.0
			testutil.DeepEqual(t, got.Claude, []model.ClaudeUsageAccount{
				{Name: "default", Label: "default"},
				{Name: "work", Label: "Work", Usage: &model.ClaudeUsageWindows{FiveHourPct: &zero, FiveHourResetsAt: now.Add(time.Hour).Format(time.RFC3339)}},
			})
			testutil.DeepEqual(t, got.Codex, tc.window)
		})
	}
}

func TestClaudeWindows(t *testing.T) {
	now := time.Now()
	testutil.Nil(t, ClaudeWindows(usagebudget.Reading{}, now))
	r := usagebudget.Reading{
		SevenDay: &usagebudget.Window{Percentage: 78, ResetAt: now.Add(time.Hour), LastProbedAt: now},
	}
	got := ClaudeWindows(r, now)
	testutil.NotNil(t, got)
	testutil.Nil(t, got.FiveHourPct)
	testutil.Equal(t, *got.WeeklyPct, 78.0)
	testutil.Equal(t, got.WeeklyResetsAt, r.SevenDay.ResetAt.UTC().Format(time.RFC3339))
}
