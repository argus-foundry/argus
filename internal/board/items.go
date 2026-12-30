package board

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

type fields = map[string]json.RawMessage

var errInvalidStoredTask = errors.New("invalid stored Task")

func field[T any](v fields, key string) (out T) {
	if raw := v[key]; raw != nil {
		if err := json.Unmarshal(raw, &out); err != nil {
			uxlog.Log("[board] Takk preset field decode failed field=%s: %v", key, err)
		}
	}
	return out
}

func projectItem(roleID int64, wire client.Item) (*db.HeraBoardItem, error) {
	i := &db.HeraBoardItem{
		ID: wire.ID, RoleID: roleID, Kind: wire.Kind, Subject: wire.Subject, Body: wire.Body,
		CreatedAt: wire.CreatedAt, UpdatedAt: wire.UpdatedAt, Read: wire.Read,
		DeferredAt: wire.DeferredAt, StartedAt: wire.StartedAt, Resolved: wire.Terminal,
		Blocking: field[bool](wire.Fields, "blocking"), Trigger: field[string](wire.Fields, "trigger"),
		TriggerPending: field[bool](wire.Fields, "trigger_pending"), Command: field[string](wire.Fields, "command"),
		Structured:     field[*db.HeraBoardStructure](wire.Fields, "options"),
		ResolutionNote: wire.Note, ResolutionChoice: wire.Choice,
	}
	if sb := wire.SentBack; sb != nil && !wire.Terminal {
		i.SentBack = &db.HeraBoardSentBack{
			By: sb.By, Note: sb.Note, Annotations: annotationsFromTakk(sb.Annotations),
			Images: len(sb.AttachmentIDs), At: sb.At,
		}
	}
	if wire.Terminal {
		i.ResolvedBy = resolvedBy(wire)
		// The Takk action preset records done for task-archive closure.
		// Argus projects the archive outcome as dropped.
		if wire.Note == "Task archived" && i.ResolvedBy == "agent" {
			i.ResolvedBy, i.Read = "task_archive", true
			i.ResolutionChoice = "dropped"
			if i.Kind == "fyi" {
				i.ResolutionChoice = "dismissed"
			}
		}
		switch wire.Kind {
		case "action", "todo", takkTaskKind:
			if i.ResolutionChoice == "" {
				i.ResolutionChoice = wire.Outcome
			}
			// Takk withdraws a sent-back item with dismiss; Argus calls
			// every "closed, not done" work outcome dropped.
			if wire.Kind != takkTaskKind && i.ResolutionChoice == "dismiss" {
				i.ResolutionChoice = "dropped"
			}
		}
	}
	if wire.Kind == takkTaskKind {
		i.Kind = db.HeraBoardKindTask
		if err := projectTask(i, wire); err != nil {
			return nil, unavailable("decode Task", fmt.Errorf("%w: %w", errInvalidStoredTask, err))
		}
	}
	i.Blocker = i.IsBlocker()
	return i, nil
}

const boardNotePrefix = "[Argus dismissal note] "

func (s *takkStore) projectNote(roleID int64, wire client.Item) (*db.HeraBoardItem, error) {
	item, err := projectItem(roleID, wire)
	if err == nil {
		_, item.KindQuiet = s.quietKinds.Load(kindVersion{wire.Kind, wire.KindVersion})
		item.Blocker = item.IsBlocker()
	}
	if err != nil || !strings.HasPrefix(item.ResolutionNote, boardNotePrefix) {
		return item, err
	}
	item.ResolutionNote, err = s.database.BoardNote(roleID, item.ID, item.ResolutionNote)
	return item, err
}

func (s *takkStore) item(ctx context.Context, roleID, id int64) (client.Item, error) {
	b, err := s.roleBoard(ctx, roleID, false)
	if err != nil {
		return client.Item{}, err
	}
	if b.ID == 0 {
		return client.Item{}, db.ErrHeraBoardNotFound
	}
	i, err := s.client.GetItem(ctx, id)
	if err != nil {
		return client.Item{}, itemError("get item", err)
	}
	if i.BoardID != b.ID {
		return client.Item{}, db.ErrHeraBoardNotFound
	}
	return i, nil
}

func (s *takkStore) list(ctx context.Context, b client.Board, roleID int64, filter client.ListFilter) ([]*db.HeraBoardItem, error) {
	return s.listPages(ctx, b, roleID, filter, boardListOptions{})
}

type kindVersion struct {
	key     string
	version int
}

