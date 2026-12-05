package agent

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/usagebudget"
)

var accountUsageSource struct {
	sync.RWMutex
	read func(cfg config.Config) map[string]usagebudget.Reading
}

// SetAccountUsageSource replaces where per-account Claude usage is read from.
// The daemon keeps the default (its own usagebudget caches); the local TUI
// installs a daemon RPC, since the probe caches live in the daemon. nil
// restores the default. Returns a restore func.
func SetAccountUsageSource(read func(cfg config.Config) map[string]usagebudget.Reading) func() {
	accountUsageSource.Lock()
	previous := accountUsageSource.read
	accountUsageSource.read = read
	accountUsageSource.Unlock()
	return func() {
		accountUsageSource.Lock()
		accountUsageSource.read = previous
		accountUsageSource.Unlock()
	}
}

// AccountUsage returns the current reading of every Claude-capable account,
// keyed by account name ("default" for the default account). An account with
// no valid reading is absent.
func AccountUsage(cfg config.Config) map[string]usagebudget.Reading {
	accountUsageSource.RLock()
	read := accountUsageSource.read
	accountUsageSource.RUnlock()
	if read != nil {
		if out := read(cfg); out != nil {
			return out
		}
		return map[string]usagebudget.Reading{}
	}
	return LocalAccountUsage(cfg)
}

// LocalAccountUsage reads this process's usagebudget caches directly.
func LocalAccountUsage(cfg config.Config) map[string]usagebudget.Reading {
	out := map[string]usagebudget.Reading{}
	for _, name := range cfg.AccountNamesFor("claude") {
		if r, ok := usagebudget.CachedReadingForAccount(name); ok {
			out[name] = r
		}
	}
	return out
}

// PickMoveTarget resolves the "auto" move target: among accounts that support
// backendCommand other than exclude, the one with the lowest current usage
// (the fuller valid window). Unknown usage counts as 0%; ties keep candidate
// order ("default", then names sorted). ok is false when no candidate exists.
func PickMoveTarget(cfg config.Config, usage map[string]usagebudget.Reading, backendCommand, exclude string) (string, string, bool) {
	return pickMoveTargetWhere(cfg, usage, backendCommand, exclude, nil)
}

// pickMoveTargetWhere is PickMoveTarget limited to accounts keep accepts
// (nil keeps every account).
func pickMoveTargetWhere(cfg config.Config, usage map[string]usagebudget.Reading, backendCommand, exclude string, keep func(string) bool) (string, string, bool) {
	best, bestPct := "", 0.0
	var scores []string
	for _, name := range cfg.AccountNamesFor(backendCommand) {
		if name == exclude || (keep != nil && !keep(name)) {
			continue
		}
		pct := usage[name].Percentage
		scores = append(scores, fmt.Sprintf("%s=%.0f", name, pct))
		if best == "" || pct < bestPct {
			best, bestPct = name, pct
		}
	}
	return best, strings.Join(scores, " "), best != ""
}

// NormalizeAccount maps a stored account ("" for default) to its name.
func NormalizeAccount(stored string) string {
	if s := strings.TrimSpace(stored); s != "" {
		return s
	}
	return config.DefaultAccountName
}

// storedAccount maps an account name to its stored form ("" for default).
func storedAccount(name string) string {
	if name == config.DefaultAccountName {
		return ""
	}
	return name
}

// AccountDepleted reports whether a reading shows the account out of budget at
// now: a live (valid, fresh) five-hour or weekly window at 100% or more. A
// missing, stale or reset reading is never depleted (unknown fails open), which
// matches how headroom routing treats accounts it has no reading for.
func AccountDepleted(r usagebudget.Reading, now time.Time) bool {
	five, week := usagebudget.LiveWindows(r, now)
	return (five != nil && five.Percentage >= 100) || (week != nil && week.Percentage >= 100)
}

// accountHealth reads an account's health in this process. Test seam.
var accountHealth = usagebudget.AccountHealth

var accountHealthSource struct {
	sync.RWMutex
	read func(stored string) usagebudget.Health
}

// SetAccountHealthSource replaces where account health is read from. The
// daemon keeps the default (its own usagebudget health); the local TUI
// installs one backed by the daemon's routing readings, since health lives
// only in the daemon. nil restores the default. Returns a restore func.
func SetAccountHealthSource(read func(stored string) usagebudget.Health) func() {
	accountHealthSource.Lock()
	previous := accountHealthSource.read
	accountHealthSource.read = read
	accountHealthSource.Unlock()
	return func() {
		accountHealthSource.Lock()
		accountHealthSource.read = previous
		accountHealthSource.Unlock()
	}
}

// readAccountHealth reads stored account health from the installed source,
// else this process's.
func readAccountHealth(stored string) usagebudget.Health {
	accountHealthSource.RLock()
	read := accountHealthSource.read
	accountHealthSource.RUnlock()
	if read != nil {
		return read(stored)
	}
	return accountHealth(stored)
}

// AccountSignedOut reports whether Claude Code shows the named account
// (normalized, "default" for the default account) as signed out. Health lives
// in the daemon; other processes always see ok.
func AccountSignedOut(name string) bool {
	return readAccountHealth(storedAccount(name)).State == usagebudget.HealthSignedOut
}

// AccountUnusable reports whether the resident cannot run turns on the named
// account: depleted, or signed out (fix-unreadable-account-routing). An
// unreadable account is not unusable: its reading is unknown, and unknown
// fails open.
func AccountUnusable(name string, r usagebudget.Reading, now time.Time) bool {
	return AccountDepleted(r, now) || AccountSignedOut(name) || AccountDuplicateOf(name) != ""
}

// AccountDuplicateOf names the account whose Claude login the named account
// shares, or "" when it has its own (daemon-held, like AccountSignedOut).
func AccountDuplicateOf(name string) string {
	if h := readAccountHealth(storedAccount(name)); h.State == usagebudget.HealthDuplicate {
		return h.DuplicateOf
	}
	return ""
}
