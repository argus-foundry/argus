package db

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/events"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardTaskLifecycle(t *testing.T) {
	d := heraTestDB(t)
	o := mkOrch(t, d, "task-board")
	c := mkRole(t, d, o.ID, "coord", HeraKindCoordinator)
	w := mkRole(t, d, o.ID, "worker", HeraKindWorker)
	other := mkRole(t, d, mkOrch(t, d, "other").ID, "coord", HeraKindCoordinator)
	post := func(role int64, task *HeraBoardTaskPatch) (*HeraBoardItem, error) {
		return d.PostHeraBoardItemWithMetadata(role, "task", "Ship", "Details", HeraBoardMetadataPatch{Task: task})
	}
	for _, tc := range []struct {
		name  string
		role  int64
		patch *HeraBoardTaskPatch
	}{
		{"missing state", c.ID, &HeraBoardTaskPatch{}},
		{"missing blocker", c.ID, &HeraBoardTaskPatch{State: boardText("blocked")}},
		{"unknown blocker", c.ID, boardTaskBlockedPatch("other", "Dependency")},
		{"multiline blocker", c.ID, boardTaskBlockedPatch("external", "One\nTwo")},
		{"blocker byte limit", c.ID, boardTaskBlockedPatch("stuck", strings.Repeat("é", 121))},
		{"worker owner", w.ID, &HeraBoardTaskPatch{State: boardText("pending")}},
		{"cross orchestrator link", c.ID, &HeraBoardTaskPatch{State: boardText("pending"), WorkLink: HeraBoardTaskField[HeraBoardTaskWorkLink]{Set: true, Value: &HeraBoardTaskWorkLink{Kind: "role", ID: other.ID}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := post(tc.role, tc.patch)
			testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
		})
	}
	i, err := post(c.ID, &HeraBoardTaskPatch{State: boardText("blocked"), Blocker: HeraBoardTaskField[HeraBoardTaskBlocker]{Set: true, Value: &HeraBoardTaskBlocker{Kind: "aaron", Detail: "Confirm rollout"}}})
	testutil.NoError(t, err)
	testutil.Equal(t, i.AttentionUnread(), false)
	_, err = d.conn.Exec(`UPDATE hera_board_items SET is_read=0 WHERE id=?`, i.ID)
	testutil.NoError(t, err)
	n, subject, err := d.HeraBoardUnread(c.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, n, 0)
	testutil.Equal(t, subject, "")
	_, err = d.UpdateHeraBoardItem(other.ID, i.ID, "task", "Ship", "Details")
	testutil.ErrorIs(t, err, ErrHeraBoardNotFound)
	_, err = d.UpdateHeraBoardItem(c.ID, i.ID, "fyi", "Ship", "Details")
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
	progress := HeraBoardMetadataPatch{Task: &HeraBoardTaskPatch{State: boardText("in_progress")}}
	i, err = d.UpdateHeraBoardItemWithMetadata(c.ID, i.ID, "task", "Ship", "Details", progress)
	testutil.NoError(t, err)
	testutil.Nil(t, i.Task.Blocker)
	testutil.ErrorIs(t, d.ReadHeraBoardItemAt(c.ID, i.ID, i.UpdatedAt), ErrHeraBoardInvalid)
	testutil.ErrorIs(t, d.ResolveHeraBoardItem(c.ID, i.ID, "human", ""), ErrHeraBoardInvalid)
	testutil.ErrorIs(t, d.ResolveHeraBoardWorkItem(c.ID, i.ID, "dropped", " "), ErrHeraBoardInvalid)
	testutil.NoError(t, d.ResolveHeraBoardWorkItem(c.ID, i.ID, "dropped", "Transferred to release #3"))
	open, err := d.ListHeraBoardItems(c.ID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(open), 0)
	history, err := d.ListHeraBoardItems(c.ID, true)
	testutil.NoError(t, err)
	testutil.Equal(t, len(history), 1)
	testutil.Equal(t, history[0].ResolutionChoice, "dropped")
	testutil.Equal(t, history[0].ResolutionNote, "Transferred to release #3")
	testutil.Equal(t, history[0].Task.State, "in_progress")
	mail, err := d.HeraInbox(c.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, len(mail), 0)
}

