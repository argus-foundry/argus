package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/events"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/gdamore/tcell/v2"
)

func TestSmoke_TaskBoardSetting(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "settings.db")
	d, err := db.Open(path)
	testutil.NoError(t, err)
	defer func() { testutil.NoError(t, d.Close()) }()
	testutil.True(t, d.Config().UI.TaskBoard)
	testutil.NoError(t, d.SetConfigValue("ui.task_board_display", "all"))
	task := &model.Task{ID: "solo", Name: "Solo", Status: model.StatusComplete}
	testutil.NoError(t, d.Add(task))

	store := boardtest.TakkForTUI(t, d, nil)
	_, err = store.PostHeraTaskBoardItem(task.ID, "decision", "Choose a path", "Context", db.HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	app := New(d, agent.NewRunner(nil), false)
	primeTakkBoard(t, app, d)
	snapshot, err := app.readTaskBoard(task.ID)
	testutil.NoError(t, err)
	sim, stop := wireApp(t, app)
	defer stop()
	defer app.startTakkBoardFeed()()
	app.tapp.QueueUpdateDraw(func() {
		sim.SetSize(150, 40)
		app.settings.Refresh()
		app.onTaskSelect(task, false)
		app.applyTaskBoard(snapshot)
	})
	for _, tc := range []struct {
		name string
		key  tcell.Key
		want bool
	}{
		{"disable", tcell.KeyEnter, false},
		{"enable", tcell.KeyRight, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app.tapp.QueueUpdateDraw(func() {
				testutil.Equal(t, app.taskBoard.open, !tc.want)
				if app.taskBoard.open {
					app.focusTaskBoard()
				}
				selectRowInCategory(t, app.settings, catAppearance, srTaskBoard, "")
				app.settings.setFocus(focusPane)
				testutil.True(t, app.settings.HandleKey(tcell.NewEventKey(tc.key, 0, 0)))
			})
			app.tapp.QueueUpdateDraw(func() {
				testutil.Equal(t, app.taskBoard.open, tc.want)
				testutil.Equal(t, app.agentFocus, focusTerminal)
				testutil.True(t, app.heraPage.BoardInFocus)
			})
			reopened, openErr := db.Open(path)
			testutil.NoError(t, openErr)
			defer func() { testutil.NoError(t, reopened.Close()) }()
			testutil.Equal(t, reopened.Config().UI.TaskBoard, tc.want)
			settings := NewSettingsView(reopened)
			settings.Refresh()
			selectRowInCategory(t, settings, catAppearance, srTaskBoard, "")
			settings.SetRect(0, 0, 100, 30)
			rendered := drawSim(t)
			rendered.SetSize(100, 30)
			settings.Draw(rendered)
			label := "Task board: Off"
			if tc.want {
				label = "Task board: On"
			}
			grid := screenText(rendered, 100, 30)
			testutil.Contains(t, grid, label)
			for _, row := range strings.Split(grid, "\n") {
				if strings.Contains(row, label) {
					t.Log(strings.TrimRight(row, " "))
				}
			}
		})
	}
}

func TestSmoke_StartTaskBoardTodo(t *testing.T) {
	smokeStartTaskBoardTodo(t)
}

