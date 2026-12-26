package board

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
	"golang.org/x/sync/errgroup"
)

// TUIStore connects to the daemon-owned service. The daemon already owns
// migration, publishing kind definitions and draining notices.
type TUIStore struct {
	Store
	takk *takkStore
}

func OpenTUI(ctx context.Context, database *db.DB, cfg config.BoardConfig) (*TUIStore, error) {
	target := takkconn.MigrationTarget(cfg, takkconn.DataDir())
	marker, err := database.BoardMigrationStatus(ctx, target)
	if err != nil {
		return nil, boardUnavailable("read migration status", err)
	}
	if !marker.Done {
		return nil, boardUnavailable("migration", errors.New("legacy board migration has not been verified"))
	}
	conn, endpoint, err := takkconn.OpenWithEndpoint(cfg)
	if err != nil {
		return nil, boardUnavailable("connect", err)
	}
	s := newTakkStore(database, conn, endpoint.HumanID)
	return &TUIStore{Store: s, takk: s}, nil
}

// TUISnapshot is immutable after publication. Items returns an independently
// sortable slice whose elements are shared and must not be modified.
type TUISnapshot struct {
	cursor   string
	byRole   map[int64]tuiBoard
	revision uint64
}

type tuiBoard struct {
	id      int64
	items   []*db.HeraBoardItem
	expires time.Time
}

func (s *TUISnapshot) Items(role int64) ([]*db.HeraBoardItem, error) {
	if s == nil {
		return nil, ErrBoardUnavailable
	}
	return slices.Clone(s.byRole[role].items), nil
}

func (s *TUISnapshot) Revision() uint64 {
	if s == nil {
		return 0
	}
	return s.revision
}

// Refresh advances the event cursor only after all affected boards have been
// read. The normal idle path is one bounded cross-board events request.
func (s *TUIStore) Refresh(ctx context.Context, previous *TUISnapshot) (*TUISnapshot, error) {
	full := previous == nil
	changed := make(map[int64]bool)
	var cursor string
	if full {
		requestCtx, cancel := boardContext(ctx)
		head, err := s.takk.client.EventsHead(requestCtx, client.EventsHeadQuery{})
		cancel()
		if err != nil {
			return nil, boardUnavailable("read TUI board event head", err)
		}
		cursor = head.Cursor
	} else {
		cursor = previous.cursor
		now := time.Now()
		for _, b := range previous.byRole {
			if !b.expires.IsZero() && now.After(b.expires) {
				changed[b.id] = true
			}
		}
		for {
			requestCtx, cancel := boardContext(ctx)
			page, err := s.takk.client.Events(requestCtx, client.EventsQuery{Cursor: cursor, Limit: 100})
			cancel()
			if err != nil {
				return nil, boardUnavailable("read TUI board changes", err)
			}
			cursor = page.Cursor
			full = page.Resnapshot
			for _, event := range page.Events {
				changed[event.BoardID] = true
			}
			if full || !page.More {
				break
			}
		}
	}
	if !full && len(changed) == 0 {
		return previous, nil
	}
	// A just-created board can deliver its first event before the normal
	// mapping TTL expires. Read the mapping after the cursor on this path.
	boards, _, err := s.takk.fetchBoardMapping(ctx)
	if err != nil {
		return nil, err
	}
	requestCtx, cancel := boardContext(ctx)
	counts, err := s.takk.client.BoardCounts(requestCtx, nil)
	cancel()
	if err != nil {
		return nil, boardUnavailable("count TUI boards", err)
	}
	next := &TUISnapshot{cursor: cursor, revision: 1, byRole: make(map[int64]tuiBoard)}
	if !full {
		next.byRole = maps.Clone(previous.byRole)
	}
	// Keep finished Tasks and human history even on boards with no open work.
	populated := make(map[int64]client.BoardCount, len(counts.Boards))
	for _, count := range counts.Boards {
		if count.Open+count.Closed+count.Deferred+count.Returned > 0 {
			populated[count.BoardID] = count
		}
	}
	for role, b := range next.byRole {
		if boards[role].ID != b.id || populated[b.id].BoardID == 0 {
			delete(next.byRole, role)
		}
	}
	type result struct {
		role int64
		tuiBoard
	}
	results := make(chan result, len(boards))
	group, readCtx := errgroup.WithContext(ctx)
	group.SetLimit(8)
	for role, b := range boards {
		if readCtx.Err() != nil {
			break
		}
		count := populated[b.ID]
		if count.BoardID == 0 || (!full && !changed[b.ID] && next.byRole[role].id == b.ID) {
			continue
		}
		group.Go(func() error {
			items, err := s.takk.readTUIItems(readCtx, b, role, count)
			if err != nil {
				return err
			}
			entry := tuiBoard{id: b.ID, items: tuiItems(items)}
			for _, item := range entry.items {
				if item.Task == nil || item.Resolved || !item.Task.Evidence.Fresh || item.Task.Evidence.ObservedAt == nil {
					continue
				}
				until := item.Task.Evidence.ObservedAt.Add(db.HeraBoardTaskPRFreshness)
				if entry.expires.IsZero() || until.Before(entry.expires) {
					entry.expires = until
				}
			}
			results <- result{role, entry}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, boardUnavailable("read TUI snapshot", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	close(results)
	for entry := range results {
		next.byRole[entry.role] = entry.tuiBoard
	}
	if previous != nil {
		next.revision = previous.revision
		if !reflect.DeepEqual(next.byRole, previous.byRole) {
			next.revision++
		}
	}
	uxlog.Log("[board] TUI snapshot boards=%d changed=%d revision=%d", len(next.byRole), len(changed), next.revision)
	return next, nil
}

// readTUIItems preserves all finished Tasks but bounds the human history at
// the server. The shared counts let empty sections skip their list calls.
func (s *takkStore) readTUIItems(ctx context.Context, b client.Board, role int64, count client.BoardCount) ([]*db.HeraBoardItem, error) {
	var items []*db.HeraBoardItem
	if count.Open+count.Deferred+count.Returned > 0 {
		// Keep locally resolved approval rows until their Takk close job
		// reaches the service. They are still open in the wire projection.
		open, err := s.listPages(ctx, b, role, client.ListFilter{}, boardListOptions{keepProjectedClosed: true})
		if err != nil {
			return nil, err
		}
		items = open
	}
	var closed []*db.HeraBoardItem
	finishedTasks := count.ByKind[takkTaskKind].Closed
	if count.Closed > finishedTasks {
		history, err := s.listPages(ctx, b, role, client.ListFilter{
			Order: client.OrderRecentTerminal, ExcludeKind: takkTaskKind, Limit: 8,
		}, boardListOptions{firstPageOnly: true})
		if err != nil {
			return nil, err
		}
		closed = history
	}
	if finishedTasks > 0 {
		finished, err := s.list(ctx, b, role, client.ListFilter{
			Order: client.OrderRecentTerminal, Kind: takkTaskKind,
		})
		if err != nil {
			return nil, err
		}
		closed = append(closed, finished...)
	}
	// A response can land between the open and history requests. Keep the
	// finished projection when both requests returned the same item.
	if len(closed) > 0 {
		finishedIDs := make(map[int64]bool, len(closed))
		for _, item := range closed {
			finishedIDs[item.ID] = true
		}
		items = slices.DeleteFunc(items, func(item *db.HeraBoardItem) bool { return finishedIDs[item.ID] })
	}
	return append(items, closed...), nil
}
