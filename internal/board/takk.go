package board

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

const (
	takkTaskKind   = "argus/task"
	administrator  = "argus"
	humanPrincipal = "argus-human"
)

type takkStore struct {
	database *db.DB
	client   *client.Client

	boardsMu  sync.Mutex
	boards    map[int64]client.Board
	refreshMu sync.Mutex
}

// NewTakkStore publishes the pinned Task definition and loads the board mapping.
func NewTakkStore(ctx context.Context, database *db.DB, conn *client.Client) (*takkStore, error) {
	s := &takkStore{database: database, client: conn}
	if err := s.reloadBoards(ctx); err != nil {
		return nil, err
	}
	if _, err := conn.PublishKind(ctx, taskKind()); err != nil && !apiCode(err, "conflict") {
		return nil, unavailable("publish Task kind", err)
	}
	return s, nil
}

func apiCode(err error, code string) bool {
	var response *client.Error
	return errors.As(err, &response) && response.Code == code
}

func itemError(operation string, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case apiCode(err, "not_found"):
		return db.ErrHeraBoardNotFound
	case apiCode(err, "conflict"):
		return db.ErrHeraBoardConflict
	case apiCode(err, "closed"):
		return db.ErrHeraBoardResolved
	case apiCode(err, "invalid"):
		return db.ErrHeraBoardInvalid
	default:
		return unavailable(operation, err)
	}
}

func roleKey(roleID int64, solo bool) string {
	prefix := "argus:role:"
	if solo {
		prefix = "argus:task:"
	}
	return prefix + strconv.FormatInt(roleID, 10)
}

func keyRole(key string) (int64, bool) {
	prefix, id, _ := strings.Cut(key, ":")
	kind, id, _ := strings.Cut(id, ":")
	if prefix != "argus" || (kind != "role" && kind != "task") {
		return 0, false
	}
	role, err := strconv.ParseInt(id, 10, 64)
	return role, err == nil && role > 0 && key == roleKey(role, kind == "task")
}

func (s *takkStore) reloadBoards(ctx context.Context) error {
	s.boardsMu.Lock()
	defer s.boardsMu.Unlock()
	return s.loadBoardsLocked(ctx)
}

func (s *takkStore) loadBoardsLocked(ctx context.Context) error {
	boards := make(map[int64]client.Board)
	for after := int64(0); ; {
		page, err := s.client.ListBoards(ctx, client.BoardListQuery{AfterID: after})
		if err != nil {
			return unavailable("list boards", err)
		}
		for _, b := range page.Boards {
			role, ok := keyRole(b.ExternalKey)
			if !ok {
				continue
			}
			if _, exists := boards[role]; exists {
				return unavailable("load board mapping", fmt.Errorf("role %d owns multiple boards", role))
			}
			boards[role] = b
		}
		if page.NextID == 0 {
			break
		}
		after = page.NextID
	}
	s.boards = boards
	uxlog.Log("[board] Takk loaded role mappings=%d", len(boards))
	return nil
}

func (s *takkStore) roleBoard(ctx context.Context, roleID int64, create bool) (client.Board, error) {
	s.boardsMu.Lock()
	defer s.boardsMu.Unlock()
	b := s.boards[roleID]
	if b.ID == 0 {
		// Another Argus process may have created the board since startup.
		if err := s.loadBoardsLocked(ctx); err != nil {
			return client.Board{}, err
		}
		b = s.boards[roleID]
	}
	if !create {
		return b, nil
	}
	role, err := s.database.HeraRole(roleID)
	if errors.Is(err, db.ErrHeraNotFound) || (err == nil && (role.Kind != db.HeraKindCoordinator || role.ArchivedAt != nil)) {
		return client.Board{}, db.ErrHeraBoardInvalid
	}
	if err != nil {
		return client.Board{}, err
	}
	orch, err := s.database.HeraOrchestrator(role.OrchestratorID)
	if err != nil {
		return client.Board{}, err
	}
	key := roleKey(roleID, orch.SoloTaskID != "")
	if b.ID != 0 && b.ExternalKey == key {
		return b, s.enableTaskKind(ctx, b.ID)
	}
	return s.ensureBoardLocked(ctx, roleID, key)
}