type boardListOptions struct {
	firstPageOnly       bool
	keepProjectedClosed bool
}

func (s *takkStore) listPages(ctx context.Context, b client.Board, roleID int64, filter client.ListFilter, options boardListOptions) ([]*db.HeraBoardItem, error) {
	items := make([]*db.HeraBoardItem, 0)
	if b.ID == 0 {
		return items, nil
	}
	approvals, err := s.database.ResidentApprovalBoardStates(roleID)
	if err != nil {
		return nil, err
	}
	filter.IncludeDeferred = true
	// Definitions say which custom kinds are quiet, and so never block.
	filter.IncludeDefinitions = true
	for {
		requestCtx, cancel := boardContext(ctx)
		page, err := s.client.ListItems(requestCtx, b.ID, filter)
		cancel()
		if err != nil {
			return nil, unavailable("list board items", err)
		}
		for _, k := range page.Definitions {
			if k.Quiet {
				s.quietKinds.Store(kindVersion{k.Key, k.Version}, true)
			}
		}
		for _, wire := range page.Items {
			i, err := s.projectNote(roleID, wire)
			if err != nil {
				return nil, err
			}
			projectApproval(i, approvals[i.ID])
			if filter.IncludeClosed || filter.Order == client.OrderRecentTerminal || options.keepProjectedClosed || !i.Resolved {
				items = append(items, i)
			}
		}
		if options.firstPageOnly || (page.NextID == 0 && page.NextPageCursor == "") {
			break
		}
		filter.AfterID = page.NextID
		filter.PageCursor = page.NextPageCursor
	}
	uxlog.Log("[board] Takk list role=%d board=%d count=%d", roleID, b.ID, len(items))
	return items, nil
}

func (s *takkStore) listRole(roleID int64, closed bool) ([]*db.HeraBoardItem, error) {
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	return s.listRoleInContext(ctx, roleID, closed)
}

func (s *takkStore) listRoleInContext(ctx context.Context, roleID int64, closed bool) ([]*db.HeraBoardItem, error) {
	b, err := s.roleBoard(ctx, roleID, false)
	if err != nil {
		return nil, err
	}
	return s.list(ctx, b, roleID, client.ListFilter{IncludeClosed: closed})
}

func listRank(i *db.HeraBoardItem, tui bool) int {
	switch {
	case (tui || !i.Resolved) && i.Kind == "action" && i.Blocking && i.SentBack == nil:
		return 0
	case i.TriggerPending || i.Kind == "todo" || i.Kind == db.HeraBoardKindTask:
		return 2
	default:
		return 1
	}
}

func sortItems(items []*db.HeraBoardItem, tui bool) {
	slices.SortFunc(items, func(a, b *db.HeraBoardItem) int {
		if tui && a.Resolved != b.Resolved {
			if a.Resolved {
				return 1
			}
			return -1
		}
		if order := cmp.Compare(listRank(a, tui), listRank(b, tui)); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})
}

func (s *takkStore) ListHeraBoardItems(roleID int64, includeResolved bool) ([]*db.HeraBoardItem, error) {
	items, err := s.listRole(roleID, includeResolved)
	sortItems(items, false)
	return items, err
}

func (s *takkStore) ListHeraBoardDecideItems(roleID int64, includeFinishedTasks bool) ([]*db.HeraBoardItem, error) {
	items, err := s.listRole(roleID, includeFinishedTasks)
	items = slices.DeleteFunc(items, func(i *db.HeraBoardItem) bool { return i.Resolved && i.Kind != db.HeraBoardKindTask })
	sortItems(items, false)
	return items, err
}

func (s *takkStore) ListHeraBoardItemsForTUI(roleID int64) ([]*db.HeraBoardItem, error) {
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	b, err := s.roleBoard(ctx, roleID, false)
	if err != nil || b.ID == 0 {
		return nil, err
	}
	counts, err := s.client.BoardCounts(ctx, []int64{b.ID})
	if err != nil {
		return nil, unavailable("count TUI board items", err)
	}
	if len(counts.Boards) == 0 {
		return nil, nil
	}
	items, err := s.readTUIItems(ctx, b, roleID, counts.Boards[0])
	return tuiItems(items), err
}

