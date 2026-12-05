package usagebudget

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

// Tests for fix-unreadable-account-routing's usage-budget-routing delta.

// planlessUsageScreen is the Usage tab Claude Code rendered for the signed-out
// personal account on 2026-12-04: the session cost block, a plugin footprint
// table, and no plan windows.
const planlessUsageScreen = "\x1b[2J\x1b[H" +
	"Settings  Status   Config   Usage   Stats\r\n\r\n" +
	"Session\r\n" +
	"Estimated cost:         $0.0000\r\n" +
	"Total duration (API):   0s\r\n" +
	"Total duration (wall):  0s\r\n" +
	"Total code changes:     0 lines added, 0 lines removed\r\n" +
	"Usage:                  0 input, 0 output, 0 cache read, 0 cache write\r\n\r\n" +
	"Plugin skill-listing footprint\r\n" +
	"pr-review-toolkit           1 skill · ~27 tok/turn\r\n\r\n" +
	"←/→ to switch · Esc to close\r\n"

// accountProbe runs one probe of account "personal" against session f.
func accountProbe(t *testing.T, f *fakeUsageSession) {
	t.Helper()
	orig := startAccountUsageSession
	t.Cleanup(func() { startAccountUsageSession = orig })
	startAccountUsageSession = func(context.Context, string, string) (usageSession, error) { return f, nil }
	testutil.NoError(t, probeAccount(context.Background(), "personal", t.TempDir()))
}

func shortTimeout(t *testing.T) {
	t.Helper()
	orig := probeTimeout
	probeTimeout = 300 * time.Millisecond
	t.Cleanup(func() { probeTimeout = orig })
}

func TestProbe_PlanlessUsageTabMarksSignedOut(t *testing.T) {
	resetState(t)
	shortTimeout(t)
	readSlog := captureSlog(t)
	f := newFakeSession([]byte(planlessUsageScreen))
	start := time.Now()

	accountProbe(t, f)

	h := AccountHealth("personal")
	testutil.Equal(t, h.State, HealthSignedOut)
	testutil.Equal(t, h.Failures, 0)
	terminated, _, _ := f.state()
	testutil.True(t, terminated)
	testutil.True(t, time.Since(start) < probeTimeout)
	testutil.Contains(t, readSlog(), "is signed out (seen by probe)")
	testutil.False(t, strings.Contains(readSlog(), "timed out"))
	_, ok := CachedClaudePctForAccount("personal")
	testutil.False(t, ok)
}

func TestProbe_SignInNoticeMarksSignedOut(t *testing.T) {
	resetState(t)
	shortTimeout(t)
	f := newFakeSession([]byte("\x1b[2J\x1b[H❯ \r\n⏵⏵ bypass permissions on · Not logged in · run /login\r\n"))

	accountProbe(t, f)

	testutil.Equal(t, AccountHealth("personal").State, HealthSignedOut)
}

// A healthy account paints its plan windows right after the cost block; the
// settle wait must not call it signed out.
func TestProbe_DelayedPlanWindowsAreNotSignedOut(t *testing.T) {
	resetState(t)
	sampleNow()
	f := newFakeSession([]byte(planlessUsageScreen))
	go func() {
		time.Sleep(planlessSettle / 3)
		f.push(sampleUsageFrame())
	}()

	accountProbe(t, f)

	testutil.Equal(t, AccountHealth("personal").State, HealthOK)
	_, ok := CachedClaudePctForAccount("personal")
	testutil.True(t, ok)
}

func TestProbe_ThreeFailuresMakeUnreadableAndLogScreenOnce(t *testing.T) {
	resetState(t)
	shortTimeout(t)
	readSlog := captureSlog(t)
	base := time.Date(2026, 12, 4, 7, 12, 0, 0, time.UTC)
	now := base
	nowFunc = func() time.Time { return now }

	for i := range 3 {
		now = base.Add(time.Duration(i) * 5 * time.Minute)
		accountProbe(t, newFakeSession([]byte("\x1b[2J\x1b[HSomething new\r\nPress any key")))
		if i < 2 {
			testutil.Equal(t, AccountHealth("personal").State, HealthOK)
		}
	}

	h := AccountHealth("personal")
	testutil.Equal(t, h.State, HealthUnreadable)
	testutil.Equal(t, h.Failures, 3)
	testutil.True(t, h.Since.Equal(base))
	log := readSlog()
	testutil.Equal(t, strings.Count(log, "Something new"), 1)
	testutil.Equal(t, strings.Count(log, "probe timed out"), 3)
	testutil.Equal(t, strings.Count(log, "usage unreadable"), 1)
}

