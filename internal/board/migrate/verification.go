package migrate

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/takk/client"
)

// The marker keeps verified ownership even when the legacy FK cascade removes
// a source item. Takk retires deleted IDs and never allocates an imported ID
// again, so a verified ID on the same board still has its original fingerprint.
type importedItem struct {
	RoleID        int64 `json:"role_id"`
	SourceDeleted bool  `json:"source_deleted,omitempty"`
}

type migrationCounts struct {
	Report
	Imported map[int64]importedItem `json:"imported,omitempty"`
	Verified bool                   `json:"verified,omitempty"`
}

func recordedImports(marker db.BoardMigrationMarker) (map[int64]importedItem, error) {
	if len(marker.Counts) == 0 {
		return nil, nil
	}
	var counts migrationCounts
	if err := json.Unmarshal(marker.Counts, &counts); err != nil {
		return nil, fmt.Errorf("decode migration counts: %w", err)
	}
	if counts.Verified && counts.Imported == nil {
		counts.Imported = make(map[int64]importedItem)
	}
	return counts.Imported, nil
}

func updatedImports(previous map[int64]importedItem, items []db.LegacyBoardItem) (map[int64]importedItem, []int64) {
	next := make(map[int64]importedItem, len(previous)+len(items))
	for _, item := range items {
		next[item.ID] = importedItem{RoleID: item.RoleID}
	}
	var deleted []int64
	for id, record := range previous {
		if _, retained := next[id]; retained {
			continue
		}
		if !record.SourceDeleted {
			deleted = append(deleted, id)
		}
		record.SourceDeleted = true
		next[id] = record
	}
	slices.Sort(deleted)
	return next, deleted
}

type targetVerification struct {
	previous map[int64]importedItem
	totals   map[int64]map[string]Counts
	roles    map[int64]int64
	deleted  int
	native   int
}

func (v *targetVerification) count(i client.Item) {
	kinds := v.totals[i.BoardID]
	if kinds == nil {
		kinds = make(map[string]Counts)
		v.totals[i.BoardID] = kinds
	}
	c := kinds[i.Kind]
	switch {
	case i.Terminal:
		c.Resolved++
	case i.DeferredAt != nil:
		c.Deferred++
	default:
		c.Open++
	}
	kinds[i.Kind] = c
}

func (v *targetVerification) verify(ctx context.Context, conn *client.Client) error {
	boards := make(map[int64]client.Board, len(v.totals))
	var report Report
	for _, id := range slices.Sorted(maps.Keys(v.totals)) {
		role := v.roles[id]
		boards[role] = client.Board{ID: id}
		report.Boards = append(report.Boards, BoardCounts{RoleID: role, ByKind: v.totals[id]})
	}
	return verifyCounts(ctx, conn, boards, report)
}
