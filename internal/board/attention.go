package board

import (
	"context"
	"maps"

	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

type boardAttention struct {
	count    int
	subject  string
	level    heramodel.BoardLevel
	blockers int
}

// HeraBoardRailUnread is a memory-only read for REST roster and bridge polls.
// The notification tick refreshes the snapshot for native Takk changes.
func (s *takkStore) HeraBoardRailUnread(roleID int64) (int, string, error) {
	s.attentionMu.RLock()
	defer s.attentionMu.RUnlock()
	n := s.attention[roleID]
	return n.count, n.subject, s.attentionErr
}

// HeraBoardRailLevel is the cached urgency of a coordinator's unread attention,
// graded like the TUI rail envelope. Memory-only, like HeraBoardRailUnread.
func (s *takkStore) HeraBoardRailLevel(roleID int64) heramodel.BoardLevel {
	s.attentionMu.RLock()
	defer s.attentionMu.RUnlock()
	return s.attention[roleID].level
}

// HeraBoardRailBlockers is the cached number of blockers on a role's board,
// read or unread. Memory-only, like HeraBoardRailUnread.
func (s *takkStore) HeraBoardRailBlockers(roleID int64) int {
	s.attentionMu.RLock()
	defer s.attentionMu.RUnlock()
	return s.attention[roleID].blockers
}

func (s *takkStore) cacheAttention(roleID int64, count int, subject string, level heramodel.BoardLevel, blockers int) {
	s.attentionMu.Lock()
	defer s.attentionMu.Unlock()
	s.attention[roleID] = boardAttention{count, subject, level, blockers}
	s.attentionVersion++
}

func (s *takkStore) refreshAttention(ctx context.Context) {
	if !s.attentionRefresh.TryLock() {
		return
	}
	defer s.attentionRefresh.Unlock()
	ctx, cancel := boardContext(ctx)
	defer cancel()
	page, err := s.client.Events(ctx, client.EventsQuery{Cursor: s.attentionCursor, Limit: 100})
	if err != nil {
		s.attentionUnavailable(unavailable("read attention changes", err))
		return
	}
	full := s.attentionCursor == "" || page.Resnapshot
	if !full && len(page.Events) == 0 {
		s.attentionMu.Lock()
		s.attentionErr = nil
		s.attentionMu.Unlock()
		return
	}
	changed := make(map[int64]bool, len(page.Events))
	for _, event := range page.Events {
		changed[event.BoardID] = true
	}
	s.attentionMu.RLock()
	version := s.attentionVersion
	s.attentionMu.RUnlock()
	boards, err := s.boardSnapshot(ctx, false)
	next := make(map[int64]boardAttention, len(boards))
	if err == nil {
		for _, b := range boards {
			if !full && !changed[b.ID] {
				continue
			}
			role, _ := RoleForExternalKey(b.ExternalKey)
			items, listErr := s.list(ctx, b, role, client.ListFilter{})
			if listErr != nil {
				err = listErr
				break
			}
			count, subject := attentionItems(items)
			next[role] = boardAttention{count, subject, attentionLevel(items), db.CountHeraBoardBlockers(items)}
		}
	}
	if err != nil {
		s.attentionUnavailable(err)
		return
	}
	s.attentionMu.Lock()
	defer s.attentionMu.Unlock()
	if version == s.attentionVersion {
		s.attentionCursor = page.Cursor
		if full {
			s.attention = next
		} else {
			maps.Copy(s.attention, next)
		}
	}
	// A write raced the snapshot. Its own count is already cached and the
	// same event page will be retried.
	s.attentionErr = nil
}

func (s *takkStore) attentionUnavailable(err error) {
	s.attentionMu.Lock()
	defer s.attentionMu.Unlock()
	s.attentionErr = err
	uxlog.Log("[board] attention snapshot unavailable: %v", err)
}
