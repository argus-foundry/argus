package board

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

func (s *takkStore) PostHeraBoardItem(roleID int64, kind, subject, body string, structure ...*db.HeraBoardStructure) (*db.HeraBoardItem, error) {
	return s.PostHeraBoardItemWithMetadata(roleID, kind, subject, body, db.HeraBoardMetadataPatch{}, structure...)
}

func (s *takkStore) PostHeraBoardItemWithMetadata(roleID int64, kind, subject, body string, p db.HeraBoardMetadataPatch, structure ...*db.HeraBoardStructure) (*db.HeraBoardItem, error) {
	ctx := context.Background()
	f, err := s.authoredFields(roleID, kind, subject, body, nil, p, structure)
	if err != nil {
		return nil, err
	}
	b, err := s.roleBoard(ctx, roleID, true)
	if err != nil {
		return nil, err
	}
	if kind == db.HeraBoardKindTask {
		kind = takkTaskKind
	}
	i, err := s.client.PostItem(ctx, b.ID, client.PostInput{
		Kind: kind, Subject: subject, Body: body, Fields: f, Assignee: administrator,
	})
	if err != nil {
		return nil, itemError("post item", err)
	}
	uxlog.Log("[board] Takk posted role=%d board=%d item=%d kind=%s", roleID, b.ID, i.ID, kind)
	return projectItem(roleID, i)
}

func (s *takkStore) authoredFields(role int64, kind, subject, body string, before *db.HeraBoardItem, p db.HeraBoardMetadataPatch, structures []*db.HeraBoardStructure) (fields, error) {
	if kind != db.HeraBoardKindTask {
		if !db.ValidBoardContent(kind, subject, body) || (before != nil && before.Task != nil) {
			return nil, db.ErrHeraBoardInvalid
		}
		return presetFields(kind, before, p, structures)
	}
	if !db.ValidBoardTaskContent(subject, body, p, structures) || (before != nil && before.Task == nil) {
		return nil, db.ErrHeraBoardInvalid
	}
	var task *db.HeraBoardTask
	if before != nil {
		task = before.Task
	}
	task, err := s.database.PrepareHeraBoardTask(role, task, p.Task, time.Now())
	if err != nil {
		return nil, err
	}
	return taskFields(task, before != nil)
}

func (s *takkStore) PostOrRefreshHeraBoardItem(roleID int64, kind, subject, body string) (*db.HeraBoardItem, error) {
	if !db.ValidBoardContent(kind, subject, body) {
		return nil, db.ErrHeraBoardInvalid
	}
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	items, err := s.listRole(roleID, false)
	if err != nil {
		return nil, err
	}
	var latest *db.HeraBoardItem
	for _, i := range items {
		if i.Kind == kind && i.Subject == subject && !i.ResidentApproval && (latest == nil || latest.ID < i.ID) {
			latest = i
		}
	}
	if latest == nil {
		return s.PostHeraBoardItem(roleID, kind, subject, body)
	}
	ctx := context.Background()
	wire, err := s.item(ctx, roleID, latest.ID)
	if err != nil {
		return nil, err
	}
	if wire.Terminal {
		return nil, db.ErrHeraBoardConflict
	}
	return s.updateItem(ctx, roleID, wire, client.UpdateInput{Body: &body}, kind, true)
}

func (s *takkStore) UpdateHeraBoardItem(roleID, id int64, kind, subject, body string, structure ...*db.HeraBoardStructure) (*db.HeraBoardItem, error) {
	return s.UpdateHeraBoardItemWithMetadata(roleID, id, kind, subject, body, db.HeraBoardMetadataPatch{}, structure...)
}