func smokeStartTaskBoardTodo(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d := testDB(t)
	store := boardtest.TakkForTUI(t, d, nil)
	testutil.NoError(t, d.SetConfigValue("ui.task_board_display", "all"))
	task := &model.Task{ID: "solo", Name: "Solo", Status: model.StatusComplete}
	testutil.NoError(t, d.Add(task))
	todo, err := store.PostHeraTaskBoardItem(task.ID, "todo", "Follow up", "Context", db.HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	app := New(d, agent.NewRunner(nil), false)
	screen, stop := wireApp(t, app)
	defer stop()
	stopFeed := app.startTakkBoardFeed()
	defer stopFeed()
	waitForCond(t, app.tapp, "task board snapshot", func() bool { return app.takkBoard.snapshot.Load() != nil })
	snapshot, err := app.readTaskBoard(task.ID)
	testutil.NoError(t, err)
	app.tapp.QueueUpdateDraw(func() {
		screen.SetSize(150, 40)
		app.onTaskSelect(task, false)
		app.applyTaskBoard(snapshot)
	})
	app.tapp.QueueUpdateDraw(func() {
		testutil.True(t, app.taskBoard.open)
		app.focusTaskBoard()
	})
	completed := make(chan int64, 1)
	previous := events.SetSink(boardCompletionSink{completed: completed, operation: "updated"})
	defer events.SetSink(previous)
	app.tapp.QueueEvent(tcell.NewEventKey(tcell.KeyRune, 's', 0))
	select {
	case id := <-completed:
		testutil.Equal(t, id, todo.ID)
	case <-time.After(uiTimeout):
		t.Fatal("start key did not approve the task todo")
	}
	items, err := store.ListHeraBoardItems(todo.RoleID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 1)
	testutil.NotNil(t, items[0].StartedAt)
	boardtest.Drain(t, store)
	mail, err := d.HeraInbox(todo.RoleID)
	testutil.NoError(t, err)
	testutil.Equal(t, len(mail), 1)
	testutil.Contains(t, mail[0].Tldr, "Aaron said start todo")
}

func TestSmoke_TaskBoardRail(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d := testDB(t)
	testutil.NoError(t, d.SetConfigValue("ui.tasks_rail", "true"))
	testutil.NoError(t, d.SetConfigValue("ui.task_board_display", "all"))
	task := &model.Task{ID: "solo", Name: "Solo", Status: model.StatusComplete}
	testutil.NoError(t, d.Add(task))

	store := boardtest.TakkForTUI(t, d, nil)
	item, err := store.PostHeraTaskBoardItem(task.ID, "decision", "Choose a path", "Context", db.HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	session := &recordingWriteSession{fakeKickSession: &fakeKickSession{alive: true}}
	runner := &bounceTestRunner{Runner: agent.NewRunner(nil), sessions: map[string]agent.SessionHandle{task.ID: session}}
	app := New(d, runner, false)
	primeTakkBoard(t, app, d)
	snapshot, err := app.readTaskBoard(task.ID)
	testutil.NoError(t, err)
	screen, stop := wireApp(t, app)
	defer stop()
	defer app.startTakkBoardFeed()()
	app.tapp.QueueUpdateDraw(func() {
		screen.SetSize(150, 40)
		app.onTaskSelect(task, false)
		app.applyTaskBoard(snapshot)
	})
	var role, focus int64
	app.tapp.QueueUpdateDraw(func() {
		app.heraPage.OnBoardDecide = func(r, f int64) { role, focus = r, f }
		testutil.True(t, app.taskBoard.open)
		testutil.True(t, app.agentZen)
		app.toggleAgentZen()
	})
	screen.InjectKey(tcell.KeyRune, 'o', 0)
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() {
		testutil.Equal(t, role, int64(0))
		testutil.DeepEqual(t, session.writes, [][]byte{[]byte("o")})
	})
	app.tapp.QueueUpdateDraw(func() {
		testutil.True(t, app.taskBoard.gitMoved)
		app.focusTaskBoard()
	})
	readUI(t, app.tapp, func() {
		w, h := screen.Size()
		grid := screenText(screen, w, h)
		testutil.Contains(t, grid, "o decide")
		for _, row := range strings.Split(grid, "\n") {
			if _, footer, ok := strings.Cut(row, "│o decide"); ok {
				t.Log("│o decide" + strings.TrimRight(footer, " "))
			}
		}
	})
	screen.InjectKey(tcell.KeyCtrlK, 0, 0)
	screen.InjectKey(tcell.KeyRune, 'o', 0)
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() {
		testutil.Equal(t, role, int64(0))
		testutil.Equal(t, string(app.commandPaletteModal.query), "o")
	})
	screen.InjectKey(tcell.KeyEscape, 0, 0)
	screen.InjectKey(tcell.KeyRune, 'o', 0)
	syncUI(t, app.tapp)
	app.tapp.QueueUpdateDraw(func() {
		testutil.Equal(t, role, item.RoleID)
		testutil.Equal(t, focus, item.ID)
		testutil.Equal(t, len(session.writes), 1)
		app.toggleTaskBoard()
	})
	app.tapp.QueueUpdateDraw(func() {
		testutil.False(t, app.taskBoard.open)
		testutil.Equal(t, app.agentFocus, focusTerminal)
	})
	readUI(t, app.tapp, func() {
		w, h := screen.Size()
		testutil.False(t, strings.Contains(screenText(screen, w, h), "◆ board"))
	})
}

func TestTaskBoardDisplay(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode string
		zoom bool
		want bool
	}{
		{"default expanded", "", false, true},
		{"default focus", "", true, false},
		{"on demand", "on-demand", false, false},
		{"both layouts", "all", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := taskBoardState{
				enabled: true,
				display: tc.mode,
				owner:   taskBoardSnapshot{roleID: 1, eligible: true},
			}
			testutil.Equal(t, state.wantsRail(tc.zoom), tc.want)
			state.override = map[string]bool{"task": !tc.want}
			state.owner.taskID = "task"
			testutil.Equal(t, state.wantsRail(tc.zoom), !tc.want)
			state.enabled = false
			testutil.False(t, state.wantsRail(tc.zoom))
		})
	}
}