func TestProbe_ReadingRestoresHealth(t *testing.T) {
	resetState(t)
	sampleNow()
	readSlog := captureSlog(t)
	MarkSignedOut("personal", "probe")
	MarkSignedOut("personal", "probe") // repeat: no second log line

	accountProbe(t, newFakeSession(sampleUsageFrame()))

	testutil.Equal(t, AccountHealth("personal"), Health{})
	log := readSlog()
	testutil.Equal(t, strings.Count(log, "is signed out"), 1)
	testutil.Contains(t, log, "healthy again")
}

func TestAccountHealth_BridgeReadingRestoresHealth(t *testing.T) {
	resetState(t)
	since := time.Date(2026, 12, 4, 7, 12, 0, 0, time.UTC)
	SetHealthForTest("personal", Health{State: HealthUnreadable, Since: since, Failures: 4})
	restore := SetBridgeReader(func(account string) (Reading, bool) {
		return Reading{Percentage: 100, LastProbedAt: since.Add(time.Minute)}, account == "personal"
	})
	defer restore()

	testutil.Equal(t, AccountHealth("personal"), Health{})
	// Limit hit learned from a live session: the bridge's 100% window is the
	// account's reading, so routing scores it as over threshold.
	pct, ok := CachedClaudePctForAccount("personal")
	testutil.True(t, ok)
	testutil.Equal(t, pct, 100.0)
	restore()
	testutil.Equal(t, AccountHealth("personal"), Health{})
}

// A probe the caller abandoned (pre-spawn freshen cap, daemon shutdown) is not
// a failure of the account.
func TestProbe_AbandonedProbeIsNotAFailure(t *testing.T) {
	resetState(t)
	f := newFakeSession([]byte("\x1b[2J\x1b[HLoading…"))
	orig := startAccountUsageSession
	t.Cleanup(func() { startAccountUsageSession = orig })
	startAccountUsageSession = func(context.Context, string, string) (usageSession, error) { return f, nil }
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	testutil.NoError(t, probeAccount(ctx, "personal", t.TempDir()))

	testutil.Equal(t, AccountHealth("personal").Failures, 0)
}

func TestProbe_StartFailureCounts(t *testing.T) {
	resetState(t)
	orig := startAccountUsageSession
	t.Cleanup(func() { startAccountUsageSession = orig })
	startAccountUsageSession = func(context.Context, string, string) (usageSession, error) { return nil, errors.New("boom") }

	testutil.NoError(t, probeAccount(context.Background(), "personal", t.TempDir()))

	testutil.Equal(t, AccountHealth("personal").Failures, 1)
}

func TestSignedOutIsNotDowngradedByFailures(t *testing.T) {
	resetState(t)
	MarkSignedOut("", "session 1")
	for range 4 {
		recordProbeFailure("")
	}
	testutil.Equal(t, AccountHealth("default").State, HealthSignedOut)
	testutil.Equal(t, AccountHealth("").State, HealthSignedOut)
}

func TestTimeoutScreenBounds(t *testing.T) {
	var b strings.Builder
	for i := range 40 {
		b.WriteString(strings.Repeat("x", 200))
		b.WriteString("\n\n")
		_ = i
	}
	got := timeoutScreen(b.String())
	lines := strings.Split(got, "\n")
	testutil.Equal(t, len(lines), maxDumpLines)
	for _, l := range lines {
		testutil.Equal(t, len([]rune(l)), maxDumpCols)
	}
	testutil.Equal(t, timeoutScreen("  \n\n"), "")
}

func TestPlanlessUsageTab(t *testing.T) {
	for _, tc := range []struct {
		name   string
		screen string
		want   bool
	}{
		{"cost block only", "Estimated cost: $0\nTotal duration (API): 0s", true},
		{"with current session", "Estimated cost: $0\nTotal duration (API): 0s\nCurrent session\n10% used", false},
		{"with current week", "Estimated cost: $0\nTotal duration\nCurrent week (all models)", false},
		{"loading", "Loading usage…", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Equal(t, planlessUsageTab(tc.screen), tc.want)
		})
	}
}

// sampleNow pins the clock before sampleUsageFrame's weekly reset.
func sampleNow() {
	base := time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC)
	nowFunc = func() time.Time { return base }
}