func boardTaskBlockedPatch(kind, detail string) *HeraBoardTaskPatch {
	return &HeraBoardTaskPatch{
		State: boardText(HeraBoardTaskBlocked),
		Blocker: HeraBoardTaskField[HeraBoardTaskBlocker]{Set: true, Value: &HeraBoardTaskBlocker{
			Kind: kind, Detail: detail,
		}},
	}
}

func TestBoardTaskEvidenceAndCompletion(t *testing.T) {
	d := heraTestDB(t)
	c := mkRole(t, d, mkOrch(t, d, "evidence").ID, "coord", HeraKindCoordinator)
	const pr = "https://github.com/owner/repo/pull/32"
	patch := HeraBoardMetadataPatch{Task: &HeraBoardTaskPatch{
		State: boardText(HeraBoardTaskReadyToRelease),
		PRURL: HeraBoardTaskField[string]{Set: true, Value: boardText(pr)},
	}}
	i, err := d.PostHeraBoardItemWithMetadata(c.ID, HeraBoardKindTask, "Ship", "Details", patch)
	testutil.NoError(t, err)
	testutil.Equal(t, i.Task.EffectiveState, HeraBoardTaskInProgress)
	testutil.ErrorIs(t, d.ResolveHeraBoardItem(c.ID, i.ID, "agent", ""), ErrHeraBoardInvalid)
	grant := HeraBoardMetadataPatch{Task: &HeraBoardTaskPatch{AllowNoCI: boardBool(true)}}
	for _, tc := range []struct {
		name, state, ci  string
		age              time.Duration
		draft, available bool
	}{
		{name: "none but draft", state: "open", ci: "none", draft: true, available: true},
		{name: "passing", state: "open", ci: "passing", available: true},
		{name: "pending", state: "open", ci: "pending", available: true},
		{name: "failing", state: "open", ci: "failing", available: true},
		{name: "unknown", state: "open", ci: "unknown", available: true},
		{name: "none but stale", state: "open", ci: "none", age: 6 * time.Minute, available: true},
		{name: "none but unavailable", state: "open", ci: "none"},
		{name: "closed", state: "closed", ci: "none", available: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Independent task snapshots keep the test observations in their own order.
			row, err := d.PostHeraBoardItemWithMetadata(c.ID, HeraBoardKindTask, tc.name, "Details", patch)
			testutil.NoError(t, err)
			changed, err := d.UpdateHeraBoardTaskEvidence(row, HeraBoardTaskObservation{PR: &HeraBoardTaskPRObservation{
				URL: pr, State: tc.state, CIState: tc.ci, Draft: tc.draft, HeadSHA: "head1",
				Available: tc.available, ObservedAt: time.Now().Add(-tc.age),
			}})
			testutil.NoError(t, err)
			testutil.Equal(t, changed, true)
			_, err = d.UpdateHeraBoardItemWithMetadata(c.ID, row.ID, HeraBoardKindTask, "Should not change", "Details", grant)
			testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
			testutil.NoError(t, d.ResolveHeraBoardWorkItem(c.ID, row.ID, "dropped", "Test case settled"))
		})
	}
	eventsSeen := 0
	sink := events.SetSink(boardObservingSink{observe: func(e model.Event) {
		var payload struct {
			ItemID int64  `json:"item_id"`
			Op     string `json:"operation"`
			Unread int    `json:"unread_count"`
		}
		testutil.NoError(t, json.Unmarshal(e.Payload, &payload))
		if payload.Op == "task_evidence" {
			testutil.Equal(t, payload.ItemID, i.ID)
			testutil.Equal(t, payload.Unread, 0)
			eventsSeen++
		}
	}})
	t.Cleanup(func() { events.SetSink(sink) })
	snapshot := func() *HeraBoardItem {
		t.Helper()
		rows, err := d.ListOpenHeraBoardTasks()
		testutil.NoError(t, err)
		testutil.Equal(t, len(rows), 1)
		return rows[0]
	}
	observe := func(before *HeraBoardItem, lifecycle, head, checks string) bool {
		t.Helper()
		changed, err := d.UpdateHeraBoardTaskEvidence(before, HeraBoardTaskObservation{PR: &HeraBoardTaskPRObservation{
			URL: pr, State: lifecycle, HeadSHA: head, CIState: checks, Available: true, ObservedAt: time.Now(),
		}})
		testutil.NoError(t, err)
		return changed
	}
	testutil.Equal(t, observe(i, "open", "head1", "none"), true)
	testutil.Equal(t, observe(i, "open", "obsolete", "passing"), false)
	testutil.Equal(t, snapshot().UpdatedAt.Equal(i.UpdatedAt), true)
	row, err := d.UpdateHeraBoardItemWithMetadata(c.ID, i.ID, HeraBoardKindTask, i.Subject, i.Body, grant)
	testutil.NoError(t, err)
	testutil.Equal(t, row.Task.AllowNoCI, true)
	testutil.Equal(t, row.Task.EffectiveState, HeraBoardTaskReadyToRelease)
	testutil.Equal(t, row.Task.Evidence.NoCIOverrideActive, true)
	testutil.Equal(t, observe(row, "open", "head2", "none"), true)
	inactive := snapshot()
	testutil.Equal(t, inactive.UpdatedAt.Equal(row.UpdatedAt), true)
	testutil.Equal(t, inactive.Task.AllowNoCI, true)
	testutil.Equal(t, inactive.Task.EffectiveState, HeraBoardTaskInProgress)
	testutil.Equal(t, inactive.Task.Evidence.NoCIOverrideActive, false)
	testutil.Equal(t, inactive.Task.Evidence.NoCIOverrideDetail, "PR head changed")
	testutil.ErrorIs(t, d.ResolveHeraBoardWorkItem(c.ID, i.ID, "done", "Finished"), ErrHeraBoardInvalid)
	testutil.Equal(t, snapshot().UpdatedAt.Equal(row.UpdatedAt), true)
	testutil.Equal(t, observe(inactive, "merged", "head2", "none"), true)
	testutil.Equal(t, snapshot().Task.EffectiveState, HeraBoardTaskReadyToRelease)
	testutil.Equal(t, observe(snapshot(), "closed", "head3", "unknown"), false)
	testutil.NoError(t, d.ResolveHeraBoardItem(c.ID, i.ID, "agent", "Released"))
	history, err := d.ListHeraBoardItems(c.ID, true)
	testutil.NoError(t, err)
	testutil.Equal(t, history[0].ResolutionChoice, "done")
	testutil.Equal(t, history[0].Task.State, HeraBoardTaskDone)
	testutil.Equal(t, history[0].Task.AllowNoCI, false)
	testutil.Equal(t, history[0].Task.Evidence.PRState, "merged")
	testutil.Equal(t, eventsSeen, 3)
}

