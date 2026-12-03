package tui

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/transcriptstate"
	"github.com/gdamore/tcell/v2"
)

func TestBoardAnimationStopsWhenHiddenOrBlurred(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var animation boardAnimation
		var wakes, paints int
		wake := func() { wakes++ }
		paint := func() { paints++ }
		waitFrame := func() {
			time.Sleep(boardFrameInterval)
			synctest.Wait()
		}

		animation.setVisible(true, wake)
		waitFrame()
		testutil.Equal(t, wakes, 1)
		animation.frame(paint, wake)
		testutil.Equal(t, paints, 1)

		animation.setVisible(false, wake)
		waitFrame()
		testutil.Nil(t, animation.timer)
		testutil.Equal(t, wakes, 1)

		animation.setVisible(true, wake)
		waitFrame()
		testutil.Equal(t, wakes, 2)
		animation.setFocused(false, wake)
		animation.frame(paint, wake)
		testutil.Equal(t, paints, 1)
		waitFrame()
		testutil.Nil(t, animation.timer)
		testutil.Equal(t, wakes, 2)

		animation.setFocused(true, wake)
		waitFrame()
		testutil.Equal(t, wakes, 3)
		animation.frame(paint, wake)
		testutil.Equal(t, paints, 2)
		animation.stop()
		waitFrame()
		testutil.Nil(t, animation.timer)
		testutil.Equal(t, wakes, 3)
	})
}

func TestSmoke_ChecklistTickerStops(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	app := New(testDB(t), agent.NewRunner(nil), false)
	tapp, screen, wrapped := simApp(t)
	app.tapp, app.screen = tapp, wrapped
	screen.SetSize(170, 46)
	tapp.SetRoot(app.root, true)
	tapp.SetAfterDrawFunc(app.afterDraw)
	app.setAgentChecklist(true)
	app.clearAgentZen()
	app.resetTaskChecklist("fixture")
	app.applyTaskChecklist("fixture", []transcriptstate.Step{{Title: "Working", Status: transcriptstate.Current}})
	app.pages.SwitchToPage("agent")
	app.startOutputRepaint()
	stop := runApp(t, tapp)
	defer func() {
		app.stopLoops()
		<-app.repaint.stopped
		stop()
	}()
	armed := func() bool {
		app.boardAnimation.mu.Lock()
		defer app.boardAnimation.mu.Unlock()
		return app.boardAnimation.timer != nil
	}
	waitForCond(t, tapp, "visible checklist timer", armed)
	testutil.NoError(t, screen.PostEvent(tcell.NewEventFocus(false)))
	waitForCond(t, tapp, "checklist timer stopped on blur", func() bool { return !armed() })
	testutil.NoError(t, screen.PostEvent(tcell.NewEventFocus(true)))
	waitForCond(t, tapp, "checklist timer resumed on focus", armed)
	tapp.QueueUpdateDraw(func() { app.applyTaskChecklist("fixture", nil) })
	testutil.False(t, armed())
}

func TestSmoke_BoardAnimationFollowsTerminalFocusAndPages(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	app := New(testDB(t), agent.NewRunner(nil), false)
	tapp, screen, wrapped := simApp(t)
	app.tapp, app.screen = tapp, wrapped
	screen.SetSize(170, 46)
	tapp.SetRoot(app.root, true)
	tapp.SetAfterDrawFunc(app.afterDraw)
	app.taskBoard.owner = taskBoardSnapshot{taskID: "fixture", eligible: true}
	app.taskBoard.display = "all"
	app.taskBoard.defaultOpen = true
	app.taskBoard.panel.SetItems([]*db.HeraBoardItem{{ID: 1, Kind: "fyi", Subject: "Visible card"}})
	app.pages.SwitchToPage("agent")
	app.startOutputRepaint()
	stop := runApp(t, tapp)
	defer func() {
		app.stopLoops()
		<-app.repaint.stopped
		stop()
	}()
	armed := func() bool {
		app.boardAnimation.mu.Lock()
		defer app.boardAnimation.mu.Unlock()
		return app.boardAnimation.timer != nil
	}
	waitForCond(t, tapp, "visible board timer", armed)

	testutil.NoError(t, screen.PostEvent(tcell.NewEventFocus(false)))
	syncUI(t, tapp)
	testutil.False(t, armed())
	testutil.NoError(t, screen.PostEvent(tcell.NewEventFocus(true)))
	syncUI(t, tapp)
	testutil.True(t, armed())
	tapp.QueueUpdateDraw(func() { app.pages.SwitchToPage("settings") })
	testutil.False(t, armed())
	tapp.QueueUpdateDraw(func() { app.pages.SwitchToPage("agent") })
	testutil.True(t, armed())
}
