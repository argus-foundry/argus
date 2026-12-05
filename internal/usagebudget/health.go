package usagebudget

import (
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/argus-foundry/argus/internal/uxlog"
)

// HealthState says whether Argus can use and measure a Claude account.
// See the usage-budget-routing spec ("Each Claude account carries a health
// state").
type HealthState string

const (
	// HealthOK is the default: the account is readable, or not yet known
	// to be broken.
	HealthOK HealthState = ""
	// HealthSignedOut means Claude Code shows the account as signed out
	// (its sign-in notice, or a Usage tab with no plan windows). Sessions
	// on it fail, so routing never picks it.
	HealthSignedOut HealthState = "signed_out"
	// HealthUnreadable means unreadableAfter consecutive probes failed with
	// no reading in between. Routing ranks it below every readable account.
	HealthUnreadable HealthState = "unreadable"
)

// unreadableAfter is how many consecutive probe failures make an account
// unreadable: 15 minutes at the 5-minute poll.
const unreadableAfter = 3

// Health is one account's current health.
type Health struct {
	State HealthState
	// Since is when the current non-ok state started: the first sign-out
	// observation, or the first failure of the streak.
	Since time.Time
	// Failures counts consecutive probe failures with no reading between.
	Failures int
	// DuplicateOf names the account whose Claude login this one shares
	// (State == HealthDuplicate only).
	DuplicateOf string
}

var healthStore struct {
	mu        sync.Mutex
	m         map[string]Health
	firstFail map[string]time.Time
	// dumped marks accounts whose current failure streak already logged a
	// timeout screen; cleared whenever the streak ends.
	dumped map[string]bool
}

// claimTimeoutDump reports whether this timeout is the first of account's
// current failure streak, and so should log the probe's last screen.
func claimTimeoutDump(account string) bool {
	key := healthKey(account)
	healthStore.mu.Lock()
	defer healthStore.mu.Unlock()
	if healthStore.dumped[key] {
		return false
	}
	if healthStore.dumped == nil {
		healthStore.dumped = map[string]bool{}
	}
	healthStore.dumped[key] = true
	return true
}

func healthKey(account string) string {
	if account == "" {
		return "default"
	}
	return account
}

// AccountHealth returns account's health. A duplicate login outranks every
// other state. Otherwise a bridge measurement that proves the account healthy
// (bridgeProvesHealthy) is a successful reading: it restores ok and resets a
// failure streak. An older one (a session measured before the credential
// broke) changes nothing.
func AccountHealth(account string) Health {
	if h, ok := duplicateHealth(account); ok {
		return h
	}
	key := healthKey(account)
	healthStore.mu.Lock()
	_, had := healthStore.m[key]
	healthStore.mu.Unlock()
	if !had {
		return Health{}
	}
	if r, ok := bridgeReading(account); ok && clearIfMeasuredAfter(account, r.LastProbedAt) {
		return Health{}
	}
	healthStore.mu.Lock()
	defer healthStore.mu.Unlock()
	return healthStore.m[key]
}

// bridgeProvesHealthy reports whether bridge reading r was measured after
// account's current non-ok state, or its current failure streak, began.
func bridgeProvesHealthy(account string, r Reading) bool {
	key := healthKey(account)
	healthStore.mu.Lock()
	defer healthStore.mu.Unlock()
	h, had := healthStore.m[key]
	return !had || r.LastProbedAt.After(sinceLocked(key, h))
}

// sinceLocked is when h's current non-ok state, or for an ok account its
// failure streak, began. Caller holds healthStore.mu.
func sinceLocked(key string, h Health) time.Time {
	if h.State == HealthOK {
		return healthStore.firstFail[key]
	}
	return h.Since
}

// MarkSignedOut records that account is signed out. source names what saw it
// ("probe" or "session <task id>") for the log line. Repeat marks keep the
// original Since and log nothing.
func MarkSignedOut(account, source string) {
	key := healthKey(account)
	healthStore.mu.Lock()
	prev := healthStore.m[key]
	if prev.State == HealthSignedOut {
		healthStore.mu.Unlock()
		return
	}
	setHealthLocked(key, Health{State: HealthSignedOut, Since: nowFunc()})
	delete(healthStore.dumped, key)
	healthStore.mu.Unlock()
	healthWarn("[usagebudget] account %q is signed out (seen by %s); routing will not pick it until a reading succeeds", key, source)
}

