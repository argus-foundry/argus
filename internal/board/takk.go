package board

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

const (
	// TaskKind is the Takk kind key Argus publishes for task items, and
	// TaskBoardKeyPrefix is the external-key prefix of a task's own board.
	// Takk >= v0.9.0 needs both in embed.Options.TaskBoards or Decide drops
	// its Tasks tab and group.
	TaskKind           = "argus/task"
	TaskBoardKeyPrefix = "argus:task:"

	takkTaskKind   = TaskKind
	administrator  = "argus"
	humanPrincipal = "argus-human"

	boardCacheTTL       = 2 * time.Second
	boardRequestTimeout = 4 * time.Second
)

type takkStore struct {
	database *db.DB
	client   *client.Client
	humanID  string

	// Cache readers only hold boardsMu while copying the snapshot. The gate
	// serializes network refreshes and mapping writes with context cancellation.
	boardsMu    sync.RWMutex
	boards      map[int64]client.Board
	aliases     map[int64]client.Board
	loadedAt    time.Time
	loadErr     error
	mappingGate chan struct{}
	configured  map[int64]bool

	attentionMu      sync.RWMutex
	attentionRefresh sync.Mutex
	attentionCursor  string
	attention        map[int64]boardAttention
	quietKinds       sync.Map // kindVersion -> true
	attentionErr     error
	disabled         bool // [board] enabled = false: no listener, nothing to retry or log
	attentionVersion uint64
	approvalsMu      sync.Mutex
	jobsMu           sync.Mutex
	refreshMu        sync.Mutex
	eventMu          sync.Mutex
	responseEvents   map[responseEventKey]time.Time
	noticesMu        sync.Mutex
	foreignNotices   map[int64]bool
	inboxAfterBoard  int64
}

// NewTakkStore publishes the pinned Task definition and loads the board mapping.
func NewTakkStore(ctx context.Context, database *db.DB, conn *client.Client, humanID string) (*takkStore, error) {
	ctx, cancel := boardContext(ctx)
	defer cancel()
	s := newTakkStore(database, conn, humanID)
	if err := s.reloadBoards(ctx); err != nil {
		return nil, err
	}
	if _, err := conn.PublishKind(ctx, taskKind()); err != nil {
		switch {
		case managedInSettings(err):
			// Takk >= v0.10.0 refuses a host kind whose key the human created in
			// Settings > Item types. Say so plainly; the board stays unavailable
			// instead of retrying, and Argus keeps running.
			uxlog.Log("[board] Takk refused to publish %s: a kind with that key was created in Takk Settings > Item types. Delete it there, then restart the daemon: %v", TaskKind, err)
			return nil, unavailable("publish Task kind (the key "+TaskKind+" is managed in Takk Settings > Item types; delete it there)", err)
		case !apiCode(err, "conflict"): // a conflict otherwise means this version is already published
			return nil, unavailable("publish Task kind", err)
		}
	}
	s.refreshAttention(ctx)
	return s, nil
}

func newTakkStore(database *db.DB, conn *client.Client, humanID string) *takkStore {
	if humanID == "" {
		humanID = humanPrincipal
	}
	return &takkStore{
		database: database, client: conn, humanID: humanID,
		mappingGate: make(chan struct{}, 1), configured: make(map[int64]bool),
		attention:      make(map[int64]boardAttention),
		responseEvents: make(map[responseEventKey]time.Time),
	}
}

func boardContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, boardRequestTimeout)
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
		var response *client.Error
		if errors.As(err, &response) && response.Message != "" {
			return fmt.Errorf("%w: %s", db.ErrHeraBoardInvalid, response.Message)
		}
		return fmt.Errorf("%w: Takk refused %s without a reason", db.ErrHeraBoardInvalid, operation)
	default:
		return unavailable(operation, err)
	}
}

func roleKey(roleID int64, solo bool) string {
	prefix := "argus:role:"
	if solo {
		prefix = TaskBoardKeyPrefix
	}
	return prefix + strconv.FormatInt(roleID, 10)
}

// RoleForExternalKey recognizes both Argus board keys for a stable role.
func RoleForExternalKey(key string) (int64, bool) {
	prefix, id, _ := strings.Cut(key, ":")
	kind, id, _ := strings.Cut(id, ":")
	if prefix != "argus" || (kind != "role" && kind != "task") {
		return 0, false
	}
	role, err := strconv.ParseInt(id, 10, 64)
	return role, err == nil && role > 0 && key == roleKey(role, kind == "task")
}

func (s *takkStore) lockMapping(ctx context.Context) (func(), error) {
	select {
	case s.mappingGate <- struct{}{}:
		return func() { <-s.mappingGate }, nil
	case <-ctx.Done():
		return nil, unavailable("wait for board mapping", ctx.Err())
	}
}

func (s *takkStore) cacheState() (bool, error) {
	s.boardsMu.RLock()
	defer s.boardsMu.RUnlock()
	return time.Since(s.loadedAt) < boardCacheTTL, s.loadErr
}

