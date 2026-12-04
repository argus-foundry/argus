package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/board/boardtest"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/tui/hera"
	"github.com/argus-foundry/argus/internal/tui/keymap"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/gdamore/tcell/v2"
)

func TestSmoke_BoardTaskEvidenceRefreshesFromAnotherConnection(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "argus-data.sql")
	reader, err := db.Open(path)
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, reader.Close()) })
	writer, err := db.Open(path)
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, writer.Close()) })
	oid := seedHeraOrch(t, writer, "evidence")
	coord := seedHeraBoundRole(t, writer, oid, "coord", db.HeraKindCoordinator, "tc")
	const pr = "https://github.com/owner/repo/pull/13"

	store := boardtest.TakkForTUI(t, writer, nil)
	item, err := store.PostHeraBoardItemWithMetadata(coord.ID, db.HeraBoardKindTask, "Ship the pilot", "Pilot scope", db.HeraBoardMetadataPatch{
		Task: &db.HeraBoardTaskPatch{State: new(db.HeraBoardTaskReadyToRelease), PRURL: db.HeraBoardTaskField[string]{Set: true, Value: new(pr)}},
	})
	testutil.NoError(t, err)
	app := New(reader, agent.NewRunner(nil), false)
	primeTakkBoard(t, app, reader)
	sim, stop := wireApp(t, app)
	defer stop()
	defer app.startTakkBoardFeed()()
	sim.SetSize(180, 52)
	readUI(t, app.tapp, func() {
		app.enableAsyncHeraRefresh()
		app.switchTab(widget.TabHera)
		testutil.True(t, app.heraPage.SelectOrch(oid))
		app.heraPage.Machine().SetRegion(hera.FocusAgent)
	})
	sim.InjectKey(tcell.KeyRune, 'p', 0)
	syncUI(t, app.tapp)
	snapshot := func() string {
		var contents string
		readUI(t, app.tapp, func() { contents = screenText(sim, 180, 52) })
		return contents
	}
	testutil.Contains(t, snapshot(), "[In progress]")
	changed, err := store.UpdateHeraBoardTaskEvidence(item, db.HeraBoardTaskObservation{PR: &db.HeraBoardTaskPRObservation{
		URL: pr, State: "open", HeadSHA: "board-live-head", CIState: "passing", ObservedAt: time.Now(), Available: true,
	}})
	testutil.NoError(t, err)
	testutil.True(t, changed)
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(snapshot(), "[Ready to release]") && time.Now().Before(deadline) {
		readUI(t, app.tapp, app.heraPage.ScheduleRefresh)
		time.Sleep(10 * time.Millisecond)
	}
	testutil.Contains(t, snapshot(), "[Ready to release]")
	testutil.Contains(t, snapshot(), "CI passing")
}

