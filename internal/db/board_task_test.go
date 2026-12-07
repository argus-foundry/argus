package db

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/model"

	"github.com/argus-foundry/argus/internal/testutil"
)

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

func TestBoardTaskProjectionLifecycle(t *testing.T) {
	d := heraTestDB(t)
	orch := mkOrch(t, d, "release")
	owner := mkRole(t, d, orch.ID, "coord", HeraKindCoordinator)
	worker := mkRole(t, d, orch.ID, "worker", HeraKindWorker)
	now := time.Now().UTC().Truncate(time.Second)
	const pr = "https://github.com/owner/project/pull/12"
	const otherPR = "https://github.com/owner/project/pull/98"
	task := &model.Task{ID: "release-worker", Name: "release worker"}
	testutil.NoError(t, d.Add(task))
	_, err := d.CreateHeraBinding(CreateHeraBindingInput{RoleID: worker.ID, ArgusTaskID: task.ID, WorktreePath: "/wt/release"})
	testutil.NoError(t, err)
	testutil.NoError(t, d.SetManualPR(task.ID, pr))
	link := HeraBoardTaskWorkLink{Kind: HeraBoardTaskLinkPlanNode, ID: worker.ID}

	for _, tc := range []struct {
		name  string
		patch *HeraBoardTaskPatch
	}{
		{"initial state required", nil},
		{"blocked requires reason", &HeraBoardTaskPatch{State: new(HeraBoardTaskBlocked)}},
		{"blocked rejects controls", &HeraBoardTaskPatch{State: new(HeraBoardTaskBlocked), Blocker: HeraBoardTaskField[HeraBoardTaskBlocker]{Set: true, Value: &HeraBoardTaskBlocker{Kind: "aaron", Detail: "wrong\nrow"}}}},
		{"pending rejects blocker", &HeraBoardTaskPatch{State: new(HeraBoardTaskPending), Blocker: HeraBoardTaskField[HeraBoardTaskBlocker]{Set: true, Value: &HeraBoardTaskBlocker{Kind: "aaron", Detail: "release"}}}},
		{"bad PR", &HeraBoardTaskPatch{State: new(HeraBoardTaskPending), PRURL: HeraBoardTaskField[string]{Set: true, Value: new("not a PR")}}},
		{"bad work link", &HeraBoardTaskPatch{State: new(HeraBoardTaskPending), WorkLink: HeraBoardTaskField[HeraBoardTaskWorkLink]{Set: true, Value: &HeraBoardTaskWorkLink{Kind: "invalid", ID: 1}}}},
		{"unknown role link", &HeraBoardTaskPatch{State: new(HeraBoardTaskPending), WorkLink: HeraBoardTaskField[HeraBoardTaskWorkLink]{Set: true, Value: &HeraBoardTaskWorkLink{Kind: HeraBoardTaskLinkRole, ID: 99999}}}},
		{"grant before evidence", &HeraBoardTaskPatch{State: new(HeraBoardTaskReadyToRelease), AllowNoCI: new(true)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := d.PrepareHeraBoardTask(owner.ID, nil, tc.patch, now)
			testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
		})
	}
	_, err = d.PrepareHeraBoardTask(worker.ID, nil, &HeraBoardTaskPatch{State: new(HeraBoardTaskPending)}, now)
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
	taskBoard, err := d.PrepareHeraBoardTask(owner.ID, nil, &HeraBoardTaskPatch{State: new(HeraBoardTaskReadyToRelease), WorkLink: HeraBoardTaskField[HeraBoardTaskWorkLink]{Set: true, Value: &link}}, now)
	testutil.NoError(t, err)
	testutil.Equal(t, taskBoard.Evidence.PRURL, pr)
	testutil.Equal(t, taskBoard.Evidence.PRSource, "work_link")
	testutil.Equal(t, taskBoard.EffectiveState, HeraBoardTaskInProgress)
	testutil.Equal(t, taskBoard.Evidence.WorkAvailability, "unknown")
	work, err := d.ReadHeraBoardTaskWork(owner.ID, link)
	testutil.NoError(t, err)
	testutil.Equal(t, work.NodeStatus, "materialized")
	testutil.Equal(t, work.DerivedPRURL, pr)
	current := &HeraBoardItem{ID: 1, RoleID: owner.ID, UpdatedAt: now, Task: taskBoard}
	advance := func(sample HeraBoardTaskObservation, at time.Time) {
		t.Helper()
		next, err := d.PrepareHeraBoardTaskEvidence(current, current, sample, at)
		if err != nil || next == nil {
			t.Fatalf("expected evidence update: %v", err)
		}
		current.Task = next
	}
	next, err := d.PrepareHeraBoardTaskEvidence(current, current, HeraBoardTaskObservation{DerivedPRURL: "invalid"}, now)
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
	testutil.Nil(t, next)
	next, err = d.PrepareHeraBoardTaskEvidence(current, current, HeraBoardTaskObservation{DerivedPRURL: otherPR}, now)
	testutil.NoError(t, err)
	testutil.Nil(t, next)
	stale := *current
	stale.UpdatedAt = stale.UpdatedAt.Add(-time.Second)
	next, err = d.PrepareHeraBoardTaskEvidence(current, &stale, work, now)
	testutil.NoError(t, err)
	testutil.Nil(t, next)
	work.PR = &HeraBoardTaskPRObservation{URL: pr, State: "open", CIState: "none", HeadSHA: "first", Available: true, ObservedAt: now}
	advance(work, now)
	testutil.Equal(t, current.Task.StateDetail, "PR has no checks")
	granted, err := d.PrepareHeraBoardTask(owner.ID, current.Task, &HeraBoardTaskPatch{AllowNoCI: new(true)}, now)
	testutil.NoError(t, err)
	current.Task = granted
	testutil.True(t, granted.AllowNoCI)
	testutil.True(t, granted.Evidence.NoCIOverrideActive)
	testutil.Equal(t, granted.EffectiveState, HeraBoardTaskReadyToRelease)
	record, evidence, err := BoardTaskStorage(granted)
	testutil.NoError(t, err)
	rehydrated, err := ProjectStoredBoardTask(record, evidence, now, false)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, rehydrated.Evidence, granted.Evidence)
	expired, err := ProjectStoredBoardTask(record, evidence, now.Add(HeraBoardTaskPRFreshness+time.Second), false)
	testutil.NoError(t, err)
	testutil.Equal(t, expired.Evidence.NoCIOverrideDetail, "PR evidence is stale")
	_, err = ProjectStoredBoardTask(json.RawMessage("{"), evidence, now, false)
	testutil.Error(t, err)
	_, err = ProjectStoredBoardTask(record, json.RawMessage("{"), now, false)
	testutil.Error(t, err)

	work.PR.HeadSHA, work.PR.ObservedAt = "second", now.Add(time.Second)
	advance(work, work.PR.ObservedAt)
	testutil.Equal(t, current.Task.Evidence.NoCIOverrideDetail, "PR head changed")
	_, err = d.ResolveHeraBoardTaskState(current, "done", "", now)
	testutil.Contains(t, err.Error(), "PR is open")
	_, err = d.ResolveHeraBoardTaskState(current, "dropped", " ", now)
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
	dropped, err := d.ResolveHeraBoardTaskState(current, "dropped", "Parent team owns this", now)
	testutil.NoError(t, err)
	testutil.False(t, dropped.AllowNoCI)
	testutil.Equal(t, dropped.State, HeraBoardTaskReadyToRelease)
	work.PR.State, work.PR.ObservedAt = "merged", now.Add(2*time.Second)
	advance(work, work.PR.ObservedAt)
	done, err := d.ResolveHeraBoardTaskState(current, "done", "Merged", work.PR.ObservedAt)
	testutil.NoError(t, err)
	testutil.Equal(t, done.State, HeraBoardTaskDone)
	testutil.False(t, done.AllowNoCI)
	testutil.NoError(t, d.ArchiveHeraRole(owner.ID))
	_, err = d.ResolveHeraBoardTaskState(current, "done", "", now)
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
}

