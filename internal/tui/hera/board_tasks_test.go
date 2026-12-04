package hera

import (
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/app/agentview"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/tui/keymap"
	"github.com/gdamore/tcell/v2"
)

func TestSoloBoardTasksTab(t *testing.T) {
	panel := NewTaskBoard()
	panel.Keys = keymap.DefaultKeymap
	pending := &db.HeraBoardItem{ID: 2, Kind: "task", Subject: "Pending task", Task: &db.HeraBoardTask{EffectiveState: db.HeraBoardTaskPending}}
	ready := &db.HeraBoardItem{ID: 3, Kind: "task", Subject: "Ready task", Task: &db.HeraBoardTask{EffectiveState: db.HeraBoardTaskReadyToRelease}}
	done := &db.HeraBoardItem{ID: 4, Kind: "task", Subject: "Finished task", Resolved: true, Task: &db.HeraBoardTask{EffectiveState: db.HeraBoardTaskDone}}
	decision := &db.HeraBoardItem{ID: 1, Kind: "decision", Subject: "Choose"}
	deferred := &db.HeraBoardItem{ID: 5, Kind: "decision", Subject: "Later choice", DeferredAt: new(time.Time)}
	panel.SetItems([]*db.HeraBoardItem{done, pending, decision, ready, deferred})
	testutil.Equal(t, panel.Selected(), decision)
	ids := func() []int64 {
		var result []int64
		for _, item := range panel.view.items {
			result = append(result, item.ID)
		}
		return result
	}
	showDeferred := tcell.NewEventKey(tcell.KeyRune, 'D', 0)
	testutil.DeepEqual(t, ids(), []int64{decision.ID})
	panel.HandleKey(showDeferred)
	testutil.DeepEqual(t, ids(), []int64{decision.ID, deferred.ID})
	panel.HandleKey(showDeferred)
	for range boardTasksTab {
		panel.HandleKey(tcell.NewEventKey(tcell.KeyRight, 0, 0))
	}
	testutil.DeepEqual(t, ids(), []int64{ready.ID, pending.ID})
	testutil.Equal(t, panel.view.counts(), [5]int{1, 0, 0, 0, 2})

	screen := tcell.NewSimulationScreen("")
	testutil.NoError(t, screen.Init())
	t.Cleanup(screen.Fini)
	for _, tc := range []struct {
		width int
		label string
	}{{80, "Tasks"}, {38, "Tk"}} {
		t.Run(tc.label, func(t *testing.T) {
			screen.Clear()
			panel.view.drawTabs(screen, 0, 0, tc.width)
			testutil.Contains(t, boardTabRow(screen, 0, 0, tc.width), tc.label)
		})
	}

	finished := tcell.NewEventKey(tcell.KeyRune, 'F', 0)
	panel.HandleKey(finished)
	testutil.DeepEqual(t, ids(), []int64{ready.ID, pending.ID, done.ID})
	panel.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	panel.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	panel.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
	testutil.Equal(t, panel.view.expandedID, done.ID)
	panel.HandleKey(finished)
	testutil.Equal(t, panel.Selected(), ready)
	testutil.Equal(t, panel.view.expandedID, int64(0))
}

func TestBoardTaskOrder(t *testing.T) {
	item := func(id int64, state string) *db.HeraBoardItem {
		return &db.HeraBoardItem{ID: id, Kind: db.HeraBoardKindTask, Task: &db.HeraBoardTask{State: state, EffectiveState: state}}
	}
	resolvedAt := time.Now()
	older := item(1, db.HeraBoardTaskDone)
	older.Resolved, older.UpdatedAt = true, resolvedAt.Add(-time.Hour)
	done := item(7, db.HeraBoardTaskDone)
	done.Resolved, done.UpdatedAt = true, resolvedAt
	dropped := item(6, db.HeraBoardTaskPending)
	dropped.Resolved, dropped.UpdatedAt, dropped.ResolutionChoice = true, resolvedAt, "dropped"
	// Authored ready, projected in progress.
	limited := item(2, db.HeraBoardTaskReadyToRelease)
	limited.Task.EffectiveState = db.HeraBoardTaskInProgress
	o := tabOrch(1, []*db.HeraBoardItem{
		dropped, item(3, db.HeraBoardTaskPending), older, item(4, db.HeraBoardTaskDeferred),
		item(8, db.HeraBoardTaskReadyToRelease), done, item(9, db.HeraBoardTaskBlocked),
		item(5, db.HeraBoardTaskInProgress), limited,
	})
	p := NewHeraPage(nil)
	p.updateBoard(o)
	ids := func() []int64 {
		var result []int64
		for _, i := range p.board.items {
			result = append(result, i.ID)
		}
		return result
	}
	testutil.DeepEqual(t, ids(), []int64{8, 2, 5, 9, 3, 4})
	testutil.Equal(t, p.board.counts()[boardTasksTab], 6)
	p.handleBoardKey(tcell.NewEventKey(tcell.KeyRune, 'F', 0), nil)
	testutil.DeepEqual(t, ids(), []int64{8, 2, 5, 9, 3, 4, 6, 7, 1})
	testutil.Equal(t, p.board.counts()[boardTasksTab], 6)
}