func TestSmoke_BoardTasksHistoryAndAttention(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d := testDB(t)
	oid := seedHeraOrch(t, d, "tasks")
	c := seedHeraBoundRole(t, d, oid, "coord", db.HeraKindCoordinator, "tc")
	store := boardtest.TakkForTUI(t, d, nil)
	post := func(state, subject, body string, blocker *db.HeraBoardTaskBlocker) *db.HeraBoardItem {
		t.Helper()

		item, err := store.PostHeraBoardItemWithMetadata(c.ID, db.HeraBoardKindTask, subject, body, db.HeraBoardMetadataPatch{
			Task: &db.HeraBoardTaskPatch{State: &state, Blocker: db.HeraBoardTaskField[db.HeraBoardTaskBlocker]{Set: blocker != nil, Value: blocker}},
		})
		testutil.NoError(t, err)
		return item
	}
	open := post(db.HeraBoardTaskBlocked, "Roll out", "Release checklist", &db.HeraBoardTaskBlocker{Kind: "aaron", Detail: "Approve the pilot account rollout"})
	finished := post(db.HeraBoardTaskPending, "Older story", "Original scope", nil)
	testutil.NoError(t, store.ResolveHeraBoardWorkItem(c.ID, finished.ID, "dropped", "Transferred to the platform team"))
	app := New(d, agent.NewRunner(nil), false)
	primeTakkBoard(t, app, d)
	sim, stop := wireApp(t, app)
	defer stop()
	defer app.startTakkBoardFeed()()
	sim.SetSize(180, 52)
	keys, warnings := keymap.Build(config.Keybindings{HeraBoard: map[string]string{"show_finished": "V"}})
	testutil.Equal(t, len(warnings), 0)
	var read, dismissed, deferred int
	var browserRole, browserItem int64
	readUI(t, app.tapp, func() {
		app.switchTab(widget.TabHera)
		p := app.heraPage
		p.Refresh()
		testutil.True(t, p.SelectOrch(oid))
		testutil.Equal(t, p.Rail().NeedsInputCount(), 0)
		p.Machine().SetRegion(hera.FocusAgent)
		app.keymap = keys
		p.OnBoardRead = func(int64, int64, time.Time) { read++ }
		p.OnBoardDismiss = func(int64, int64) { dismissed++ }
		p.OnBoardDefer = func(*db.HeraBoardItem, bool) { deferred++ }
		p.OnBoardDecide = func(role, item int64) { browserRole, browserItem = role, item }
	})
	press := func(key tcell.Key, r rune) {
		t.Helper()
		sim.InjectKey(key, r, 0)
		syncUI(t, app.tapp)
	}
	screen := func() string {
		t.Helper()
		var contents string
		readUI(t, app.tapp, func() {
			w, h := sim.Size()
			contents = screenText(sim, w, h)
		})
		return contents
	}
	tabCount := func(contents string) string {
		withoutPillCaps := strings.NewReplacer("\ue0b6", " ", "\ue0b4", " ").Replace(contents)
		return strings.Join(strings.Fields(withoutPillCaps), " ")
	}
	press(tcell.KeyRune, 'p')
	testutil.Contains(t, tabCount(screen()), "Tasks 1")
	testutil.Contains(t, screen(), "Blocked / Aaron")
	testutil.Contains(t, screen(), "V show finished")
	testutil.False(t, strings.Contains(screen(), "Older story"))
	readUI(t, app.tapp, func() {
		registry := app.heraBoardActionRegistry()
		testutil.True(t, registry[keymap.ActBoardDismiss] == nil)
		testutil.True(t, registry[keymap.ActBoardDefer] == nil)
		var shownKey string
		for _, action := range app.paletteApplicableActions() {
			if action.Label == keys.ActionLabel(keymap.ActBoardShowFinished) {
				shownKey = action.Key
			}
		}
		testutil.Equal(t, shownKey, "V")
	})
	press(tcell.KeyEnter, 0)
	testutil.Contains(t, screen(), "Release checklist")
	testutil.Contains(t, screen(), "Approve the pilot account rollout")
	for _, r := range []rune{'x', 'd', 'D', 'F', 'o'} {
		press(tcell.KeyRune, r)
	}
	testutil.False(t, strings.Contains(screen(), "Older story"))
	readUI(t, app.tapp, func() {
		testutil.Equal(t, read+dismissed+deferred, 0)
		testutil.Equal(t, browserRole, c.ID)
		testutil.Equal(t, browserItem, open.ID)
	})
	press(tcell.KeyRune, 'V')
	press(tcell.KeyDown, 0)
	press(tcell.KeyEnter, 0)
	testutil.Contains(t, tabCount(screen()), "Tasks 1")
	testutil.Contains(t, screen(), "Finished")
	testutil.Contains(t, screen(), "Dropped")
	testutil.Contains(t, screen(), "Transferred to the platform team")
	press(tcell.KeyRune, 'o')
	readUI(t, app.tapp, func() { testutil.Equal(t, browserItem, finished.ID) })
	press(tcell.KeyCtrlK, 0)
	for _, r := range "finished items" {
		sim.InjectKey(tcell.KeyRune, r, 0)
	}
	press(tcell.KeyEnter, 0) // Toggle via the palette and its active binding.
	testutil.False(t, strings.Contains(screen(), "Transferred to the platform team"))
	press(tcell.KeyEnter, 0)
	testutil.Contains(t, screen(), "Release checklist")

	sim.SetSize(104, 42)
	press(tcell.KeyRune, 'F')
	narrow := screen()
	testutil.True(t, strings.Contains(tabCount(narrow), "Tk 1") || strings.Contains(tabCount(narrow), "Tasks 1"))
	testutil.Contains(t, narrow, "Roll out")
	sim.SetSize(180, 52)

	// A separately posted human-facing item becomes the target, even when
	// the current board selection is an expanded Task.
	fyi, err := store.PostHeraBoardItem(c.ID, "fyi", "Release announcement", "Human attention")
	testutil.NoError(t, err)
	waitForCond(t, app.tapp, "FYI appears in the board snapshot", func() bool { return app.heraPage.Rail().NeedsInputCount() == 1 })
	press(tcell.KeyCtrlG, 0)
	testutil.Contains(t, screen(), "Release announcement")
	testutil.Contains(t, screen(), "V show finished")
	testutil.False(t, strings.Contains(screen(), "Release checklist"))
	readUI(t, app.tapp, func() {
		testutil.True(t, app.heraBoardActionRegistry()[keymap.ActBoardShowFinished] != nil)
		testutil.Equal(t, read, 0)
	})
	press(tcell.KeyEnter, 0)
	press(tcell.KeyRune, 'o')
	rows, err := store.ListHeraBoardItems(c.ID, true)
	testutil.NoError(t, err)
	testutil.Equal(t, len(rows), 3)
	readUI(t, app.tapp, func() {
		testutil.Equal(t, read, 1)
		testutil.Equal(t, browserItem, fyi.ID)
	})
}
