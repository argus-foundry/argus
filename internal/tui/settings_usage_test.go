package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/tui/store"
	"github.com/argus-foundry/argus/internal/tui/widget"
)

func TestUsageLimitReading(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC)
	previous, next := now.Format(time.RFC3339), now.Add(time.Hour).Format(time.RFC3339)
	zone := time.FixedZone("TEST", -8*60*60)
	zero, depleted := 0.0, 100.0
	for _, tc := range []struct {
		name        string
		pct         *float64
		reset, want string
	}{
		{"zero", &zero, next, "0% used · resets Dec 01 13:00 TEST"},
		{"unknown reset", &depleted, "", "100% used · reset unavailable"},
		{"expired", &depleted, previous, "Unavailable"},
		{"missing", nil, next, "Unavailable"},
		{"malformed timestamp", &depleted, "unknown", "Unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Equal(t, usageLimitReading(tc.pct, tc.reset, now.In(zone)), tc.want)
		})
	}
}

type usageLimitTestRunner struct {
	*agent.Runner
	requests chan chan usageLimitResult
}

func (r *usageLimitTestRunner) ProviderUsage() (model.ProviderUsage, error) {
	reply := make(chan usageLimitResult, 1)
	r.requests <- reply
	select {
	case got := <-reply:
		return got.snapshot, got.err
	case <-time.After(uiTimeout):
		return model.ProviderUsage{}, errors.New("test did not release usage request")
	}
}

func TestSmoke_SettingsUsageLimits(t *testing.T) {
	runner := &usageLimitTestRunner{Runner: agent.NewRunner(nil), requests: make(chan chan usageLimitResult, 4)}
	app := New(testDB(t), runner, true)
	sim, stop := wireApp(t, app)
	defer stop()

	key := func(k tcell.Key, r rune) {
		sim.InjectKey(k, r, 0)
		syncUI(t, app.tapp)
	}
	readText := func() string {
		var text strings.Builder
		readUI(t, app.tapp, func() {
			cells, w, h := sim.GetContents()
			for y := range h {
				for x := range w {
					text.WriteString(string(cells[y*w+x].Runes))
				}
				text.WriteByte('\n')
			}
		})
		return text.String()
	}
	request := func() chan usageLimitResult {
		t.Helper()
		select {
		case reply := <-runner.requests:
			return reply
		case <-time.After(uiTimeout):
			t.Fatal("usage snapshot never requested")
			return nil
		}
	}
	awaitResultAndTick := func() {
		t.Helper()
		waitForCond(t, app.tapp, "a buffered usage result", func() bool {
			return len(app.usageLimits.pending) > 0
		})
		app.onTick()
	}

	key(tcell.KeyRune, '3')
	key(tcell.KeyLeft, 0)
	for range slices.Index(builtinCategories, catUsageLimits) {
		key(tcell.KeyDown, 0)
	}
	first := request()
	testutil.Contains(t, readText(), "Loading cached usage")
	// The request is still blocked. Keys must still be handled, and the
	// first response must not repopulate settings after leaving the category.
	key(tcell.KeyUp, 0)
	readUI(t, app.tapp, func() { testutil.Equal(t, app.settings.category, catAccounts) })
	key(tcell.KeyDown, 0)
	first <- usageLimitResult{snapshot: model.ProviderUsage{Codex: &model.CodexUsageWindow{WeeklyPct: 37}}}
	awaitResultAndTick()
	second := request()
	testutil.Contains(t, readText(), "Loading cached usage")
	reset := time.Now().Add(time.Hour).Truncate(time.Second)
	zero, expired, workWeek := 0.0, 99.0, 67.0
	second <- usageLimitResult{snapshot: model.ProviderUsage{
		Claude: []model.ClaudeUsageAccount{
			{Name: "default", Usage: &model.ClaudeUsageWindows{
				FiveHourPct: &zero, FiveHourResetsAt: reset.UTC().Format(time.RFC3339),
				WeeklyPct: &expired, WeeklyResetsAt: reset.Add(-2 * time.Hour).UTC().Format(time.RFC3339),
			}},
			{Name: "work", Label: "Work", Usage: &model.ClaudeUsageWindows{
				WeeklyPct: &workWeek, WeeklyResetsAt: reset.UTC().Format(time.RFC3339),
			}},
		},
		Codex: &model.CodexUsageWindow{WeeklyPct: 100},
	}}
	awaitResultAndTick()
	display := readText()
	testutil.Contains(t, display, "Claude Code · Five-hour · default")
	testutil.Contains(t, display, "0% used · resets "+reset.Local().Format("Jan 02 15:04 MST"))
	testutil.Contains(t, display, "Claude Code · Weekly · default")
	testutil.Contains(t, display, "Unavailable")
	testutil.Equal(t, strings.Contains(display, "99% used"), false)
	testutil.Contains(t, display, "1–3 of 5 · → then ↑/↓ to scroll")
	key(tcell.KeyRight, 0)
	for range 4 {
		key(tcell.KeyDown, 0)
	}
	display = readText()
	testutil.Contains(t, display, "3–5 of 5 · ↑/↓ to scroll")
	testutil.Contains(t, display, "Claude Code · Weekly · Work (work)")
	testutil.Contains(t, display, "67% used")
	testutil.Contains(t, display, "Codex · Weekly · default")
	testutil.Contains(t, display, "100% used · reset unavailable")

	// A normal tick before the deadline doesn't fetch again.
	app.onTick()
	readUI(t, app.tapp, func() { testutil.Nil(t, app.usageLimits.pending) })

	// Force the existing periodic tick to hit the refresh deadline without
	// sleeping for the production interval.
	readUI(t, app.tapp, func() { app.usageLimits.next = time.Time{} })
	app.onTick()
	request() <- usageLimitResult{snapshot: model.ProviderUsage{Codex: &model.CodexUsageWindow{WeeklyPct: 22}}}
	awaitResultAndTick()
	testutil.Contains(t, readText(), "22% used · reset unavailable")

	// A failed refresh clears the old readings.
	readUI(t, app.tapp, func() { app.usageLimits.next = time.Time{} })
	app.onTick()
	request() <- usageLimitResult{err: errors.New("unsupported RPC")}
	awaitResultAndTick()
	display = readText()
	testutil.Contains(t, display, "Cached usage unavailable")
	testutil.Equal(t, strings.Contains(display, "22% used"), false)
}

type usageLimitTestStore struct {
	store.Store
}

func (usageLimitTestStore) ProviderUsage(ctx context.Context) (model.ProviderUsage, error) {
	if _, ok := ctx.Deadline(); !ok {
		return model.ProviderUsage{}, errors.New("missing usage request deadline")
	}
	return model.ProviderUsage{Codex: &model.CodexUsageWindow{WeeklyPct: 42}}, nil
}

func TestUsageLimitsSource(t *testing.T) {
	t.Run("remote", func(t *testing.T) {
		app := &App{db: usageLimitTestStore{}}
		got, err := app.usageLimitSource()()
		testutil.NoError(t, err)
		testutil.Equal(t, got.Codex.WeeklyPct, 42.0)
	})
	t.Run("in-process", func(t *testing.T) {
		app := New(testDB(t), agent.NewRunner(nil), false)
		app.switchTab(widget.TabSettings)
		app.settings.setCategory(catUsageLimits)
		testutil.Equal(t, app.settings.usageNotice, usageLimitsUnavailable)
		testutil.Nil(t, app.usageLimits.pending)
	})
}
