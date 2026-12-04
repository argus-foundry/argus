// Package migrate copies the legacy SQLite board history into Takk.
package migrate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/takk/client"
)

type Counts struct {
	Open     int `json:"open"`
	Deferred int `json:"deferred"`
	Resolved int `json:"resolved"`
}

type BoardCounts struct {
	RoleID int64             `json:"role_id"`
	Title  string            `json:"title"`
	ByKind map[string]Counts `json:"by_kind"`
}

type Report struct {
	Boards   []BoardCounts `json:"boards"`
	Items    int           `json:"items"`
	Receipts int           `json:"receipts"`
}

type source struct {
	snapshot db.LegacyBoardSnapshot
	receipts map[int64][]db.HeraBoardFYIActionReceipt
	report   Report
}

// Inspect reads and validates the source inventory without opening Takk or
// writing a marker.
func Inspect(ctx context.Context, database *db.DB) (Report, error) {
	src, err := readSource(ctx, database)
	return src.report, err
}

func readSource(ctx context.Context, database *db.DB) (source, error) {
	snapshot, err := database.ReadLegacyBoards(ctx)
	if err != nil {
		return source{}, fmt.Errorf("read Argus board snapshot: %w", err)
	}
	src := source{snapshot: snapshot, receipts: make(map[int64][]db.HeraBoardFYIActionReceipt),
		report: Report{Boards: make([]BoardCounts, 0, len(snapshot.Owners)), Items: len(snapshot.Items), Receipts: len(snapshot.Receipts)}}
	boardCounts := make(map[int64]map[string]Counts, len(snapshot.Owners))
	for _, owner := range snapshot.Owners {
		kinds := make(map[string]Counts)
		boardCounts[owner.RoleID] = kinds
		src.report.Boards = append(src.report.Boards, BoardCounts{RoleID: owner.RoleID, Title: owner.Title, ByKind: kinds})
	}
	items := make(map[int64]int64, len(snapshot.Items))
	for _, i := range snapshot.Items {
		kinds := boardCounts[i.RoleID]
		if kinds == nil {
			return source{}, fmt.Errorf("legacy item %d has no board owner (role %d)", i.ID, i.RoleID)
		}
		items[i.ID] = i.RoleID
		c := kinds[i.Kind]
		switch {
		case i.Resolved:
			c.Resolved++
		case i.DeferredAt != nil:
			c.Deferred++
		default:
			c.Open++
		}
		kinds[i.Kind] = c
	}
	for _, r := range snapshot.Receipts {
		if items[r.ItemID] != r.RoleID || r.Item == nil || r.Item.ID != r.ItemID || r.Item.RoleID != r.RoleID {
			return source{}, fmt.Errorf("legacy receipt %s has no matching snapshot for item %d on role %d", r.ActionID, r.ItemID, r.RoleID)
		}
		src.receipts[r.ItemID] = append(src.receipts[r.ItemID], r)
	}
	return src, nil
}

// Run imports and verifies the history, even if a prior run completed. The
// daemon skips Run when its target already has a successful marker.
func Run(ctx context.Context, database *db.DB, conn *client.Client, target, humanID string) (Report, error) {
	if humanID == "" {
		humanID = "argus-human"
	}
	src, err := readSource(ctx, database)
	if err == nil {
		err = src.run(ctx, database, conn, humanID)
	}
	return src.report, Record(ctx, database, target, src.report, err)
}

// Record saves a verified result or startup error. Use an independent bounded
// context to preserve diagnostics when a remote request timed out.
func Record(ctx context.Context, database *db.DB, target string, report Report, migrationErr error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	counts, err := json.Marshal(report)
	if err != nil {
		return errors.Join(migrationErr, err)
	}
	marker := db.BoardMigrationMarker{Done: migrationErr == nil, Counts: counts}
	if migrationErr != nil {
		marker.Error = migrationErr.Error()
		uxlog.Log("[board] migration failed: %v", migrationErr)
	} else {
		uxlog.Log("[board] migration verified boards=%d items=%d receipts=%d", len(report.Boards), report.Items, report.Receipts)
	}
	if err := database.SetBoardMigrationStatus(ctx, target, marker); err != nil {
		return errors.Join(migrationErr, fmt.Errorf("save board migration marker: %w", err))
	}
	return migrationErr
}