func TestBoardTaskWorkLinkReplacement(t *testing.T) {
	d := heraTestDB(t)
	o := mkOrch(t, d, "linked")
	c := mkRole(t, d, o.ID, "coord", HeraKindCoordinator)
	node := mkRole(t, d, o.ID, "node", HeraKindWorker)
	worker := mkRole(t, d, o.ID, "worker", HeraKindWorker)
	task := &model.Task{Name: "linked work", Project: "p"}
	testutil.NoError(t, d.Add(task))
	_, err := d.CreateHeraBinding(CreateHeraBindingInput{RoleID: node.ID, ArgusTaskID: task.ID, WorktreePath: "/node"})
	testutil.NoError(t, err)
	const derived = "https://github.com/owner/repo/pull/40"
	const explicit = "https://github.com/owner/repo/pull/41"
	patch := HeraBoardMetadataPatch{Task: &HeraBoardTaskPatch{
		State:    boardText(HeraBoardTaskReadyToRelease),
		WorkLink: HeraBoardTaskField[HeraBoardTaskWorkLink]{Set: true, Value: &HeraBoardTaskWorkLink{Kind: HeraBoardTaskLinkPlanNode, ID: node.ID}},
	}}
	row, err := d.PostHeraBoardItemWithMetadata(c.ID, HeraBoardKindTask, "Ship", "Details", patch)
	testutil.NoError(t, err)
	testutil.Equal(t, row.Task.Evidence.PRURL, "")
	testutil.NoError(t, d.SetManualPR(task.ID, derived))
	// The worker's PR appeared after the board snapshot and before the poller.
	testutil.ErrorIs(t, d.ResolveHeraBoardWorkItem(c.ID, row.ID, "done", ""), ErrHeraBoardInvalid)
	observed := HeraBoardTaskObservation{
		WorkAvailability: "available", RoleStatus: "done", NodeStatus: "materialized", DerivedPRURL: derived,
		PR: &HeraBoardTaskPRObservation{URL: derived, State: "open", HeadSHA: "head", CIState: "none", ObservedAt: time.Now(), Available: true},
	}
	changed, err := d.UpdateHeraBoardTaskEvidence(row, observed)
	testutil.NoError(t, err)
	testutil.True(t, changed)
	grant := HeraBoardMetadataPatch{Task: &HeraBoardTaskPatch{AllowNoCI: boardBool(true)}}
	row, err = d.UpdateHeraBoardItemWithMetadata(c.ID, row.ID, HeraBoardKindTask, row.Subject, row.Body, grant)
	testutil.NoError(t, err)
	testutil.Equal(t, row.Task.Evidence.PRSource, "work_link")
	testutil.True(t, row.Task.Evidence.NoCIOverrideActive)
	setPR := func(pr *string) *HeraBoardItem {
		t.Helper()
		next, err := d.UpdateHeraBoardItemWithMetadata(c.ID, row.ID, HeraBoardKindTask, row.Subject, row.Body, HeraBoardMetadataPatch{
			Task: &HeraBoardTaskPatch{PRURL: HeraBoardTaskField[string]{Set: true, Value: pr}},
		})
		testutil.NoError(t, err)
		return next
	}
	row = setPR(boardText(explicit))
	testutil.Equal(t, row.Task.Evidence.PRURL, explicit)
	testutil.Equal(t, row.Task.Evidence.PRSource, "explicit")
	testutil.False(t, row.Task.AllowNoCI)
	testutil.Equal(t, row.Task.EffectiveState, HeraBoardTaskInProgress)
	row = setPR(nil)
	testutil.Equal(t, row.Task.Evidence.PRURL, derived)
	testutil.Equal(t, row.Task.Evidence.PRSource, "work_link")
	testutil.NoError(t, d.SetManualPR(task.ID, explicit))
	changed, err = d.UpdateHeraBoardTaskEvidence(row, observed)
	testutil.NoError(t, err)
	testutil.False(t, changed)
	row, err = d.UpdateHeraBoardItemWithMetadata(c.ID, row.ID, HeraBoardKindTask, row.Subject, row.Body, HeraBoardMetadataPatch{
		Task: &HeraBoardTaskPatch{WorkLink: HeraBoardTaskField[HeraBoardTaskWorkLink]{Set: true, Value: &HeraBoardTaskWorkLink{Kind: "role", ID: worker.ID}}},
	})
	testutil.NoError(t, err)
	testutil.Equal(t, row.Task.WorkLink.ID, worker.ID)
	testutil.Equal(t, row.Task.Evidence.PRURL, "")
	testutil.Equal(t, row.Task.Evidence.RoleStatus, "")
	testutil.Equal(t, row.Task.EffectiveState, HeraBoardTaskReadyToRelease)
}

