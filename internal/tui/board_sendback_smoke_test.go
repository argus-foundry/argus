package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/tui/hera"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/gdamore/tcell/v2"
)

func TestSmoke_BoardSendBackNeedsReason(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d := testDB(t)
	oid := seedHeraOrch(t, d, "sendback")
	c := seedHeraBoundRole(t, d, oid, "coord", db.HeraKindCoordinator, "tc")
	store := boardtest.TakkForTUI(t, d, nil)
	blocking := true
	_, err := store.PostHeraBoardItemWithMetadata(c.ID, "action", "Grant access", "",
		db.HeraBoardMetadataPatch{Blocking: &blocking})
	testutil.NoError(t, err)

	app := New(d, agent.NewRunner(nil), false)
	primeTakkBoard(t, app, d)
	sim, stop := wireApp(t, app)
	defer stop()
	sim.SetSize(180, 52)
	readUI(t, app.tapp, func() {
		app.switchTab(widget.TabHera)
		app.heraPage.Refresh()
		testutil.True(t, app.heraPage.SelectOrch(oid))
		app.heraPage.Machine().SetRegion(hera.FocusAgent)
	})
	press := func(key tcell.Key, r rune) {
		t.Helper()
		sim.InjectKey(key, r, 0)
		syncUI(t, app.tapp)
	}
	mode := func() (m viewMode) {
		readUI(t, app.tapp, func() { m = app.mode })
		return m
	}
	press(tcell.KeyRune, 'S')
	testutil.Equal(t, mode(), modeHeraInput)
	press(tcell.KeyEnter, 0)
	testutil.Equal(t, mode(), modeHeraInput)
	items, err := store.ListHeraBoardItems(c.ID, false)
	testutil.NoError(t, err)
	testutil.Nil(t, items[0].SentBack)

	for _, r := range "no access" {
		press(tcell.KeyRune, r)
	}
	press(tcell.KeyEnter, 0)
	testutil.Equal(t, mode(), modeTaskList)
	deadline := time.Now().Add(5 * time.Second)
	for {
		items, err = store.ListHeraBoardItems(c.ID, false)
		testutil.NoError(t, err)
		if items[0].SentBack != nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	testutil.True(t, items[0].SentBack != nil)
	testutil.Equal(t, items[0].SentBack.Note, "no access")
	testutil.Equal(t, items[0].Resolved, false)
}

func TestSmoke_BoardSendBackFromTaskViewRestoresIt(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d := testDB(t)
	task := &model.Task{ID: "solo-back", Name: "solo-back", Status: model.StatusInProgress}
	testutil.NoError(t, d.Add(task))
	store := boardtest.TakkForTUI(t, d, nil)
	blocking := false
	_, err := store.PostHeraTaskBoardItem(task.ID, "action", "Grant access", "", db.HeraBoardMetadataPatch{Blocking: &blocking})
	testutil.NoError(t, err)
	session := &recordingWriteSession{fakeKickSession: &fakeKickSession{alive: true}}
	runner := &bounceTestRunner{Runner: agent.NewRunner(nil), sessions: map[string]agent.SessionHandle{task.ID: session}}
	app := New(d, runner, false)
	primeTakkBoard(t, app, d)
	screen, stop := wireApp(t, app)
	defer stop()
	defer app.startTakkBoardFeed()()
	app.tapp.QueueUpdateDraw(func() {
		screen.SetSize(150, 40)
		app.onTaskSelect(task, false)
		app.clearAgentZen()
	})
	waitForCond(t, app.tapp, "board panel shown", func() bool {
		w, h := screen.Size()
		return strings.Contains(screenText(screen, w, h), "⌘→ focus board")
	})
	app.tapp.QueueUpdateDraw(app.focusTaskBoard)
	var last string
	defer func() {
		if t.Failed() {
			t.Log("\n" + last)
		}
	}()
	waitForCond(t, app.tapp, "board item shown", func() bool {
		w, h := screen.Size()
		text := screenText(screen, w, h)
		last = text
		return strings.Contains(text, "S send back")
	})
	loops := func() (n uint64) {
		app.mu.Lock()
		defer app.mu.Unlock()
		return app.ptySyncLoopGen[task.ID]
	}
	before := loops()
	screen.InjectKey(tcell.KeyRune, 'S', 0)
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() {
		testutil.Equal(t, app.mode, modeHeraInput)
		testutil.True(t, app.isViewingTaskSession(task.ID))
	})
	screen.InjectKey(tcell.KeyEscape, 0, 0)
	syncUI(t, app.tapp)
	// The modal stops the sync loop, so closing it must start another.
	waitForCond(t, app.tapp, "task view and PTY sync restored", func() bool {
		page, _ := app.pages.GetFrontPage()
		return app.mode == modeAgent && page != "herainput" && loops() > before
	})
}
