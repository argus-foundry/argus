package tui

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
)

type takkBoardFeed struct {
	config   config.BoardConfig
	store    atomic.Pointer[board.TUIStore]
	snapshot atomic.Pointer[board.TUISnapshot]
	wake     chan struct{}
}

func (a *App) initBoardStore() {
	d, ok := a.db.(*db.DB)
	if !ok {
		return
	}
	if !d.Config().Board.BoardEnabled() {
		// [board] enabled = false: no feed to poll (it would reread the migration
		// marker every second forever) and no markers to raise.
		a.boardDisabled = true
		a.heraPage.UseBoardDisabled()
		uxlog.Log("[board] TUI board disabled in config")
		return
	}
	a.takkBoard = &takkBoardFeed{config: d.Config().Board, wake: make(chan struct{}, 1)}
	a.heraPage.UseBoardSnapshots()
}

func (a *App) withBoardStore(fn func(board.Store) error) error {
	if a.boardDisabled {
		return board.ErrBoardDisabled
	}
	if a.takkBoard != nil {
		if store := a.takkBoard.store.Load(); store != nil {
			return fn(store)
		}
		return board.ErrBoardUnavailable
	}
	return board.ErrBoardUnavailable
}

func (a *App) readBoardItems(roleID int64) ([]*db.HeraBoardItem, error) {
	if a.boardDisabled {
		return nil, board.ErrBoardDisabled
	}
	if a.takkBoard != nil {
		return a.takkBoard.snapshot.Load().Items(roleID)
	}
	return nil, board.ErrBoardUnavailable
}

// refreshBoardAfterMutation is called on the UI goroutine. Takk's event cursor
// reports the change, so a mutation only wakes the poller.
func (a *App) refreshBoardAfterMutation() {
	if a.takkBoard == nil {
		return
	}
	select {
	case a.takkBoard.wake <- struct{}{}:
	default:
	}
}

func (a *App) startTakkBoardFeed() context.CancelFunc {
	ctx, cancel := context.WithCancel(context.Background())
	if a.takkBoard != nil {
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			a.runTakkBoardFeed(ctx, a.db.(*db.DB), ticker.C)
		}()
	}
	return cancel
}

// The feed has one owner and publishes immutable snapshots. Reopen discovery
// after a failure so a bounced daemon can advertise a fresh listener.
func (a *App) runTakkBoardFeed(ctx context.Context, database *db.DB, ticks <-chan time.Time) {
	feed := a.takkBoard
	var source *board.TUIStore
	var previous *board.TUISnapshot
	var offline bool
	for ctx.Err() == nil {
		var err error
		if source == nil {
			source, err = board.OpenTUI(ctx, database, feed.config)
		}
		var next *board.TUISnapshot
		if err == nil {
			next, err = source.Refresh(ctx, previous)
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if !offline {
				uxlog.Log("[board] TUI feed unavailable: %v", err)
			}
			source = nil
		} else if offline {
			uxlog.Log("[board] TUI feed recovered")
		}
		offline = err != nil
		feed.store.Store(source)
		if next.Revision() != previous.Revision() {
			feed.snapshot.Store(next)
			a.tapp.QueueUpdateDraw(func() {
				a.heraPage.SetBoardSnapshot(next)
				// Ctrl+G uses the Projects rail even while the Tasks tab
				// or a fullscreen agent is visible.
				a.heraPage.RefreshBoardSnapshot()
				a.reapplyTaskBoard()
			})
		}
		previous = next
		select {
		case <-ctx.Done():
			return
		case <-ticks:
		case <-feed.wake:
		}
	}
}
