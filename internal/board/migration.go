package board

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/takk/client"
)

// PrepareLegacyBoards reuses the normal board mapping and provisions hidden
// historical owners (including archived coordinators) for the import.
func (s *takkStore) PrepareLegacyBoards(ctx context.Context, owners []db.LegacyBoardOwner, navigation []heramodel.BoardCoordinator) (map[int64]client.Board, error) {
	if err := s.syncNavigation(ctx, navigation, true); err != nil {
		return nil, err
	}
	unlock, err := s.lockMapping(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()

	visible := make(map[int64]bool, len(navigation))
	for _, row := range navigation {
		visible[row.RoleID] = true
	}
	boards := make(map[int64]client.Board, len(owners))
	for _, owner := range owners {
		b, err := s.ensureBoardLocked(ctx, owner.RoleID, roleKey(owner.RoleID, owner.Solo))
		if err != nil {
			return nil, fmt.Errorf("prepare role %d: %w", owner.RoleID, err)
		}
		if !visible[owner.RoleID] {
			if err := s.syncBoardMetadata(ctx, owner.RoleID, b, 0, b.SortOrder, owner.Title, true); err != nil {
				return nil, err
			}
		}
		boards[owner.RoleID] = s.cachedBoard(owner.RoleID)
	}
	return boards, nil
}

// HistoricalTaskFields adds the adapter's Task display fields while retaining
// the original authored data and evidence. A fixed projection time makes
// partial import retries independent of the wall clock.
func HistoricalTaskFields(data, evidence json.RawMessage, updated time.Time, resolved bool) (map[string]json.RawMessage, error) {
	task, err := db.ProjectStoredBoardTask(data, evidence, updated, resolved)
	if err != nil {
		return nil, err
	}
	f, err := taskFields(task, false)
	if err != nil {
		return nil, err
	}
	f["task_data"] = data
	if len(evidence) > 0 {
		f["task_observation"] = evidence
	}
	return f, nil
}
