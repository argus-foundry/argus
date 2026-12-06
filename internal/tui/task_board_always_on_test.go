package tui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/tui/keymap"
	"github.com/gdamore/tcell/v2"
)

// boardLayoutApp builds an App whose agent panels are laid out by hand, the
// way TestChecklistVisualSnapshots does, with an eligible task owning the board.
func boardLayoutApp(t *testing.T, eligible bool) *App {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	app := New(testDB(t), agent.NewRunner(nil), false)
	app.taskBoard.enabled = true
	app.taskBoard.owner = taskBoardSnapshot{taskID: "fixture", eligible: eligible}
	return app
}

func drawBoardLayout(t *testing.T, app *App, windowW, x, y, w, h int) tcell.SimulationScreen {
	t.Helper()
	sim := drawSim(t)
	sim.SetSize(windowW, y+h+2)
	app.root.SetRect(0, 0, windowW, y+h+2)
	app.agentPanels.SetRect(x, y, w, h)
	app.agentPanels.Draw(sim)
	return sim
}

func TestTaskBoardAlwaysPresentLayouts(t *testing.T) {
	t.Run("zoomed view is a board-only right column capped at 48", func(t *testing.T) {
		app := boardLayoutApp(t, true)
		app.setAgentZen()
		drawBoardLayout(t, app, 170, 0, 1, 170, 44)
		testutil.True(t, app.taskBoard.open)
		testutil.False(t, app.taskBoard.gitMoved)
		_, _, boardW, _ := app.taskBoard.panel.GetRect()
		testutil.Equal(t, boardW, 48)
		_, _, _, fileH := app.filePanel.GetRect()
		testutil.Equal(t, fileH, 0)
	})

	t.Run("split view gives Git and Workspace the top half and the board the bottom half", func(t *testing.T) {
		app := boardLayoutApp(t, true)
		app.clearAgentZen()
		sim := drawBoardLayout(t, app, 170, 28, 1, 142, 44)
		testutil.True(t, app.taskBoard.open)
		testutil.True(t, app.taskBoard.gitMoved)
		_, gitY, _, gitH := app.gitPanel.GetRect()
		_, fileY, _, fileH := app.filePanel.GetRect()
		_, boardY, boardW, boardH := app.taskBoard.panel.GetRect()
		testutil.Equal(t, gitY, 1)
		testutil.Equal(t, gitY+gitH, fileY)
		testutil.Equal(t, fileY+fileH, 1+44/2)
		testutil.Equal(t, boardY, 1+44/2)
		testutil.Equal(t, boardY+boardH, 1+44)
		testutil.True(t, fileH >= 2*gitH && fileH <= 2*gitH+1)
		testutil.Equal(t, boardW, 60)
		testutil.Contains(t, screenText(sim, 170, 46), "No open board items")
	})

	t.Run("persistent Tasks layout takes a quarter of the window", func(t *testing.T) {
		for _, tc := range []struct{ window, want int }{{240, 60}, {200, 50}, {150, 38}} {
			app := boardLayoutApp(t, true)
			app.tasksRailEnabled, app.tasksRailViewing = true, true
			app.setAgentZen()
			drawBoardLayout(t, app, tc.window, 34, 1, tc.window-34, 44)
			testutil.True(t, app.taskBoard.open)
			_, _, boardW, _ := app.taskBoard.panel.GetRect()
			testutil.Equal(t, boardW, tc.want)
		}
	})

	t.Run("rail without a board keeps the Git-only width", func(t *testing.T) {
		app := boardLayoutApp(t, false)
		app.tasksRailEnabled, app.tasksRailViewing = true, true
		app.clearAgentZen()
		drawBoardLayout(t, app, 240, 34, 1, 206, 44)
		testutil.False(t, app.taskBoard.open)
		testutil.False(t, app.taskBoard.gitMoved)
		_, _, _, boardH := app.taskBoard.panel.GetRect()
		testutil.Equal(t, boardH, 0)
	})

	t.Run("setting off hides the board for an eligible task", func(t *testing.T) {
		app := boardLayoutApp(t, true)
		app.taskBoard.enabled = false
		app.clearAgentZen()
		drawBoardLayout(t, app, 170, 28, 1, 142, 44)
		testutil.False(t, app.taskBoard.open)
	})

	t.Run("narrow terminal collapses the board and recovers", func(t *testing.T) {
		app := boardLayoutApp(t, true)
		app.clearAgentZen()
		drawBoardLayout(t, app, 70, 0, 1, 70, 44)
		testutil.False(t, app.taskBoard.open)
		drawBoardLayout(t, app, 170, 28, 1, 142, 44)
		testutil.True(t, app.taskBoard.open)
	})

	t.Run("first item keeps the width", func(t *testing.T) {
		app := boardLayoutApp(t, true)
		app.tasksRailEnabled, app.tasksRailViewing = true, true
		app.setAgentZen()
		drawBoardLayout(t, app, 240, 34, 1, 206, 44)
		before := app.taskBoard.width
		app.agentFocus = focusTerminal
		app.applyTaskBoard(taskBoardSnapshot{taskID: "fixture", roleID: 7, eligible: true, items: []*db.HeraBoardItem{{ID: 1, Kind: "fyi", Subject: "First"}}})
		drawBoardLayout(t, app, 240, 34, 1, 206, 44)
		testutil.Equal(t, app.taskBoard.width, before)
		testutil.Equal(t, app.agentFocus, focusTerminal)
	})
}