func TestReadHeraBoardTaskWorkMissingAndCancelled(t *testing.T) {
	d := heraTestDB(t)
	o := mkOrch(t, d, "work-evidence")
	c := mkRole(t, d, o.ID, "coord", HeraKindCoordinator)
	node, err := d.CreateHeraPlannedRole(CreateHeraRoleInput{OrchestratorID: o.ID, Name: "plan"})
	testutil.NoError(t, err)
	other := mkOrch(t, d, "unrelated")
	unrelated := mkRole(t, d, other.ID, "worker", HeraKindWorker)
	testutil.NoError(t, d.CancelHeraPlannedNode(node.ID))
	sample, err := d.ReadHeraBoardTaskWork(c.ID, HeraBoardTaskWorkLink{Kind: HeraBoardTaskLinkPlanNode, ID: node.ID})
	testutil.NoError(t, err)
	testutil.Equal(t, sample.WorkAvailability, "cancelled")
	testutil.Equal(t, sample.NodeStatus, "cancelled")
	testutil.NoError(t, d.DeleteHeraRole(node.ID))
	for _, id := range []int64{node.ID, unrelated.ID} {
		sample, err = d.ReadHeraBoardTaskWork(c.ID, HeraBoardTaskWorkLink{Kind: HeraBoardTaskLinkPlanNode, ID: id})
		testutil.NoError(t, err)
		testutil.Equal(t, sample.WorkAvailability, "missing")
		testutil.Equal(t, sample.NodeStatus, "")
	}
}
