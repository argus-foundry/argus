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
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	return s.postWithMetadata(ctx, roleID, kind, subject, body, p, structure)
}

func (s *takkStore) postWithMetadata(ctx context.Context, roleID int64, kind, subject, body string, p db.HeraBoardMetadataPatch, structure []*db.HeraBoardStructure) (*db.HeraBoardItem, error) {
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
	s.emitChanges(ctx, roleID, boardChange{i.ID, "posted"})
	return projectItem(roleID, i)
}

func (s *takkStore) authoredFields(role int64, kind, subject, body string, before *db.HeraBoardItem, p db.HeraBoardMetadataPatch, structures []*db.HeraBoardStructure) (fields, error) {
	if kind != db.HeraBoardKindTask {
		if before != nil && before.Task != nil {
			return nil, fmt.Errorf("%w: kind %q: a task cannot change kind", db.ErrHeraBoardInvalid, kind)
		}
		if err := checkContent(kind, subject, body); err != nil {
			return nil, err
		}
		return presetFields(kind, before, p, structures)
	}
	if before != nil && before.Task == nil {
		return nil, fmt.Errorf("%w: kind \"task\": a %s item cannot become a task", db.ErrHeraBoardInvalid, before.Kind)
	}
	if err := db.CheckBoardTaskContent(subject, body, p, structures); err != nil {
		return nil, err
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
	if err := checkContent(kind, subject, body); err != nil {
		return nil, err
	}
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	items, err := s.listRoleInContext(ctx, roleID, false)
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
		return s.postWithMetadata(ctx, roleID, kind, subject, body, db.HeraBoardMetadataPatch{}, nil)
	}
	wire, err := s.item(ctx, roleID, latest.ID)
	if err != nil {
		return nil, err
	}
	if wire.Terminal || wire.Kind != kind || wire.Subject != subject {
		return nil, db.ErrHeraBoardConflict
	}
	return s.updateItem(ctx, roleID, wire, client.UpdateInput{Body: &body}, kind, true)
}

func (s *takkStore) UpdateHeraBoardItem(roleID, id int64, kind, subject, body string, structure ...*db.HeraBoardStructure) (*db.HeraBoardItem, error) {
	return s.UpdateHeraBoardItemWithMetadata(roleID, id, kind, subject, body, db.HeraBoardMetadataPatch{}, structure...)
}

func (s *takkStore) UpdateHeraBoardItemWithMetadata(roleID, id int64, kind, subject, body string, p db.HeraBoardMetadataPatch, structure ...*db.HeraBoardStructure) (*db.HeraBoardItem, error) {
	if id <= 0 {
		return nil, fmt.Errorf("%w: item_id: must be positive, got %d", db.ErrHeraBoardInvalid, id)
	}
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	wire, err := s.item(ctx, roleID, id)
	if err != nil {
		return nil, err
	}
	redactOnly := p.RedactPrevious && kind == ""
	if wire.Terminal && !p.ReopenAnswered && !redactOnly {
		if kind == db.HeraBoardKindTask && wire.Kind == takkTaskKind {
			return nil, db.ErrHeraBoardResolved
		}
		return nil, db.ErrHeraBoardNotFound
	}
	prior, err := s.projectOwnedItem(roleID, wire)
	if err != nil {
		return nil, err
	}
	if prior.ResidentApproval {
		return nil, db.ErrResidentApproval
	}
	if redactOnly {
		return s.updateItem(ctx, roleID, wire, client.UpdateInput{RedactPrevious: true}, prior.Kind, false)
	}
	if kind != prior.Kind && prior.StartedAt != nil {
		return nil, fmt.Errorf("%w: kind %q: a started todo cannot change kind", db.ErrHeraBoardInvalid, kind)
	}
	f, err := s.authoredFields(roleID, kind, subject, body, prior, p, structure)
	if err != nil {
		return nil, err
	}
	if prior.Task != nil && p.ChangeNote == "" && !p.ReopenAnswered && !p.RedactPrevious &&
		subject == prior.Subject && body == prior.Body && bytes.Equal(f["task_data"], wire.Fields["task_data"]) {
		return prior, nil
	}
	return s.updateItem(ctx, roleID, wire, client.UpdateInput{
		Subject: &subject, Body: &body, Fields: f,
		ChangeNote: p.ChangeNote, ReopenAnswered: p.ReopenAnswered, RedactPrevious: p.RedactPrevious,
	}, kind, false)
}

func (s *takkStore) updateItem(ctx context.Context, roleID int64, item client.Item, p client.UpdateInput, kind string, refresh bool) (*db.HeraBoardItem, error) {
	if kind == db.HeraBoardKindTask {
		kind = takkTaskKind
	}
	if kind != item.Kind {
		p.Kind = kind
	}
	p.ForceRefresh = refresh
	// Takk counts an expected generation as an edit, even without content fields.
	if item.Kind == takkTaskKind && (!p.RedactPrevious || p.Subject != nil) {
		p.ExpectedGeneration = &item.StorageGeneration
	}
	wire, err := s.client.UpdateItem(ctx, item.ID, client.UpdateItemRequest{ExpectedRevision: item.Revision, UpdateInput: p})
	if err != nil {
		return nil, itemError("update item", err)
	}
	uxlog.Log("[board] Takk update role=%d item=%d revision=%d", roleID, item.ID, wire.Revision)
	if wire.Revision != item.Revision || wire.ChangeRedacted != item.ChangeRedacted ||
		field[bool](wire.Fields, "trigger_pending") != field[bool](item.Fields, "trigger_pending") {
		s.emitChanges(ctx, roleID, boardChange{item.ID, "updated"})
	}
	return projectItem(roleID, wire)
}

func (s *takkStore) PostHeraTaskBoardItem(taskID, kind, subject, body string, p db.HeraBoardMetadataPatch, structures ...*db.HeraBoardStructure) (*db.HeraBoardItem, error) {
	if kind == db.HeraBoardKindTask {
		if err := db.CheckBoardTaskContent(subject, body, p, structures); err != nil {
			return nil, err
		}
	} else {
		if err := checkContent(kind, subject, body); err != nil {
			return nil, err
		}
		if _, err := presetFields(kind, nil, p, structures); err != nil {
			return nil, err
		}
	}
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	binding, err := s.ensureTaskBoard(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return s.postWithMetadata(ctx, binding.RoleID, kind, subject, body, p, structures)
}

func (s *takkStore) ensureTaskBoard(ctx context.Context, taskID string) (*db.HeraBinding, error) {
	unlock, err := s.lockMapping(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := s.loadBoardsLocked(ctx); err != nil {
		return nil, err
	}
	return s.database.EnsureHeraTaskBoard(taskID, func(roleID int64) error {
		_, err := s.ensureBoardLocked(ctx, roleID, roleKey(roleID, true))
		return err
	})
}

func (s *takkStore) PromoteHeraTaskBoard(taskID, name, baseBranch, roleName, prompt string) (*db.HeraOrchestrator, *db.HeraRole, *db.HeraBinding, error) {
	ctx, cancel := boardContext(context.Background())
	defer cancel()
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
