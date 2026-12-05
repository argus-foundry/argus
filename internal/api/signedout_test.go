package api

import (
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/usagebudget"
)

// Tests for fix-unreadable-account-routing: a live session's sign-in notice
// marks its account signed out.

// loginExpiredTail is how Claude Code painted the notice in a real session
// log (2026-12-04): words separated by cursor moves, not spaces.
var loginExpiredTail = []byte("\x1b[2C\x1b[38;5;9m⏺\x1b[1CLogin\x1b[1Cexpired\x1b[1C·\x1b[1CPlease\x1b[1Crun\x1b[1C/login\x1b[39m\r\n❯ ")

func resetHealth(t *testing.T) {
	t.Helper()
	usagebudget.ResetHealthForTest()
	t.Cleanup(usagebudget.ResetHealthForTest)
}

func TestHasSignInNotice(t *testing.T) {
	for _, tc := range []struct {
		name string
		tail []byte
		want bool
	}{
		{"login expired", loginExpiredTail, true},
		{"footer", []byte("⏵⏵ bypass permissions on · Not logged in · run /login"), true},
		{"ordinary output", []byte("Running tests…\nok"), false},
		{"empty", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) { testutil.Equal(t, hasSignInNotice(tc.tail), tc.want) })
	}
}

func TestIdleWatcherMarksSignedOutAfterTwoTicks(t *testing.T) {
	resetHealth(t)
	s, r, _ := bridgeAuthorityServer(t)
	r.session.tail = loginExpiredTail
	state := newIdleWatcherState()

	s.idleWatcherTick(state)
	testutil.Equal(t, usagebudget.AccountHealth("").State, usagebudget.HealthOK)
	s.idleWatcherTick(state)
	testutil.Equal(t, usagebudget.AccountHealth("").State, usagebudget.HealthSignedOut)
}

func TestIdleWatcherOneTickMatchIgnored(t *testing.T) {
	resetHealth(t)
	s, r, _ := bridgeAuthorityServer(t)
	state := newIdleWatcherState()
	r.session.tail = loginExpiredTail
	s.idleWatcherTick(state)
	r.session.tail = []byte("back to work")
	s.idleWatcherTick(state)
	r.session.tail = loginExpiredTail
	s.idleWatcherTick(state)
	testutil.Equal(t, usagebudget.AccountHealth("").State, usagebudget.HealthOK)
}

func TestSignedOutUsesTaskAccountAndSkipsNonClaude(t *testing.T) {
	resetHealth(t)
	s, d := testServer(t)
	testutil.NoError(t, d.SetBackend("cx", config.Backend{Command: "codex"}))
	testutil.NoError(t, d.SetBackend("cl", config.Backend{Command: "claude"}))
	claudeTask := &model.Task{Name: "a", Backend: "cl", Account: "personal", Status: model.StatusInProgress}
	codexTask := &model.Task{Name: "b", Backend: "cx", Account: "work", Status: model.StatusInProgress}
	testutil.NoError(t, d.Add(claudeTask))
	testutil.NoError(t, d.Add(codexTask))
	state := newIdleWatcherState()
	tails := newTickTails(func(string) []byte { return loginExpiredTail })
	ids := []string{claudeTask.ID, codexTask.ID, "unscanned"}
	for range 2 {
		tails.m = map[string][]byte{}
		tails.tail(claudeTask.ID)
		tails.tail(codexTask.ID)
		s.detectSignedOutSessions(state, ids, tails)
	}
	testutil.Equal(t, usagebudget.AccountHealth("personal").State, usagebudget.HealthSignedOut)
	testutil.Equal(t, usagebudget.AccountHealth("work").State, usagebudget.HealthOK)
	testutil.Equal(t, state.signedOut["unscanned"], 0)
}

// A session not scanned this tick keeps its streak instead of losing it.
func TestSignedOutStreakSurvivesUnscannedTick(t *testing.T) {
	resetHealth(t)
	s, r, task := bridgeAuthorityServer(t)
	_ = r
	state := newIdleWatcherState()
	tails := newTickTails(func(string) []byte { return loginExpiredTail })
	tails.tail(task.ID)
	s.detectSignedOutSessions(state, []string{task.ID}, tails)
	s.detectSignedOutSessions(state, []string{task.ID}, newTickTails(func(string) []byte { return nil }))
	testutil.Equal(t, state.signedOut[task.ID], 1)
	s.detectSignedOutSessions(state, []string{task.ID}, tails)
	testutil.Equal(t, usagebudget.AccountHealth("").State, usagebudget.HealthSignedOut)
}

func TestTickTailsMemoizes(t *testing.T) {
	calls := 0
	tails := newTickTails(func(string) []byte { calls++; return []byte("x") })
	_, ok := tails.peek("a")
	testutil.False(t, ok)
	tails.tail("a")
	tails.tail("a")
	got, ok := tails.peek("a")
	testutil.True(t, ok)
	testutil.Equal(t, string(got), "x")
	testutil.Equal(t, calls, 1)
}

// A healthy session whose conversation quotes the notice (an agent reading
// this very change, or explaining a sign-in fix) is not flagged once the
// quote has scrolled above the screen's last rows.
func TestSignedOutIgnoresQuotedNoticeInHistory(t *testing.T) {
	resetHealth(t)
	s, r, _ := bridgeAuthorityServer(t)
	tail := []byte("The footer reads: Not logged in · run /login\r\n")
	for i := range 12 {
		tail = append(tail, []byte("⏺ step "+string(rune('a'+i))+" done\r\n")...)
	}
	r.session.tail = append(tail, []byte("❯ ")...)
	state := newIdleWatcherState()

	for range 3 {
		s.idleWatcherTick(state)
	}

	testutil.Equal(t, usagebudget.AccountHealth("").State, usagebudget.HealthOK)
}

// Prose that mentions "run /login" on the screen's last rows has no "·"
// separator before it, so it is not a notice.
func TestSignedOutIgnoresProseOnLastRow(t *testing.T) {
	resetHealth(t)
	s, r, _ := bridgeAuthorityServer(t)
	r.session.tail = []byte("⏺ If Settings says signed out, run /login with CLAUDE_CONFIG_DIR set.\r\n❯ ")
	state := newIdleWatcherState()
	for range 3 {
		s.idleWatcherTick(state)
	}
	testutil.Equal(t, usagebudget.AccountHealth("").State, usagebudget.HealthOK)
}

// A notice worded differently from the two known ones is still caught by its
// shape.
func TestSignedOutMatchesNoticeShape(t *testing.T) {
	resetHealth(t)
	s, r, _ := bridgeAuthorityServer(t)
	r.session.tail = []byte("\x1b[2C⏺\x1b[1CInvalid\x1b[1CAPI\x1b[1Ckey\x1b[1C·\x1b[1CPlease\x1b[1Crun\x1b[1C/login\r\n❯ ")
	state := newIdleWatcherState()
	s.idleWatcherTick(state)
	s.idleWatcherTick(state)
	testutil.Equal(t, usagebudget.AccountHealth("").State, usagebudget.HealthSignedOut)
}