func (src source) run(ctx context.Context, database *db.DB, conn *client.Client, humanID string) error {
	navigation, err := boardNavigation(database)
	if err != nil {
		return fmt.Errorf("load migration board navigation: %w", err)
	}
	store, err := board.NewTakkStore(ctx, database, conn, humanID)
	if err != nil {
		return err
	}
	boards, err := store.PrepareLegacyBoards(ctx, src.snapshot.Owners, navigation)
	if err != nil {
		return err
	}
	items, err := src.items(ctx, conn, boards, humanID)
	if err != nil {
		return err
	}
	if err := checkTarget(ctx, conn, items); err != nil {
		return err
	}
	if err := importBatches(ctx, conn, items); err != nil {
		return err
	}
	if err := verifyCounts(ctx, conn, boards, src.report); err != nil {
		return err
	}
	current, err := database.ReadLegacyBoards(ctx)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(src.snapshot, current) {
		return errors.New("legacy board history changed during migration")
	}
	return nil
}

func boardNavigation(database *db.DB) ([]heramodel.BoardCoordinator, error) {
	tasks, err := database.ListHeraTaskBoardOwners()
	if err != nil {
		return nil, err
	}
	m, err := heramodel.BuildModel(database, nil, nil, nil, nil)
	if err != nil {
		return nil, err
	}
	rows := m.BoardNavigation()
	for _, task := range tasks {
		rows = append(rows, heramodel.BoardCoordinator{RoleID: task.RoleID, OwnerKind: "task", TaskName: task.Name})
	}
	return rows, nil
}

func (src source) items(ctx context.Context, conn *client.Client, boards map[int64]client.Board, humanID string) ([]client.ImportItem, error) {
	definitions := make(map[int64]map[string]client.Kind)
	out := make([]client.ImportItem, 0, len(src.snapshot.Items))
	for _, i := range src.snapshot.Items {
		b := boards[i.RoleID]
		if definitions[b.ID] == nil {
			list, err := conn.ListKinds(ctx, b.ID)
			if err != nil {
				return nil, fmt.Errorf("list Takk kinds for role %d, item %d: %w", i.RoleID, i.ID, err)
			}
			latest := make(map[string]client.Kind)
			for _, k := range list.Kinds {
				if k.Version > latest[k.Key].Version {
					latest[k.Key] = k
				}
			}
			definitions[b.ID] = latest
		}
		kinds := definitions[b.ID]
		var action string
		for _, receipt := range src.receipts[i.ID] {
			if receipt.Outcome == "resolved" && receipt.Item.UpdatedAt.Equal(i.UpdatedAt) {
				action = receipt.Action
			}
		}
		wire, err := historicalItem(i, b.ID, kinds, action, humanID)
		if err != nil {
			return nil, fmt.Errorf("convert item %d: %w", i.ID, err)
		}
		input := client.ImportItem{Item: wire}
		for _, receipt := range src.receipts[i.ID] {
			r, err := historicalReceipt(receipt, b.ID, kinds, humanID)
			if err != nil {
				return nil, fmt.Errorf("convert item %d receipt %s: %w", i.ID, receipt.ActionID, err)
			}
			input.Receipts = append(input.Receipts, r)
		}
		out = append(out, input)
	}
	return out, nil
}

// A partially migrated target may contain only known source IDs. Takk checks
// each candidate's import fingerprint atomically when the batch is submitted.
func checkTarget(ctx context.Context, conn *client.Client, items []client.ImportItem) error {
	expected := make(map[int64]int64, len(items))
	for _, i := range items {
		expected[i.ID] = i.BoardID
	}
	counts, err := conn.BoardCounts(ctx, nil)
	if err != nil {
		return fmt.Errorf("inspect Takk target: %w", err)
	}
	for _, b := range counts.Boards {
		if b.Open+b.Deferred+b.Closed == 0 {
			continue
		}
		filter := client.ListFilter{IncludeClosed: true, IncludeDeferred: true, Limit: 20}
		for {
			page, err := conn.ListItems(ctx, b.BoardID, filter)
			if err != nil {
				return fmt.Errorf("inspect Takk board %d: %w", b.BoardID, err)
			}
			for _, i := range page.Items {
				if expected[i.ID] != i.BoardID {
					return fmt.Errorf("migration target already contains item %d on Takk board %d", i.ID, i.BoardID)
				}
			}
			if page.NextID == 0 {
				break
			}
			filter.AfterID = page.NextID
		}
	}
	return nil
}