func TestBoardTaskReadinessAndOrdering(t *testing.T) {
	for _, tc := range []struct {
		name   string
		adjust func(*HeraBoardTaskEvidence)
		want   string
	}{
		{"unavailable", func(e *HeraBoardTaskEvidence) { e.PRAvailable = false }, "PR evidence unavailable"},
		{"closed", func(e *HeraBoardTaskEvidence) { e.PRState = "closed" }, "PR is closed"},
		{"stale", func(e *HeraBoardTaskEvidence) { e.Fresh = false }, "PR evidence is stale"},
		{"draft", func(e *HeraBoardTaskEvidence) { e.PRDraft = true }, "PR is a draft"},
		{"missing head", func(e *HeraBoardTaskEvidence) { e.PRHeadSHA = "" }, "PR head is unverified"},
		{"pending", func(e *HeraBoardTaskEvidence) { e.CIState = "pending" }, "PR checks are pending"},
		{"failing", func(e *HeraBoardTaskEvidence) { e.CIState = "failing" }, "PR checks are failing"},
		{"unknown", func(e *HeraBoardTaskEvidence) { e.CIState = "unknown" }, "PR checks are unverified"},
		{"passing", func(e *HeraBoardTaskEvidence) {}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := HeraBoardTaskEvidence{PRAvailable: true, PRState: "open", Fresh: true, PRHeadSHA: "head", CIState: "passing"}
			tc.adjust(&e)
			testutil.Equal(t, prReadinessDetail(e), tc.want)
		})
	}
	now := time.Now()
	rows := []*HeraBoardItem{
		{ID: 7, Resolved: true, UpdatedAt: now}, {ID: 6, Resolved: true, UpdatedAt: now.Add(time.Second)},
		{ID: 1, Task: &HeraBoardTask{EffectiveState: HeraBoardTaskDeferred}},
		{ID: 3, Task: &HeraBoardTask{EffectiveState: HeraBoardTaskBlocked}},
		{ID: 9, Task: &HeraBoardTask{EffectiveState: HeraBoardTaskReadyToRelease}},
		{ID: 5, Task: &HeraBoardTask{EffectiveState: HeraBoardTaskInProgress}},
		{ID: 2, Task: &HeraBoardTask{EffectiveState: HeraBoardTaskPending}},
		{ID: 4, Task: &HeraBoardTask{EffectiveState: HeraBoardTaskPending}},
	}
	slices.SortFunc(rows, CompareHeraBoardTasks)
	var ids []int64
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	testutil.DeepEqual(t, ids, []int64{9, 5, 3, 2, 4, 1, 6, 7})
	testutil.ErrorIs(t, CheckBoardTaskContent(strings.Repeat("x", 241), "", HeraBoardMetadataPatch{}, nil), ErrHeraBoardInvalid)
	testutil.NoError(t, CheckBoardTaskContent("Release", "", HeraBoardMetadataPatch{}, nil))
}
