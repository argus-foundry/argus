package board

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

// Task board ownership and the work linked from a Task are Argus identities.
func (s *takkStore) HeraTaskBoard(taskID string) (*db.HeraBinding, error) {
	return s.database.HeraTaskBoard(taskID)
}

func (s *takkStore) HeraTaskBoardInbox(taskID string) (*db.HeraBinding, error) {
	return s.database.HeraTaskBoardInbox(taskID)
}

func (s *takkStore) ListHeraTaskBoardOwners() ([]db.HeraTaskBoardOwner, error) {
	return s.database.ListHeraTaskBoardOwners()
}

func (s *takkStore) IsHeraTaskBoardTarget(id int64, orchestrator bool) (bool, error) {
	return s.database.IsHeraTaskBoardTarget(id, orchestrator)
}

func (s *takkStore) ReadHeraBoardTaskWork(role int64, link db.HeraBoardTaskWorkLink) (db.HeraBoardTaskObservation, error) {
	return s.database.ReadHeraBoardTaskWork(role, link)
}

func taskKind() client.Kind {
	return client.Kind{
		Key: takkTaskKind, Version: 1, Label: "Task", Purpose: "Track Argus-owned work and its release evidence.",
		Initial: "open", Quiet: true,
		States: []client.State{{Key: "open"}, {Key: "resolved", Terminal: true}},
		Fields: []client.Field{
			{Key: "state", Type: client.FieldText, IntegrationOnly: true},
			{Key: "effective_state", Type: client.FieldText, IntegrationOnly: true},
			{Key: "blocker", Type: client.FieldJSON, IntegrationOnly: true},
			{Key: "work_link", Type: client.FieldJSON, IntegrationOnly: true},
			{Key: "pr_url", Type: client.FieldText, IntegrationOnly: true},
			{Key: "allow_no_ci", Type: client.FieldBoolean, IntegrationOnly: true},
			{Key: "evidence", Type: client.FieldJSON, IntegrationOnly: true},
			{Key: "evidence_summary", Type: client.FieldText, IntegrationOnly: true},
			{Key: "ready_to_release", Type: client.FieldBoolean, IntegrationOnly: true},
			{Key: "task_data", Type: client.FieldJSON, IntegrationOnly: true},
			{Key: "task_observation", Type: client.FieldJSON, IntegrationOnly: true},
		},
		Transitions: []client.Transition{
			{Key: "done", From: "open", To: "resolved", Roles: []client.Role{client.Integration}, Feedback: client.FeedbackTransition,
				SilentRoles: []client.Role{client.Administrator, client.Integration}},
			{Key: "dropped", From: "open", To: "resolved", Roles: []client.Role{client.Integration}, Feedback: client.FeedbackTransition,
				SilentRoles: []client.Role{client.Administrator, client.Integration}, RequireFeedback: true},
		},
	}
}

func taskFields(task *db.HeraBoardTask, updating bool) (fields, error) {
	data, observation, err := db.BoardTaskStorage(task)
	if err != nil {
		return nil, err
	}
	f := fields{
		"state": jsonValue(task.State), "effective_state": jsonValue(task.EffectiveState),
		"pr_url": jsonValue(task.PRURL), "allow_no_ci": jsonValue(task.AllowNoCI),
		"evidence": jsonValue(task.Evidence), "evidence_summary": jsonValue(task.StateDetail),
		"ready_to_release": jsonValue(task.EffectiveState == db.HeraBoardTaskReadyToRelease),
		"task_data":        data, "task_observation": observation,
	}
	if task.Blocker != nil || updating {
		f["blocker"] = jsonValue(task.Blocker)
	}
	if task.WorkLink != nil || updating {
		f["work_link"] = jsonValue(task.WorkLink)
	}
	return f, nil
}

func projectTask(i *db.HeraBoardItem, wire client.Item) error {
	now := time.Now()
	if i.Resolved {
		now = i.UpdatedAt
	}
	task, err := db.ProjectStoredBoardTask(wire.Fields["task_data"], wire.Fields["task_observation"], now, i.Resolved)
	if err != nil {
		return err
	}
	i.Task = task
	i.Read = true
	return nil
}

func (s *takkStore) ListOpenHeraBoardTasks() ([]*db.HeraBoardItem, error) {
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	boards, err := s.boardSnapshot(ctx, false)
	if err != nil {
		return nil, err
	}
	out := make([]*db.HeraBoardItem, 0)
	for _, b := range boards {
		roleID, _ := RoleForExternalKey(b.ExternalKey)
		role, err := s.database.HeraRole(roleID)
		if errors.Is(err, db.ErrHeraNotFound) || err == nil && role.ArchivedAt != nil {
			continue
		}
		if err != nil {
			return nil, err
		}
		orch, err := s.database.HeraOrchestrator(role.OrchestratorID)
		if err != nil {
			return nil, err
		}
		if orch.ArchivedAt != nil {
			continue
		}
		items, err := s.list(ctx, b, roleID, client.ListFilter{Kind: takkTaskKind})
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
	}
	slices.SortFunc(out, func(a, b *db.HeraBoardItem) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

func (s *takkStore) UpdateHeraBoardTaskEvidence(expected *db.HeraBoardItem, sample db.HeraBoardTaskObservation) (bool, error) {
	if expected == nil || expected.Task == nil || expected.Kind != db.HeraBoardKindTask {
		return false, fmt.Errorf("%w: evidence: needs an existing task item", db.ErrHeraBoardInvalid)
	}
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	wire, err := s.item(ctx, expected.RoleID, expected.ID)
	if errors.Is(err, db.ErrHeraBoardNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	current, err := projectItem(expected.RoleID, wire)
	if err != nil {
		return false, err
	}
	next, err := s.database.PrepareHeraBoardTaskEvidence(current, expected, sample, time.Now())
	if err != nil || next == nil {
		return false, err
	}
	f, err := taskFields(next, true)
	if err != nil {
		return false, err
	}
	_, err = s.client.UpdateItem(ctx, wire.ID, client.UpdateItemRequest{
		ExpectedRevision: wire.Revision,
		UpdateInput:      client.UpdateInput{Fields: f, IntegrationOnlyUpdate: true, ExpectedGeneration: &wire.StorageGeneration},
	})
	if apiCode(err, "conflict") || apiCode(err, "closed") {
		uxlog.Log("[board] Takk Task evidence superseded role=%d item=%d", expected.RoleID, wire.ID)
		return false, nil
	}
	if err != nil {
		return false, itemError("write Task evidence", err)
	}
	uxlog.Log("[board] Takk Task evidence updated role=%d item=%d", expected.RoleID, wire.ID)
	s.emitChanges(ctx, expected.RoleID, boardChange{wire.ID, "task_evidence"})
	return true, nil
}