func (s *takkStore) ensureBoardLocked(ctx context.Context, roleID int64, key string) (client.Board, error) {
	b := s.boards[roleID]
	var err error
	switch {
	case b.ID == 0:
		b, err = s.client.CreateBoard(ctx, client.CreateBoardRequest{Name: fmt.Sprintf("argus-role-%d", roleID), ExternalKey: key})
	case b.ExternalKey != key:
		b, err = s.client.UpdateBoard(ctx, b.ID, client.BoardPatch{ExternalKey: &key})
	}
	if err != nil {
		return client.Board{}, unavailable("map role to board", err)
	}
	s.boards[roleID] = b
	return b, s.enableTaskKind(ctx, b.ID)
}

func (s *takkStore) enableTaskKind(ctx context.Context, boardID int64) error {
	settings, err := s.client.GetBoardSettings(ctx, boardID)
	if err != nil {
		return unavailable("get board kinds", err)
	}
	for _, kind := range settings.Kinds {
		if kind == takkTaskKind {
			return nil
		}
	}
	// Human relays and Decide tickets are both scoped to board membership.
	// Set membership first so a failed setup can retry before enabling Tasks.
	if err := s.client.SetMembership(ctx, boardID, humanPrincipal, true); err != nil {
		return unavailable("grant human board membership", err)
	}
	settings.Kinds = append(settings.Kinds, takkTaskKind)
	if _, err := s.client.SetBoardSettings(ctx, boardID, settings); err != nil {
		return unavailable("enable Task kind", err)
	}
	return nil
}

// SyncNavigation projects the canonical, parent-first rail navigation onto
// Takk. The caller includes visible standalone task owners in navigation.
func (s *takkStore) SyncNavigation(ctx context.Context, navigation []heramodel.BoardCoordinator) error {
	s.boardsMu.Lock()
	defer s.boardsMu.Unlock()
	if err := s.loadBoardsLocked(ctx); err != nil {
		return err
	}
	visible := make(map[int64]int64, len(navigation))
	for order, row := range navigation {
		b, err := s.ensureBoardLocked(ctx, row.RoleID, roleKey(row.RoleID, row.OwnerKind == "task"))
		if err != nil {
			return err
		}
		var parentID int64
		if row.ParentRoleID != nil {
			parentID = visible[*row.ParentRoleID]
			if parentID == 0 {
				return fmt.Errorf("board navigation for role %d has no preceding parent", row.RoleID)
			}
		}
		title := row.Orchestrator
		if row.OwnerKind == "task" {
			title = row.TaskName
		}
		if err := s.syncBoardMetadata(ctx, row.RoleID, b, parentID, order, title, false); err != nil {
			return err
		}
		visible[row.RoleID] = b.ID
	}
	for role, b := range s.boards {
		if visible[role] == 0 {
			if err := s.syncBoardMetadata(ctx, role, b, 0, b.SortOrder, b.Title, true); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *takkStore) syncBoardMetadata(ctx context.Context, role int64, b client.Board, parent int64, order int, title string, hidden bool) error {
	if b.ParentBoardID == parent && b.SortOrder == order && b.Title == title && b.Hidden == hidden {
		return nil
	}
	updated, err := s.client.UpdateBoard(ctx, b.ID, client.BoardPatch{
		ParentBoardID: &parent, SortOrder: &order, Title: &title, Hidden: &hidden,
	})
	if err != nil {
		return unavailable("sync board navigation", err)
	}
	s.boards[role] = updated
	uxlog.Log("[board] Takk navigation role=%d board=%d parent=%d hidden=%v", role, b.ID, parent, hidden)
	return nil
}