func (s *takkStore) reloadBoards(ctx context.Context) error {
	if fresh, err := s.cacheState(); fresh {
		return err
	}
	unlock, err := s.lockMapping(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return s.loadBoardsLocked(ctx)
}

func (s *takkStore) loadBoardsLocked(ctx context.Context) error {
	if fresh, err := s.cacheState(); fresh {
		return err
	}
	boards, aliases, err := s.fetchBoardMapping(ctx)
	s.boardsMu.Lock()
	s.loadedAt, s.loadErr = time.Now(), err
	if err == nil {
		s.boards, s.aliases = boards, aliases
	}
	s.boardsMu.Unlock()
	if err == nil {
		uxlog.Log("[board] Takk loaded role mappings=%d aliases=%d", len(boards), len(aliases))
	}
	return err
}

func supersededBoardKey(role, id int64) string {
	return fmt.Sprintf("argus:superseded:%d:%d", role, id)
}

func noticeRole(b client.Board) (int64, bool) {
	if role, ok := RoleForExternalKey(b.ExternalKey); ok {
		return role, true
	}
	rest, ok := strings.CutPrefix(b.ExternalKey, "argus:superseded:")
	if !ok {
		return 0, false
	}
	roleText, _, _ := strings.Cut(rest, ":")
	role, err := strconv.ParseInt(roleText, 10, 64)
	return role, err == nil && role > 0 && b.ExternalKey == supersededBoardKey(role, b.ID)
}

func (s *takkStore) fetchBoardMapping(ctx context.Context) (map[int64]client.Board, map[int64]client.Board, error) {
	groups := make(map[int64][]client.Board)
	aliases := make(map[int64]client.Board)
	for after := int64(0); ; {
		requestCtx, cancel := boardContext(ctx)
		page, err := s.client.ListBoards(requestCtx, client.BoardListQuery{AfterID: after})
		cancel()
		if err != nil {
			return nil, nil, unavailable("list boards", err)
		}
		for _, b := range page.Boards {
			if role, ok := RoleForExternalKey(b.ExternalKey); ok {
				groups[role] = append(groups[role], b)
			} else if _, alias := noticeRole(b); alias {
				aliases[b.ID] = b
			}
		}
		if page.NextID == 0 {
			break
		}
		after = page.NextID
	}
	boards := make(map[int64]client.Board, len(groups))
	for role, candidates := range groups {
		if len(candidates) == 1 {
			boards[role] = candidates[0]
			continue
		}
		winner, err := s.reconcileDuplicateBoards(ctx, role, candidates, aliases)
		if err != nil {
			return nil, nil, err
		}
		boards[role] = winner
	}
	return boards, aliases, nil
}

func (s *takkStore) reconcileDuplicateBoards(ctx context.Context, role int64, candidates []client.Board, aliases map[int64]client.Board) (client.Board, error) {
	ids := make([]int64, len(candidates))
	for n, b := range candidates {
		ids[n] = b.ID
	}
	requestCtx, cancel := boardContext(ctx)
	counts, err := s.client.BoardCounts(requestCtx, ids)
	cancel()
	if err != nil {
		return client.Board{}, unavailable("count duplicate boards", err)
	}
	rank := make(map[int64]int, len(ids))
	var openBoard int64
	for _, b := range counts.Boards {
		if b.Open+b.Deferred+b.Returned > 0 {
			if openBoard != 0 {
				return client.Board{}, unavailable("reconcile duplicate boards",
					fmt.Errorf("role %d has open items on boards %d and %d", role, openBoard, b.BoardID))
			}
			openBoard = b.BoardID
			rank[b.BoardID] = 2
		} else if b.Closed > 0 {
			rank[b.BoardID] = 1
		}
	}
	winner := candidates[0]
	for _, b := range candidates[1:] {
		if rank[b.ID] > rank[winner.ID] || rank[b.ID] == rank[winner.ID] && b.ID < winner.ID {
			winner = b
		}
	}
	for _, b := range candidates {
		if b.ID == winner.ID {
			continue
		}
		key, hidden := supersededBoardKey(role, b.ID), true
		requestCtx, cancel := boardContext(ctx)
		alias, err := s.client.UpdateBoard(requestCtx, b.ID, client.BoardPatch{ExternalKey: &key, Hidden: &hidden})
		cancel()
		if err != nil {
			return client.Board{}, unavailable("hide duplicate board", err)
		}
		aliases[alias.ID] = alias
		uxlog.Log("[board] Takk hid duplicate role=%d board=%d canonical=%d contains_items=%v", role, b.ID, winner.ID, rank[b.ID] > 0)
	}
	return winner, nil
}

func (s *takkStore) cachedBoard(roleID int64) client.Board {
	s.boardsMu.RLock()
	defer s.boardsMu.RUnlock()
	return s.boards[roleID]
}

func (s *takkStore) cacheBoard(roleID int64, b client.Board) {
	s.boardsMu.Lock()
	defer s.boardsMu.Unlock()
	s.boards[roleID] = b
}

func (s *takkStore) roleBoard(ctx context.Context, roleID int64, create bool) (client.Board, error) {
	if !create {
		if err := s.reloadBoards(ctx); err != nil {
			return client.Board{}, err
		}
		return s.cachedBoard(roleID), nil
	}
	unlock, err := s.lockMapping(ctx)
	if err != nil {
		return client.Board{}, err
	}
	defer unlock()
	role, err := s.database.HeraRole(roleID)
	if errors.Is(err, db.ErrHeraNotFound) || (err == nil && (role.Kind != db.HeraKindCoordinator || role.ArchivedAt != nil)) {
		return client.Board{}, fmt.Errorf("%w: role %d: not an active coordinator, so it has no board", db.ErrHeraBoardInvalid, roleID)
	}
	if err != nil {
		return client.Board{}, err
	}
	orch, err := s.database.HeraOrchestrator(role.OrchestratorID)
	if err != nil {
		return client.Board{}, err
	}
	if err := s.loadBoardsLocked(ctx); err != nil {
		return client.Board{}, err
	}
	return s.ensureBoardLocked(ctx, roleID, roleKey(roleID, orch.SoloTaskID != ""))
}

func (s *takkStore) ensureBoardLocked(ctx context.Context, roleID int64, key string) (client.Board, error) {
	b := s.cachedBoard(roleID)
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
	s.cacheBoard(roleID, b)
	if !s.configured[b.ID] {
		if err := s.enableTaskKind(ctx, b.ID); err != nil {
			return client.Board{}, err
		}
		s.configured[b.ID] = true
	}
	return b, nil
}

func (s *takkStore) enableTaskKind(ctx context.Context, boardID int64) error {
	settings, err := s.client.GetBoardSettings(ctx, boardID)
	if err != nil {
		return unavailable("get board kinds", err)
	}
	// Human relays and Decide tickets are both scoped to board membership.
	// Set membership first so a failed setup can retry before enabling Tasks.
	if err := s.client.SetMembership(ctx, boardID, s.humanID, true); err != nil {
		return unavailable("grant human board membership", err)
	}
	for _, kind := range settings.Kinds {
		if kind == takkTaskKind {
			return nil
		}
	}
	// GET returns the configured list, including kinds the human turned off, so
	// appending keeps them. Writing the list gives the board its OWN list: it no
	// longer follows kinds the human adds in Settings (see board-service gotchas).
	settings.Kinds = append(settings.Kinds, takkTaskKind)
	if _, err := s.client.SetBoardSettings(ctx, boardID, settings); err != nil {
		return unavailable("enable Task kind", err)
	}
	return nil
}

// SyncNavigation projects the canonical, parent-first rail navigation onto
// Takk. The caller includes visible standalone task owners in navigation.
func (s *takkStore) SyncNavigation(ctx context.Context, navigation []heramodel.BoardCoordinator) error {
	ctx, cancel := boardContext(ctx)
	defer cancel()
	return s.syncNavigation(ctx, navigation, true)
}

// RefreshDecideNavigation updates boards that already exist without creating
// empty boards in response to browser traffic.
func (s *takkStore) RefreshDecideNavigation(ctx context.Context, navigation []heramodel.BoardCoordinator) error {
	ctx, cancel := boardContext(ctx)
	defer cancel()
	return s.syncNavigation(ctx, navigation, false)
}

func (s *takkStore) syncNavigation(ctx context.Context, navigation []heramodel.BoardCoordinator, provision bool) error {
	unlock, err := s.lockMapping(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.loadBoardsLocked(ctx); err != nil {
		return err
	}
	visible := make(map[int64]int64, len(navigation))
	for order, row := range navigation {
		b := s.cachedBoard(row.RoleID)
		if provision {
			b, err = s.ensureBoardLocked(ctx, row.RoleID, roleKey(row.RoleID, row.OwnerKind == "task"))
			if err != nil {
				return err
			}
		}
		if b.ID == 0 {
			continue
		}
		var parentID int64
		if row.ParentRoleID != nil {
			parentID = visible[*row.ParentRoleID]
			if parentID == 0 && provision {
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
	var hidden []int64
	s.boardsMu.RLock()
	for role := range s.boards {
		if visible[role] == 0 {
			hidden = append(hidden, role)
		}
	}
	s.boardsMu.RUnlock()
	slices.Sort(hidden)
	for _, role := range hidden {
		b := s.cachedBoard(role)
		if !b.Hidden || b.ParentBoardID != 0 {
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
	s.cacheBoard(role, updated)
	uxlog.Log("[board] Takk navigation role=%d board=%d parent=%d hidden=%v", role, b.ID, parent, hidden)
	return nil
}