// recordProbeFailure counts one failed probe and reports the streak length.
// The third consecutive failure makes the account unreadable, unless it is
// already signed out, which is the stronger state.
func recordProbeFailure(account string) int {
	key := healthKey(account)
	now := nowFunc()
	healthStore.mu.Lock()
	h := healthStore.m[key]
	if h.Failures == 0 {
		if healthStore.firstFail == nil {
			healthStore.firstFail = map[string]time.Time{}
		}
		healthStore.firstFail[key] = now
	}
	h.Failures++
	entered := false
	if h.State == HealthOK && h.Failures >= unreadableAfter {
		h.State, h.Since, entered = HealthUnreadable, healthStore.firstFail[key], true
	}
	setHealthLocked(key, h)
	n := h.Failures
	healthStore.mu.Unlock()
	if entered {
		healthWarn("[usagebudget] account %q usage unreadable: %d probes in a row failed; routing ranks it below readable accounts", key, n)
	}
	return n
}

// recordHealthyReading returns account to ok after any successful reading.
func recordHealthyReading(account string) {
	clearHealth(account, nil)
}

// clearIfMeasuredAfter restores account to ok when a reading measured at
// at is newer than its current non-ok state or failure streak. The check and
// the clear share one critical section, so a state recorded in between is
// never wiped.
func clearIfMeasuredAfter(account string, at time.Time) bool {
	return clearHealth(account, &at)
}

func clearHealth(account string, measuredAt *time.Time) bool {
	key := healthKey(account)
	healthStore.mu.Lock()
	prev, had := healthStore.m[key]
	if measuredAt != nil && had && !measuredAt.After(sinceLocked(key, prev)) {
		healthStore.mu.Unlock()
		return false
	}
	delete(healthStore.dumped, key)
	if !had {
		healthStore.mu.Unlock()
		return true
	}
	delete(healthStore.m, key)
	delete(healthStore.firstFail, key)
	healthStore.mu.Unlock()
	if prev.State != HealthOK {
		msg := "[usagebudget] account " + quote(key) + " healthy again: usage read successfully (was " + string(prev.State) + ")"
		uxlog.Log("%s", msg)
		slog.Info(msg)
	}
	return true
}

func setHealthLocked(key string, h Health) {
	if healthStore.m == nil {
		healthStore.m = map[string]Health{}
	}
	healthStore.m[key] = h
}

func healthWarn(format string, args ...any) { logWarn(format, args...) }

func quote(s string) string { return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"` }

// ResetHealthForTest clears every account's health. Test-only.
func ResetHealthForTest() {
	healthStore.mu.Lock()
	defer healthStore.mu.Unlock()
	healthStore.m, healthStore.firstFail, healthStore.dumped = nil, nil, nil
}

// SetHealthForTest installs a health state for account. Test-only seam used
// by other packages' routing tests.
func SetHealthForTest(account string, h Health) {
	healthStore.mu.Lock()
	defer healthStore.mu.Unlock()
	setHealthLocked(healthKey(account), h)
}

// --- signed-out screen classification ---------------------------------------

// signInNotice reports whether the screen shows Claude Code's sign-in notice
// ("Not logged in · run /login", "Login expired · Please run /login").
func signInNotice(screen string) bool {
	return strings.Contains(strings.ToLower(screen), "run /login")
}

// planlessUsageTab reports whether the Usage tab has rendered its session cost
// block without any plan window. A subscription account always shows a
// "Current session" / "Current week" window there; the cost-only layout is
// what Claude Code renders when the account has no usable plan sign-in
// (captured live 2026-12-04, see the usage-budget-routing gotchas).
func planlessUsageTab(screen string) bool {
	if !strings.Contains(screen, "Estimated cost") || !strings.Contains(screen, "Total duration") {
		return false
	}
	return !hasPlanWindow(screen)
}

func hasPlanWindow(screen string) bool {
	lower := strings.ToLower(screen)
	return strings.Contains(lower, "current session") || strings.Contains(lower, "current week")
}

// timeoutScreen bounds the screen logged when a probe times out: plain text,
// at most maxDumpLines non-blank lines of at most maxDumpCols columns.
const (
	maxDumpLines = 25
	maxDumpCols  = 160
)

func timeoutScreen(screen string) string {
	var out []string
	for _, l := range strings.Split(screen, "\n") {
		l = strings.TrimRight(l, " ")
		if strings.TrimSpace(l) == "" {
			continue
		}
		if r := []rune(l); len(r) > maxDumpCols {
			l = string(r[:maxDumpCols])
		}
		out = append(out, l)
		if len(out) == maxDumpLines {
			break
		}
	}
	return strings.Join(out, "\n")
}