const (
	maxImportBytes = 2 << 20
	maxImportItems = 100
)

func importBatches(ctx context.Context, conn *client.Client, items []client.ImportItem) error {
	// The client marshals {"items":[...]}, with a comma between each item.
	const envelope = len(`{"items":[]}`)
	start, size := 0, envelope
	for n, i := range items {
		raw, err := json.Marshal(i)
		if err != nil {
			return fmt.Errorf("encode item %d for import: %w", i.ID, err)
		}
		if envelope+len(raw) >= maxImportBytes {
			return fmt.Errorf("item %d and its historical receipts exceed the Takk import limit", i.ID)
		}
		if n-start == maxImportItems || n > start && size+1+len(raw) >= maxImportBytes {
			if err := importBatch(ctx, conn, items[start:n]); err != nil {
				return err
			}
			start, size = n, envelope
		}
		if n > start {
			size++
		}
		size += len(raw)
	}
	if start < len(items) {
		return importBatch(ctx, conn, items[start:])
	}
	return nil
}

func importBatch(ctx context.Context, conn *client.Client, batch []client.ImportItem) error {
	result, err := conn.ImportItems(ctx, batch)
	if err != nil {
		var response *client.Error
		if len(batch) > 1 && errors.As(err, &response) && response.Code == "conflict" {
			// The HTTP conflict response omits the ID. Each failed batch rolls
			// back, so bisecting locates the item while keeping retries safe.
			mid := len(batch) / 2
			if err := importBatch(ctx, conn, batch[:mid]); err != nil {
				return err
			}
			return importBatch(ctx, conn, batch[mid:])
		}
		if len(batch) == 1 {
			return fmt.Errorf("import item %d: %w", batch[0].ID, err)
		}
		return fmt.Errorf("import items %d through %d: %w", batch[0].ID, batch[len(batch)-1].ID, err)
	}
	if len(result.Items) != len(batch) {
		return fmt.Errorf("import batch starting at item %d returned %d of %d items", batch[0].ID, len(result.Items), len(batch))
	}
	for n := 0; n < len(batch) && n < len(result.Items); n++ {
		i := result.Items[n]
		want := batch[n].Item
		want.AttentionUnread = i.AttentionUnread
		if !sameItem(i, want) {
			return fmt.Errorf("imported Takk item %d differs from the legacy snapshot", want.ID)
		}
	}
	return nil
}

func sameItem(a, b client.Item) bool {
	first, err := json.Marshal(a)
	if err != nil {
		return false
	}
	second, err := json.Marshal(b)
	return err == nil && bytes.Equal(first, second)
}

func verifyCounts(ctx context.Context, conn *client.Client, boards map[int64]client.Board, report Report) error {
	out, err := conn.BoardCounts(ctx, nil)
	if err != nil {
		return fmt.Errorf("verify Takk board counts: %w", err)
	}
	remaining := make(map[int64]client.BoardCount, len(out.Boards))
	for _, actual := range out.Boards {
		remaining[actual.BoardID] = actual
	}
	for _, expected := range report.Boards {
		id := boards[expected.RoleID].ID
		actual, ok := remaining[id]
		if !ok {
			return fmt.Errorf("verify counts: Takk board %d for role %d is missing", id, expected.RoleID)
		}
		delete(remaining, id)
		for legacy, want := range expected.ByKind {
			kind := takkKind(legacy)
			c := actual.ByKind[kind]
			got := Counts{Open: c.Open, Deferred: c.Deferred, Resolved: c.Closed}
			if got != want {
				return fmt.Errorf("count mismatch for role %d kind %s: Argus %+v, Takk %+v", expected.RoleID, legacy, want, got)
			}
			delete(actual.ByKind, kind)
		}
		if len(actual.ByKind) > 0 {
			return fmt.Errorf("count mismatch for role %d: unexpected Takk kinds %v", expected.RoleID, slices.Sorted(maps.Keys(actual.ByKind)))
		}
	}
	for id, actual := range remaining {
		if actual.Open+actual.Deferred+actual.Closed > 0 {
			return fmt.Errorf("count mismatch: unexpected items on Takk board %d", id)
		}
	}
	return nil
}
