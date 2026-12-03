package tui

import (
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/events"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/gdamore/tcell/v2"
)

func TestSmoke_StartTaskBoardTodo(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d := testDB(t)
	testutil.NoError(t, d.SetConfigValue("ui.task_board_display", "all"))
	task := &model.Task{ID: "solo", Name: "Solo", Status: model.StatusComplete}
	testutil.NoError(t, d.Add(task))
	todo, err := d.PostHeraTaskBoardItem(task.ID, "todo", "Follow up", "Context", db.HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	app := New(d, agent.NewRunner(nil), false)
	snapshot, err := app.readTaskBoard(task.ID)
	testutil.NoError(t, err)
	screen, stop := wireApp(t, app)
	defer stop()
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
	items, err := d.ListHeraBoardItems(todo.RoleID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 1)
	testutil.NotNil(t, items[0].StartedAt)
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
	item, err := d.PostHeraTaskBoardItem(task.ID, "decision", "Choose a path", "Context", db.HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	app := New(d, agent.NewRunner(nil), false)
	snapshot, err := app.readTaskBoard(task.ID)
	testutil.NoError(t, err)
	screen, stop := wireApp(t, app)
	defer stop()
	app.tapp.QueueUpdateDraw(func() {
		screen.SetSize(150, 40)
		app.onTaskSelect(task, false)
		app.applyTaskBoard(snapshot)
	})
	var role, focus int64
	app.tapp.QueueUpdateDraw(func() {
		testutil.True(t, app.taskBoard.open)
		testutil.True(t, app.agentZen)
		app.toggleAgentZen()
	})
	app.tapp.QueueUpdateDraw(func() {
		testutil.True(t, app.taskBoard.gitMoved)
		app.focusTaskBoard()
		app.heraPage.OnBoardDecide = func(r, f int64) { role, focus = r, f }
		app.openTaskBoardDecide()
		app.toggleTaskBoard()
	})
	app.tapp.QueueUpdateDraw(func() {
		testutil.False(t, app.taskBoard.open)
		testutil.Equal(t, app.agentFocus, focusTerminal)
		count, _ := app.boardAttentionChip()
		testutil.Equal(t, count, 1)
	})
	testutil.Equal(t, role, item.RoleID)
	testutil.Equal(t, focus, item.ID)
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
				display: tc.mode,
				owner:   taskBoardSnapshot{roleID: 1, eligible: true},
			}
			testutil.Equal(t, state.wantsRail(tc.zoom), tc.want)
			state.override = map[string]bool{"task": !tc.want}
			state.owner.taskID = "task"
			testutil.Equal(t, state.wantsRail(tc.zoom), !tc.want)
		})
	}
}

func TestTaskBoardAttention(t *testing.T) {
	items := []*db.HeraBoardItem{
		{Kind: "decision"}, {Kind: "fyi", Read: true}, {Kind: "action", Blocking: true},
		{Kind: "action", TriggerPending: true}, {Kind: "todo"},
	}
	testutil.Equal(t, taskBoardAttention(items), 3)
}