func (s *takkStore) UpdateHeraBoardItemWithMetadata(roleID, id int64, kind, subject, body string, p db.HeraBoardMetadataPatch, structure ...*db.HeraBoardStructure) (*db.HeraBoardItem, error) {
	if id <= 0 {
		return nil, db.ErrHeraBoardInvalid
	}
	ctx := context.Background()
	wire, err := s.item(ctx, roleID, id)
	if err != nil {
		return nil, err
	}
	if wire.Terminal {
		if kind == db.HeraBoardKindTask && wire.Kind == takkTaskKind {
			return nil, db.ErrHeraBoardResolved
		}
		return nil, db.ErrHeraBoardNotFound
	}
	prior, err := projectItem(roleID, wire)
	if err != nil {
		return nil, err
	}
	if kind != prior.Kind && prior.StartedAt != nil {
		return nil, db.ErrHeraBoardInvalid
	}
	f, err := s.authoredFields(roleID, kind, subject, body, prior, p, structure)
	if err != nil {
		return nil, err
	}
	if prior.Task != nil && subject == prior.Subject && body == prior.Body && bytes.Equal(f["task_data"], wire.Fields["task_data"]) {
		return prior, nil
	}
	return s.updateItem(ctx, roleID, wire, client.UpdateInput{Subject: &subject, Body: &body, Fields: f}, kind, false)
}

func (s *takkStore) updateItem(ctx context.Context, roleID int64, item client.Item, p client.UpdateInput, kind string, refresh bool) (*db.HeraBoardItem, error) {
	if kind == db.HeraBoardKindTask {
		kind = takkTaskKind
	}
	if kind != item.Kind {
		p.Kind = kind
	}
	p.ForceRefresh = refresh
	if item.Kind == takkTaskKind {
		p.ExpectedGeneration = &item.StorageGeneration
	}
	wire, err := s.client.UpdateItem(ctx, item.ID, client.UpdateItemRequest{ExpectedRevision: item.Revision, UpdateInput: p})
	if err != nil {
		return nil, itemError("update item", err)
	}
	uxlog.Log("[board] Takk update role=%d item=%d revision=%d", roleID, item.ID, wire.Revision)
	return projectItem(roleID, wire)
}

func (s *takkStore) PostHeraTaskBoardItem(taskID, kind, subject, body string, p db.HeraBoardMetadataPatch, structures ...*db.HeraBoardStructure) (*db.HeraBoardItem, error) {
	if kind == db.HeraBoardKindTask {
		if !db.ValidBoardTaskContent(subject, body, p, structures) {
			return nil, db.ErrHeraBoardInvalid
		}
	} else {
		if !db.ValidBoardContent(kind, subject, body) {
			return nil, db.ErrHeraBoardInvalid
		}
		if _, err := presetFields(kind, nil, p, structures); err != nil {
			return nil, err
		}
	}
	// Check Takk availability before reserving the local owner identity.
	if err := s.reloadBoards(context.Background()); err != nil {
		return nil, err
	}
	binding, err := s.database.EnsureHeraTaskBoard(taskID)
	if err != nil {
		return nil, err
	}
	return s.PostHeraBoardItemWithMetadata(binding.RoleID, kind, subject, body, p, structures...)
}

func (s *takkStore) PromoteHeraTaskBoard(taskID, name, baseBranch, roleName, prompt string) (*db.HeraOrchestrator, *db.HeraRole, *db.HeraBinding, error) {
	ctx := context.Background()
	if err := s.reloadBoards(ctx); err != nil {
		return nil, nil, nil, err
	}
	orch, role, binding, err := s.database.PromoteHeraTaskBoard(taskID, name, baseBranch, roleName, prompt)
	if err != nil {
		return nil, nil, nil, err
	}
	if _, err := s.roleBoard(ctx, role.ID, true); err != nil {
		// The local promotion is authoritative. The next metadata sync
		// reconciles this role's existing external board with its new key.
		uxlog.Log("[board] Takk promotion mapping pending role=%d: %v", role.ID, err)
	}
	return orch, role, binding, nil
}

func (s *takkStore) guardActiveHumanBoard(roleID int64) error {
	role, err := s.database.HeraRole(roleID)
	if errors.Is(err, db.ErrHeraNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read board role: %w", err)
	}
	orch, err := s.database.HeraOrchestrator(role.OrchestratorID)
	if err != nil {
		return err
	}
	if orch.SoloTaskID != "" && orch.ArchivedAt != nil {
		return db.ErrHeraBoardNotFound
	}
	return nil
}