func tuiItems(items []*db.HeraBoardItem) []*db.HeraBoardItem {
	history := make([]*db.HeraBoardItem, 0)
	for _, i := range items {
		if i.Resolved && i.Kind != db.HeraBoardKindTask {
			history = append(history, i)
		}
	}
	if len(history) > 8 {
		slices.SortFunc(history, func(a, b *db.HeraBoardItem) int {
			if order := b.UpdatedAt.Compare(a.UpdatedAt); order != 0 {
				return order
			}
			return cmp.Compare(b.ID, a.ID)
		})
		cutoff := history[7]
		items = slices.DeleteFunc(items, func(i *db.HeraBoardItem) bool {
			return i.Resolved && i.Kind != db.HeraBoardKindTask &&
				(i.UpdatedAt.Before(cutoff.UpdatedAt) || i.UpdatedAt.Equal(cutoff.UpdatedAt) && i.ID < cutoff.ID)
		})
	}
	sortItems(items, true)
	return items
}

func (s *takkStore) HeraBoardUnread(roleID int64) (int, string, error) {
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	return s.boardUnread(ctx, roleID)
}

func (s *takkStore) boardUnread(ctx context.Context, roleID int64) (int, string, error) {
	items, err := s.listRoleInContext(ctx, roleID, false)
	if err != nil {
		return 0, "", err
	}
	count, subject := attentionItems(items)
	s.cacheAttention(roleID, count, subject, attentionLevel(items), db.CountHeraBoardBlockers(items))
	return count, subject, nil
}

func attentionItems(items []*db.HeraBoardItem) (int, string) {
	var first *db.HeraBoardItem
	count := 0
	for _, i := range items {
		if !i.AttentionUnread() {
			continue
		}
		count++
		if first == nil || unreadBefore(i, first) {
			first = i
		}
	}
	if first == nil {
		return 0, ""
	}
	return count, first.Subject
}

func attentionLevel(items []*db.HeraBoardItem) heramodel.BoardLevel {
	level := heramodel.BoardLevelNone
	for _, i := range items {
		level = max(level, heramodel.BoardItemLevel(i))
	}
	return level
}

func unreadBefore(a, b *db.HeraBoardItem) bool {
	if x, y := a.Kind == "action" && a.Blocking && a.SentBack == nil, b.Kind == "action" && b.Blocking && b.SentBack == nil; x != y {
		return x
	}
	return a.UpdatedAt.After(b.UpdatedAt) || (a.UpdatedAt.Equal(b.UpdatedAt) && a.ID > b.ID)
}

func (s *takkStore) boardSnapshot(ctx context.Context, includeAliases bool) (map[int64]client.Board, error) {
	if err := s.reloadBoards(ctx); err != nil {
		return nil, err
	}
	s.boardsMu.RLock()
	defer s.boardsMu.RUnlock()
	out := make(map[int64]client.Board, len(s.boards))
	for _, b := range s.boards {
		out[b.ID] = b
	}
	if includeAliases {
		for id, b := range s.aliases {
			out[id] = b
		}
	}
	return out, nil
}

func (s *takkStore) HeraBoardOpenCounts() (map[int64]db.HeraBoardKindCounts, error) {
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	boards, err := s.boardSnapshot(ctx, false)
	if err != nil {
		return nil, err
	}
	snapshot, err := s.client.BoardCounts(ctx, nil)
	if err != nil {
		return nil, unavailable("count boards", err)
	}
	counts := make(map[int64]db.HeraBoardKindCounts)
	for _, c := range snapshot.Boards {
		b, known := boards[c.BoardID]
		if !known || c.Open+c.Deferred+c.Returned == 0 {
			continue
		}
		role, _ := RoleForExternalKey(b.ExternalKey)
		task := c.ByKind[takkTaskKind]
		kinds := db.HeraBoardKindCounts{
			Decisions: c.ByKind["decision"].Open, FYIs: c.ByKind["fyi"].Open,
			Actions: c.ByKind["action"].Open, Todos: c.ByKind["todo"].Open,
			Tasks: task.Open + task.Deferred + task.Returned, Deferred: c.Deferred, Returned: c.Returned, ReadyActions: c.ByKind["action"].Ready,
		}
		counts[role] = kinds
	}
	return counts, nil
}

func (s *takkStore) ReadHeraBoardItem(roleID, id int64) error {
	_, err := s.setAttention(roleID, id, nil, true, nil)
	return err
}

func (s *takkStore) ReadHeraBoardItemAt(roleID, id int64, expected time.Time) error {
	_, err := s.setAttention(roleID, id, &expected, true, nil)
	if errors.Is(err, db.ErrHeraBoardNotFound) || errors.Is(err, db.ErrHeraBoardResolved) || errors.Is(err, db.ErrHeraBoardConflict) {
		return nil
	}
	return err
}

