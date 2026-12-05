package providerusage

import (
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/backendtier"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/usagebudget"
)

// fix-unreadable-account-routing: the usage snapshot carries account health.
func TestCachedHealth(t *testing.T) {
	oldClaude, oldCodex, oldHealth := cachedClaude, cachedCodex, accountHealth
	t.Cleanup(func() { cachedClaude, cachedCodex, accountHealth = oldClaude, oldCodex, oldHealth })
	cachedClaude = func(string, time.Time) (usagebudget.Reading, bool) { return usagebudget.Reading{}, false }
	cachedCodex = func() (backendtier.Reading, bool) { return backendtier.Reading{}, false }
	since := time.Date(2026, 12, 4, 15, 12, 0, 0, time.UTC)
	accountHealth = func(stored string) usagebudget.Health {
		switch stored {
		case "personal":
			return usagebudget.Health{State: usagebudget.HealthSignedOut, Since: since}
		case "":
			return usagebudget.Health{State: usagebudget.HealthUnreadable, Since: since}
		case "work":
			return usagebudget.Health{State: usagebudget.HealthDuplicate, Since: since, DuplicateOf: "personal"}
		}
		return usagebudget.Health{}
	}
	cfg := config.Config{Accounts: map[string]config.Account{
		"personal": {ClaudeConfigDir: "/Users/x/.claude-personal"},
		"work":     {ClaudeConfigDir: "/Users/x/.claude-work"},
	}}

	got := Cached(cfg)

	byName := map[string]int{}
	for i, a := range got.Claude {
		byName[a.Name] = i
	}
	def, personal, work := got.Claude[byName["default"]], got.Claude[byName["personal"]], got.Claude[byName["work"]]
	testutil.Equal(t, def.Health, "unreadable")
	testutil.Equal(t, def.HealthSince, "2026-12-04T15:12:00Z")
	testutil.Equal(t, def.ConfigDir, "")
	testutil.Equal(t, personal.Health, "signed_out")
	testutil.Equal(t, personal.ConfigDir, "/Users/x/.claude-personal")
	testutil.Equal(t, work.Health, "duplicate")
	testutil.Equal(t, work.DuplicateOf, "personal")
	testutil.Equal(t, work.ConfigDir, "/Users/x/.claude-work")
	testutil.Equal(t, personal.DuplicateOf, "")
}
