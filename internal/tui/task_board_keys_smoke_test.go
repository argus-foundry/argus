package tui

import (
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/gdamore/tcell/v2"
)

func TestSmoke_TaskBoardDismissAndHints(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d := testDB(t)
	task := &model.Task{ID: "solo-stuck", Name: "solo-stuck", Status: model.StatusInProgress}
	testutil.NoError(t, d.Add(task))
	store := boardtest.TakkForTUI(t, d, nil)
	item, err := store.PostHeraTaskBoardItem(task.ID, "fyi", "Heads up", "Body", db.HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	session := &recordingWriteSession{fakeKickSession: &fakeKickSession{alive: true}}
	runner := &bounceTestRunner{Runner: agent.NewRunner(nil), sessions: map[string]agent.SessionHandle{task.ID: session}}
	app := New(d, runner, false)
	primeTakkBoard(t, app, d)
	screen, stop := wireApp(t, app)
	defer stop()
	defer app.startTakkBoardFeed()()
	frame := func() string {
		w, h := screen.Size()
		return screenText(screen, w, h)
	}
	app.tapp.QueueUpdateDraw(func() {
		screen.SetSize(150, 40)
		app.onTaskSelect(task, false)
		app.clearAgentZen()
	})
	waitForCond(t, app.tapp, "unfocused board says how to focus it", func() bool {
		return strings.Contains(frame(), "Heads up") && strings.Contains(frame(), "⌘→ focus board")
	})
	app.tapp.QueueUpdateDraw(app.focusTaskBoard)
	// The 38-column rail cannot hold these on one row.
	waitForCond(t, app.tapp, "all item keys visible", func() bool {
		text := frame()
		for _, hint := range []string{"x clear", "r reply", "d defer", "D deferred", "c copy", "j/k move", "⏎ expand", "F show finished", "o decide", "esc terminal"} {
			if !strings.Contains(text, hint) {
				return false
			}
		}
		return true
	})
	t.Log("\n" + frame())
	screen.InjectKey(tcell.KeyRune, 'r', 0)
	waitForCond(t, app.tapp, "reply composed in the agent", func() bool {
		return app.agentFocus == focusTerminal && len(session.writes) == 1
	})
	readUI(t, app.tapp, func() {
		testutil.Contains(t, string(session.writes[0]), "Re: Heads up (#")
		session.writes = nil
		app.focusTaskBoard()
	})
	screen.InjectKey(tcell.KeyRune, 'x', 0)
	waitForCond(t, app.tapp, "dismissed FYI leaves the panel", func() bool {
		return strings.Contains(frame(), "No open board items")
	})
	items, err := store.ListHeraBoardItems(item.RoleID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 0)
	readUI(t, app.tapp, func() { testutil.Equal(t, len(session.writes), 0) })
}