func (s *takkStore) SetHeraBoardItemRead(roleID, id int64, read bool, expected time.Time) (*db.HeraBoardItem, int, error) {
	return s.attentionWithCount(roleID, id, expected, read, nil)
}

func (s *takkStore) SetHeraBoardItemDeferred(roleID, id int64, deferred bool, expected time.Time) (*db.HeraBoardItem, int, error) {
	return s.attentionWithCount(roleID, id, expected, false, &deferred)
}

func (s *takkStore) attentionWithCount(roleID, id int64, expected time.Time, read bool, deferred *bool) (*db.HeraBoardItem, int, error) {
	if expected.IsZero() {
		return nil, 0, fmt.Errorf("%w: expected_updated_at: required", db.ErrHeraBoardInvalid)
	}
	i, err := s.setAttention(roleID, id, &expected, read, deferred)
	if err != nil {
		return nil, 0, err
	}
	n, _, err := s.HeraBoardUnread(roleID)
	return i, n, err
}

func (s *takkStore) setAttention(roleID, id int64, expected *time.Time, read bool, deferred *bool) (*db.HeraBoardItem, error) {
	ctx, cancel := boardContext(context.Background())
	defer cancel()
	i, err := s.item(ctx, roleID, id)
	if err != nil {
		return nil, err
	}
	if i.Kind == takkTaskKind {
		return nil, fmt.Errorf("%w: item %d: a task has no read or deferred state", db.ErrHeraBoardInvalid, id)
	}
	if i.Terminal {
		if expected == nil {
			return nil, db.ErrHeraBoardNotFound
		}
		return nil, db.ErrHeraBoardResolved
	}
	if expected != nil && !expected.Equal(i.UpdatedAt) {
		return nil, db.ErrHeraBoardConflict
	}
	p := client.AttentionRequest{ExpectedRevision: i.Revision, Deferred: deferred, AsHuman: s.humanID}
	if p.Deferred == nil {
		p.Read = &read
	}
	before := i
	i, err = s.client.SetAttention(ctx, id, p)
	if err != nil {
		return nil, itemError("set item attention", err)
	}
	if before.Read != i.Read {
		s.emitChanges(ctx, roleID, boardChange{id, "read_state"})
	}
	if (before.DeferredAt == nil) != (i.DeferredAt == nil) {
		s.emitChanges(ctx, roleID, boardChange{id, "deferred"})
	}
	return s.projectOwnedItem(roleID, i)
}

func presetFields(kind string, prior *db.HeraBoardItem, p db.HeraBoardMetadataPatch, structure []*db.HeraBoardStructure) (fields, error) {
	if p.Task != nil {
		return nil, fmt.Errorf("%w: task: only kind task takes task fields, not kind %q", db.ErrHeraBoardInvalid, kind)
	}
	sameKind := prior != nil && prior.Kind == kind
	var next *db.HeraBoardStructure
	if sameKind {
		next = prior.Structured
	}
	if len(structure) > 0 {
		next = structure[0]
	}
	raw, err := db.EncodeBoardStructure(kind, next)
	if err != nil {
		return nil, err
	}
	m, err := db.MergeBoardWorkMetadata(kind, prior, p)
	if err != nil {
		return nil, err
	}
	out := make(fields)
	switch kind {
	case "decision":
		if sameKind {
			old, _ := db.EncodeBoardStructure(kind, prior.Structured)
			if raw == old {
				break
			}
		}
		if raw != "" {
			out["options"] = json.RawMessage(raw)
		} else if sameKind {
			out["options"] = json.RawMessage("null")
		}
	case "action":
		if !sameKind || m.Blocking != prior.Blocking {
			out["blocking"] = jsonValue(m.Blocking)
		}
		if !sameKind || m.Command != prior.Command {
			out["command"] = jsonValue(m.Command)
		}
		fallthrough
	case "todo":
		// An imported preset can omit optional empty fields. Sending an
		// equivalent default would look like an authored edit to Takk.
		if !sameKind || m.Trigger != prior.Trigger {
			out["trigger"] = jsonValue(m.Trigger)
		}
		if !sameKind || m.TriggerPending != prior.TriggerPending {
			out["trigger_pending"] = jsonValue(m.TriggerPending)
		}
	}
	return out, nil
}

func jsonValue(value any) json.RawMessage {
	// All callers use fixed, JSON-serializable representations.
	raw, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Sprintf("encode Takk board field: %v", err))
	}
	return raw
}