func TestTaskBoardEligibility(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d := testDB(t)
	plain := &model.Task{ID: "plain", Name: "Plain", Status: model.StatusInProgress}
	worker := &model.Task{ID: "worker", Name: "Worker", Status: model.StatusInProgress, Worktree: "/wt/worker"}
	testutil.NoError(t, d.Add(plain))
	testutil.NoError(t, d.Add(worker))
	orch, err := d.CreateHeraOrchestrator("team", "master")
	testutil.NoError(t, err)
	_, _, err = d.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{OrchestratorID: orch.ID, Name: "w", Kind: db.HeraKindWorker}, worker.ID, worker.Worktree)
	testutil.NoError(t, err)
	app := New(d, agent.NewRunner(nil), false)

	snapshot, err := app.readTaskBoard(plain.ID)
	testutil.NoError(t, err)
	testutil.True(t, snapshot.eligible)
	testutil.Equal(t, snapshot.roleID, int64(0))
	// Reading an empty board never creates storage.
	_, err = d.HeraTaskBoard(plain.ID)
	testutil.ErrorIs(t, err, db.ErrHeraNotFound)

	snapshot, err = app.readTaskBoard(worker.ID)
	testutil.NoError(t, err)
	testutil.False(t, snapshot.eligible)
}

// The first board post gives a plain task a solo orchestrator with a live
// coordinator binding. It must stay in the Tasks list with hide-Hera-managed on.
func TestTaskBoardOwnerStaysInTasksList(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d := testDB(t)
	plain := &model.Task{ID: "plain", Name: "Plain", Status: model.StatusInProgress, Project: "p"}
	testutil.NoError(t, d.Add(plain))
	_, err := d.EnsureHeraTaskBoard(plain.ID, func(int64) error { return nil })
	testutil.NoError(t, err)
	app := New(d, agent.NewRunner(nil), false)
	app.refreshTasks()
	app.tasklist.SetHideHeraManaged(true)
	testutil.True(t, slices.Contains(app.tasklist.VisibleTaskIDs(), plain.ID))
	testutil.False(t, app.readManagedTasks()[plain.ID])
}

func TestTaskBoardRemovedControlsAreIgnored(t *testing.T) {
	t.Run("config.toml keys", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.toml")
		testutil.NoError(t, os.WriteFile(path, []byte("[ui]\ntask_board_display = \"all\"\ntask_board = false\n\n[keybindings.agent]\ntask_board = \"ctrl+b\"\n"), 0o600))
		loader := config.NewFileLoader(path)
		cfg := loader.Apply(config.Config{})
		testutil.NoError(t, loader.Err())
		testutil.Equal(t, cfg.ConfigFileError, "")
		testutil.False(t, cfg.UI.TaskBoard)
	})
	t.Run("keybinding", func(t *testing.T) {
		km, warnings := keymap.Build(config.Keybindings{Agent: map[string]string{"task_board": "ctrl+b"}})
		testutil.Equal(t, len(warnings), 0)
		_, ok := km.BindingFor(keymap.CtxAgent, keymap.Action("agent.task_board"))
		testutil.False(t, ok)
	})
}

func TestSmoke_PlainTaskShowsEmptyBoard(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d := testDB(t)
	task := &model.Task{ID: "plain", Name: "Plain", Status: model.StatusComplete}
	testutil.NoError(t, d.Add(task))
	app := New(d, agent.NewRunner(nil), false)
	screen, stop := wireApp(t, app)
	defer stop()
	app.tapp.QueueUpdateDraw(func() {
		screen.SetSize(170, 46)
		app.onTaskSelect(task, false)
	})
	readUI(t, app.tapp, func() {
		testutil.True(t, app.taskBoard.open)
		testutil.Equal(t, app.agentFocus, focusTerminal)
		testutil.Contains(t, screenText(screen, 170, 46), "No open board items")
	})
	_, err := d.HeraTaskBoard(task.ID)
	testutil.ErrorIs(t, err, db.ErrHeraNotFound)
}
