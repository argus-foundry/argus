package board

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

type fields = map[string]json.RawMessage

func field[T any](v fields, key string) (out T) {
	if raw := v[key]; raw != nil {
		// Takk validates preset types at the API boundary.
		_ = json.Unmarshal(raw, &out)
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
	if wire.Terminal {
		i.ResolvedBy = resolvedBy(wire)
		switch wire.Kind {
		case "action", "todo", takkTaskKind:
			i.ResolutionChoice = wire.Outcome
		}
	}
	if wire.Kind == takkTaskKind {
		i.Kind = db.HeraBoardKindTask
		if err := projectTask(i, wire); err != nil {
			return nil, unavailable("decode Task", err)
		}
	}
	return i, nil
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
	items := make([]*db.HeraBoardItem, 0)
	if b.ID == 0 {
		return items, nil
	}
	filter.IncludeDeferred = true
	for {
		page, err := s.client.ListItems(ctx, b.ID, filter)
		if err != nil {
			return nil, unavailable("list board items", err)
		}
		for _, wire := range page.Items {
			i, err := projectItem(roleID, wire)
			if err != nil {
				return nil, err
			}
			items = append(items, i)
		}
		if page.NextID == 0 {
			break
		}
		filter.AfterID = page.NextID
	}
	uxlog.Log("[board] Takk list role=%d board=%d count=%d", roleID, b.ID, len(items))
	return items, nil
}

func (s *takkStore) listRole(roleID int64, closed bool) ([]*db.HeraBoardItem, error) {
	ctx := context.Background()
	b, err := s.roleBoard(ctx, roleID, false)
	if err != nil {
		return nil, err
	}
	return s.list(ctx, b, roleID, client.ListFilter{IncludeClosed: closed})
}

func listRank(i *db.HeraBoardItem, tui bool) int {
	switch {
	case (tui || !i.Resolved) && i.Kind == "action" && i.Blocking:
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
	items, err := s.listRole(roleID, true)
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
	return items, err
}

func (s *takkStore) HeraBoardUnread(roleID int64) (int, string, error) {
	items, err := s.listRole(roleID, false)
	if err != nil {
		return 0, "", err
	}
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
		return 0, "", nil
	}
	return count, first.Subject, nil
}

func unreadBefore(a, b *db.HeraBoardItem) bool {
	if x, y := a.Kind == "action" && a.Blocking, b.Kind == "action" && b.Blocking; x != y {
		return x
	}
	return a.UpdatedAt.After(b.UpdatedAt) || (a.UpdatedAt.Equal(b.UpdatedAt) && a.ID > b.ID)
}

func (s *takkStore) boardSnapshot(ctx context.Context) (map[int64]client.Board, error) {
	s.boardsMu.Lock()
	defer s.boardsMu.Unlock()
	if err := s.loadBoardsLocked(ctx); err != nil {
		return nil, err
	}
	// Subsequent writes replace the live map or mutate its elements, so give
	// callers an owned snapshot before releasing the lock.
	out := make(map[int64]client.Board, len(s.boards))
	for _, b := range s.boards {
		out[b.ID] = b
	}
	return out, nil
}

func (s *takkStore) HeraBoardOpenCounts() (map[int64]db.HeraBoardKindCounts, error) {
	ctx := context.Background()
	boards, err := s.boardSnapshot(ctx)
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
		if !known || c.Open+c.Deferred == 0 {
			continue
		}
		role, _ := keyRole(b.ExternalKey)
		task := c.ByKind[takkTaskKind]
		kinds := db.HeraBoardKindCounts{
			Decisions: c.ByKind["decision"].Open, FYIs: c.ByKind["fyi"].Open,
			Actions: c.ByKind["action"].Open, Todos: c.ByKind["todo"].Open,
			Tasks: task.Open + task.Deferred, Deferred: c.Deferred, ReadyActions: c.ByKind["action"].Ready,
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
		return nil, 0, db.ErrHeraBoardInvalid
	}
	i, err := s.setAttention(roleID, id, &expected, read, deferred)
	if err != nil {
		return nil, 0, err
	}
	n, _, err := s.HeraBoardUnread(roleID)
	return i, n, err
}

func (s *takkStore) setAttention(roleID, id int64, expected *time.Time, read bool, deferred *bool) (*db.HeraBoardItem, error) {
	ctx := context.Background()
	i, err := s.item(ctx, roleID, id)
	if err != nil {
		return nil, err
	}
	if i.Kind == takkTaskKind {
		return nil, db.ErrHeraBoardInvalid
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
	p := client.AttentionRequest{ExpectedRevision: i.Revision, Deferred: deferred, AsHuman: humanPrincipal}
	if p.Deferred == nil {
		p.Read = &read
	}
	i, err = s.client.SetAttention(ctx, id, p)
	if err != nil {
		return nil, itemError("set item attention", err)
	}
	return projectItem(roleID, i)
}

func presetFields(kind string, prior *db.HeraBoardItem, p db.HeraBoardMetadataPatch, structure []*db.HeraBoardStructure) (fields, error) {
	if p.Task != nil {
		return nil, db.ErrHeraBoardInvalid
	}
	var next *db.HeraBoardStructure
	if prior != nil && prior.Kind == kind {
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
		if raw != "" {
			out["options"] = json.RawMessage(raw)
		} else if prior != nil && prior.Structured != nil && prior.Kind == kind {
			out["options"] = json.RawMessage("null")
		}
	case "action":
		out["blocking"] = jsonValue(m.Blocking)
		out["command"] = jsonValue(m.Command)
		fallthrough
	case "todo":
		out["trigger"] = jsonValue(m.Trigger)
		out["trigger_pending"] = jsonValue(m.TriggerPending)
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