// A live-session measurement taken before the account was seen signed out
// (still fresh for the bridge) must not undo the mark.
func TestAccountHealth_OlderBridgeReadingKeepsSignedOut(t *testing.T) {
	resetState(t)
	marked := time.Date(2026, 12, 4, 7, 12, 47, 0, time.UTC)
	nowFunc = func() time.Time { return marked }
	MarkSignedOut("personal", "session t1")
	restore := SetBridgeReader(func(account string) (Reading, bool) {
		return Reading{Percentage: 40, LastProbedAt: marked.Add(-10 * time.Minute)}, account == "personal"
	})
	defer restore()

	testutil.Equal(t, AccountHealth("personal").State, HealthSignedOut)
	testutil.Equal(t, AccountHealth("personal").State, HealthSignedOut)
}

// A streak that starts with a non-timeout failure still logs the screen on its
// first timeout; a reading ends the streak so the next one logs again.
func TestProbe_TimeoutScreenOncePerStreak(t *testing.T) {
	resetState(t)
	shortTimeout(t)
	sampleNow()
	readSlog := captureSlog(t)
	recordProbeFailure("personal") // e.g. a start error
	stuck := func() *fakeUsageSession { return newFakeSession([]byte("\x1b[2J\x1b[HStuck screen\r\n")) }

	accountProbe(t, stuck())
	accountProbe(t, stuck())
	testutil.Equal(t, strings.Count(readSlog(), "Stuck screen"), 1)

	accountProbe(t, newFakeSession(sampleUsageFrame()))
	accountProbe(t, stuck())
	testutil.Equal(t, strings.Count(readSlog(), "Stuck screen"), 2)
}

// A plan-less screen still marked "Refreshing…" is not final: no sign-out.
func TestProbe_RefreshingPlanlessScreenIsNotSignedOut(t *testing.T) {
	resetState(t)
	shortTimeout(t)
	f := newFakeSession([]byte(strings.Replace(planlessUsageScreen, "Plugin skill-listing footprint", "Refreshing…\r\nPlugin skill-listing footprint", 1)))

	accountProbe(t, f)

	h := AccountHealth("personal")
	testutil.Equal(t, h.State, HealthOK)
	testutil.Equal(t, h.Failures, 1)
}

// A bridge reading taken before a sign-out must not make the probe skip the
// account: the re-check would otherwise never see that it was fixed.
func TestProbe_OlderBridgeReadingDoesNotSkipProbe(t *testing.T) {
	resetState(t)
	sampleNow()
	marked := nowFunc()
	MarkSignedOut("personal", "session t1")
	restore := SetBridgeReader(func(account string) (Reading, bool) {
		return Reading{Percentage: 40, LastProbedAt: marked.Add(-5 * time.Minute)}, account == "personal"
	})
	defer restore()
	started := 0
	orig := startAccountUsageSession
	t.Cleanup(func() { startAccountUsageSession = orig })
	startAccountUsageSession = func(context.Context, string, string) (usageSession, error) {
		started++
		return newFakeSession(sampleUsageFrame()), nil
	}

	testutil.NoError(t, probeAccount(context.Background(), "personal", t.TempDir()))

	testutil.Equal(t, started, 1)
	testutil.Equal(t, AccountHealth("personal"), Health{})
}

// A bridge reading after a failure streak began resets the count, so a later
// failure does not tip the account into unreadable.
func TestAccountHealth_BridgeResetsFailureStreak(t *testing.T) {
	resetState(t)
	t0 := time.Date(2026, 12, 4, 7, 0, 0, 0, time.UTC)
	nowFunc = func() time.Time { return t0 }
	recordProbeFailure("personal")
	recordProbeFailure("personal")
	restore := SetBridgeReader(func(account string) (Reading, bool) {
		return Reading{Percentage: 10, LastProbedAt: t0.Add(time.Minute)}, account == "personal"
	})
	testutil.Equal(t, AccountHealth("personal"), Health{})
	restore()
	recordProbeFailure("personal")
	testutil.Equal(t, AccountHealth("personal").State, HealthOK)
	testutil.Equal(t, AccountHealth("personal").Failures, 1)
}

// A streak that began after the bridge measurement is not wiped by it.
func TestClearIfMeasuredAfterKeepsNewerStreak(t *testing.T) {
	resetState(t)
	t0 := time.Date(2026, 12, 4, 7, 0, 0, 0, time.UTC)
	nowFunc = func() time.Time { return t0.Add(time.Minute) }
	recordProbeFailure("personal")
	testutil.False(t, clearIfMeasuredAfter("personal", t0))
	testutil.Equal(t, AccountHealth("personal").Failures, 1)
	MarkSignedOut("personal", "session t1")
	testutil.False(t, clearIfMeasuredAfter("personal", t0.Add(30*time.Second)))
	testutil.True(t, clearIfMeasuredAfter("personal", t0.Add(2*time.Minute)))
	testutil.Equal(t, AccountHealth("personal"), Health{})
}
