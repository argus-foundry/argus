package board

import (
	"context"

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
