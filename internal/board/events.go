package board

import (
	"context"
	"time"

	"github.com/argus-foundry/argus/internal/uxlog"
)

type boardChange struct {
	itemID int64
	op     string
}

// emitChanges publishes the post-commit unread count for a batch.
func (s *takkStore) emitChanges(ctx context.Context, roleID int64, changes ...boardChange) {
	if len(changes) == 0 {
		return
	}
	count, _, err := s.boardUnread(ctx, roleID)
	if err != nil {
		uxlog.Log("[board] Takk event unread count failed role=%d: %v", roleID, err)
		return
	}
	for _, change := range changes {
		s.database.PublishHeraBoardChanged(roleID, change.itemID, change.op, count)
	}
}

type responseEventKey struct {
	boardID  int64
	actionID string
}

// claimResponseEvent lets the REST mutation or the notice drain publish the
// response event. Bound memory even when the service keeps old notices.
func (s *takkStore) claimResponseEvent(boardID int64, actionID string) bool {
	s.eventMu.Lock()
	defer s.eventMu.Unlock()
	key := responseEventKey{boardID, actionID}
	if _, exists := s.responseEvents[key]; exists {
		return false
	}
	if len(s.responseEvents) >= 4096 {
		oldest, first := time.Time{}, true
		var candidate responseEventKey
		for event, at := range s.responseEvents {
			if first || at.Before(oldest) {
				candidate, oldest, first = event, at, false
			}
		}
		delete(s.responseEvents, candidate)
	}
	s.responseEvents[key] = time.Now()
	return true
}