func TestBoardTaskEvidence(t *testing.T) {
	observed := time.Now()
	e := db.HeraBoardTaskEvidence{
		PRURL: "https://github.com/argus-foundry/argus/pull/1", PRState: "open", PRAvailable: true,
		CIState: "none", PRHeadSHA: "abcdef", Fresh: true, ObservedAt: &observed,
		WorkAvailability: "available", NodeStatus: "materialized", RoleStatus: "working",
		NoCIOverrideActive: true,
	}
	task := &db.HeraBoardTask{
		State: db.HeraBoardTaskReadyToRelease, EffectiveState: db.HeraBoardTaskReadyToRelease,
		Evidence: e, AllowNoCI: true, WorkLink: &db.HeraBoardTaskWorkLink{ID: 3, Kind: db.HeraBoardTaskLinkPlanNode},
	}
	item := &db.HeraBoardItem{ID: 1, Kind: db.HeraBoardKindTask, Subject: "Ship", Task: task}
	compact := taskRowLines(item, "▸", 100, false, false)[0].text
	testutil.Contains(t, compact, "No CI override")
	testutil.Contains(t, taskRowLines(item, "▸", 54, false, false)[0].text, "No CI override")
	details := strings.Join(taskDetailLines(item), "\n")
	for _, text := range []string{"No CI override", "Fresh PR evidence", "Plan node #3", "materialized", "working", "abcdef", "Observed"} {
		testutil.Contains(t, details, text)
	}
	task.EffectiveState, task.StateDetail = db.HeraBoardTaskInProgress, "PR evidence is stale"
	task.Evidence.Fresh, task.Evidence.NoCIOverrideActive, task.Evidence.NoCIOverrideDetail = false, false, "PR head changed"
	details = strings.Join(taskDetailLines(item), "\n")
	testutil.Contains(t, details, "Authored · Ready to release · Effective · In progress · PR evidence is stale")
	testutil.Contains(t, details, "No CI override inactive · PR head changed")
	testutil.Contains(t, details, "PR open · CI none · stale")
	task.Evidence.PRAvailable = false
	testutil.Contains(t, strings.Join(taskDetailLines(item), "\n"), "unavailable")
	task.Evidence.PRAvailable, task.Evidence.PRState = true, "merged"
	testutil.Contains(t, strings.Join(taskDetailLines(item), "\n"), "Confirmed merge")
}

func TestBoardTaskReplyAndEvidenceExpiryGate(t *testing.T) {
	p := NewHeraPage(memDB(t))
	s := &boardReplySession{fakeSession: &fakeSession{alive: true}}
	p.SetSessionResolver(func(string) agentview.TerminalAdapter { return s })
	observed := time.Now().Add(-db.HeraBoardTaskPRFreshness - time.Second)
	p.updateBoard(tabOrch(1, []*db.HeraBoardItem{{
		ID: 5, Kind: db.HeraBoardKindTask, Subject: "Launch", Task: &db.HeraBoardTask{
			EffectiveState: db.HeraBoardTaskReadyToRelease,
			Evidence:       db.HeraBoardTaskEvidence{Fresh: true, ObservedAt: &observed},
		},
	}}))
	p.markRebuilt()
	testutil.False(t, p.shouldRebuild()) // Plan is visible.
	p.showBoard = true
	testutil.True(t, p.shouldRebuild()) // Expired projection reopens the unchanged DB gate.
	p.handleBoardKey(tcell.NewEventKey(tcell.KeyRune, 'r', 0), nil)
	testutil.Equal(t, string(s.wrote), "\x1b[200~Re: Launch (#5)\n\n\x1b[201~")
	testutil.Equal(t, s.origin, agentview.OriginUser)
	testutil.Equal(t, p.focus.State(), FocusCoord)
}
