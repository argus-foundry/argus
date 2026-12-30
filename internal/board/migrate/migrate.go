// Package migrate copies the legacy SQLite board history into Takk.
package migrate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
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
	Boards           []BoardCounts `json:"boards"`
	Items            int           `json:"items"`
	Receipts         int           `json:"receipts"`
	Retained         int           `json:"retained,omitempty"`
	DeletedAtSource  int           `json:"deleted_at_source,omitempty"`
	Native           int           `json:"native,omitempty"`
	LargestItemBytes int           `json:"largest_item_bytes,omitempty"`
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
		report: Report{Boards: make([]BoardCounts, 0, len(snapshot.Owners)), Items: len(snapshot.Items), Receipts: len(snapshot.Receipts), Retained: len(snapshot.Items)}}
	boardCounts := make(map[int64]map[string]Counts, len(snapshot.Owners))
	for _, owner := range snapshot.Owners {
		boardCounts[owner.RoleID] = make(map[string]Counts)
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
	for _, owner := range snapshot.Owners {
		if kinds := boardCounts[owner.RoleID]; len(kinds) > 0 {
			src.report.Boards = append(src.report.Boards, BoardCounts{RoleID: owner.RoleID, Title: owner.Title, ByKind: kinds})
		}
	}
	return src, nil
}

// NeedsRun rechecks the source after a rollback or writes from legacy callers.
func NeedsRun(ctx context.Context, database *db.DB, target string) (bool, error) {
	marker, err := database.BoardMigrationStatus(ctx, target)
	if err != nil || !marker.Done {
		return !marker.Done, err
	}
	snapshot, err := database.ReadLegacyBoards(ctx)
	if err != nil {
		return false, err
	}
	digest, err := snapshot.Digest()
	if err != nil {
		return false, err
	}
	prior, err := recordedImports(marker)
	if err != nil {
		return false, err
	}
	changed := digest != marker.Digest
	if changed {
		uxlog.Log("[board] legacy history changed after migration, verifying it again")
	}
	return changed || prior == nil, nil
}

// Run imports and verifies the history, even if a prior run completed. The
// daemon skips Run when its target already has a successful marker.
func Run(ctx context.Context, database *db.DB, conn *client.Client, target, humanID string) (Report, error) {
	if humanID == "" {
		humanID = "argus-human"
	}
	marker, err := database.BoardMigrationStatus(ctx, target)
	if err != nil {
		return Report{}, err
	}
	prior, err := recordedImports(marker)
	if err != nil {
		return Report{}, record(ctx, database, target, Report{}, marker, nil, err)
	}
	src, err := readSource(ctx, database)
	if err != nil {
		return src.report, record(ctx, database, target, src.report, marker, prior, err)
	}
	digest, err := src.snapshot.Digest()
	if err != nil {
		return src.report, record(ctx, database, target, src.report, marker, prior, err)
	}
	if marker.Done && marker.Digest != digest {
		marker.Done = false
		if err := database.SetBoardMigrationStatus(ctx, target, marker); err != nil {
			return src.report, record(ctx, database, target, src.report, marker, prior, err)
		}
	}
	err = src.run(ctx, database, conn, target, humanID, &marker, prior)
	var deleted []int64
	if err == nil {
		marker.Digest = digest
		prior, deleted = updatedImports(prior, src.snapshot.Items)
	}
	err = record(ctx, database, target, src.report, marker, prior, err)
	if err == nil {
		for _, id := range deleted {
			uxlog.Log("[board] migration item=%d deleted at source after import", id)
		}
	}
	return src.report, err
}

// Record saves a verified result or startup error. Use an independent bounded
// context to preserve diagnostics when a remote request timed out.
func Record(ctx context.Context, database *db.DB, target string, report Report, migrationErr error) error {
	marker, err := database.BoardMigrationStatus(ctx, target)
	if err != nil {
		return errors.Join(migrationErr, err)
	}
	prior, err := recordedImports(marker)
	return record(ctx, database, target, report, marker, prior, errors.Join(migrationErr, err))
}

func record(ctx context.Context, database *db.DB, target string, report Report, marker db.BoardMigrationMarker, prior map[int64]importedItem, migrationErr error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	counts, err := json.Marshal(migrationCounts{Report: report, Imported: prior, Verified: prior != nil})
	if err != nil {
		return errors.Join(migrationErr, err)
	}
	marker.Done, marker.Counts, marker.Error = migrationErr == nil, counts, ""
	if migrationErr != nil {
		marker.Error = migrationErr.Error()
		uxlog.Log("[board] migration failed: %v", migrationErr)
		slog.Error("[board] migration failed", "err", migrationErr)
	}
	if err := database.SetBoardMigrationStatus(ctx, target, marker); err != nil {
		saveErr := fmt.Errorf("save board migration marker: %w", err)
		if marker.Done {
			// A concurrent legacy write may fail the digest check or the
			// SQLite read-to-write upgrade. Replace any old success marker.
			marker.Done, marker.Error = false, saveErr.Error()
			uxlog.Log("[board] migration failed: %v", saveErr)
			err = database.SetBoardMigrationStatus(ctx, target, marker)
		}
		slog.Error("[board] migration marker save failed", "err", errors.Join(saveErr, err))
		return errors.Join(migrationErr, saveErr, err)
	}
	if marker.Done {
		uxlog.Log("[board] migration verified boards=%d retained=%d deleted_at_source=%d native=%d receipts=%d", len(report.Boards), report.Retained, report.DeletedAtSource, report.Native, report.Receipts)
		slog.Info("[board] migration verified", "target", target, "boards", len(report.Boards), "items", report.Items,
			"retained", report.Retained, "deleted_at_source", report.DeletedAtSource, "native", report.Native, "receipts", report.Receipts)
	}
	return migrationErr
}

func (src *source) run(ctx context.Context, database *db.DB, conn *client.Client, target, humanID string, marker *db.BoardMigrationMarker, prior map[int64]importedItem) error {
	verification := &targetVerification{previous: prior, totals: make(map[int64]map[string]Counts), roles: make(map[int64]int64)}
	if err := checkTarget(ctx, conn, src.snapshot.Items, len(marker.Definitions) > 0 || prior != nil, verification); err != nil {
		return err
	}
	src.report.DeletedAtSource, src.report.Native = verification.deleted, verification.native
	if len(src.snapshot.Items) == 0 {
		return verification.verify(ctx, conn)
	}
	navigation, err := boardNavigation(database)
	if err != nil {
		return fmt.Errorf("load migration board navigation: %w", err)
	}
	store, err := board.NewTakkStore(ctx, database, conn, humanID)
	if err != nil {
		return err
	}
	owners, navigation := src.populatedBoards(navigation)
	boards, err := store.PrepareLegacyBoards(ctx, owners, navigation)
	if err != nil {
		return err
	}
	for role, b := range boards {
		verification.roles[b.ID] = role
	}
	definitions, err := migrationDefinitions(ctx, conn, boards, marker.Definitions)
	if err != nil {
		return err
	}
	if len(marker.Definitions) == 0 {
		marker.Definitions, err = json.Marshal(definitions)
		if err != nil {
			return err
		}
		pending := *marker
		pending.Done = false
		if err := database.SetBoardMigrationStatus(ctx, target, pending); err != nil {
			return fmt.Errorf("pin migration kind definitions: %w", err)
		}
	}
	items, err := src.items(boards, definitions, humanID)
	if err != nil {
		return err
	}
	if err := importBatches(ctx, conn, items, &src.report.LargestItemBytes, verification); err != nil {
		return err
	}
	return verification.verify(ctx, conn)
}

func (src source) populatedBoards(navigation []heramodel.BoardCoordinator) ([]db.LegacyBoardOwner, []heramodel.BoardCoordinator) {
	populated := make(map[int64]bool, len(src.report.Boards))
	for _, b := range src.report.Boards {
		populated[b.RoleID] = true
	}
	var owners []db.LegacyBoardOwner
	for _, o := range src.snapshot.Owners {
		if populated[o.RoleID] {
			owners = append(owners, o)
		}
	}
	parents := make(map[int64]*int64, len(navigation))
	visible := make([]heramodel.BoardCoordinator, 0, len(owners))
	for _, row := range navigation {
		parent := row.ParentRoleID
		if parent != nil && !populated[*parent] {
			parent = parents[*parent]
		}
		parents[row.RoleID] = parent
		if populated[row.RoleID] {
			row.ParentRoleID = parent
			visible = append(visible, row)
		}
	}
	return owners, visible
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

func migrationDefinitions(ctx context.Context, conn *client.Client, boards map[int64]client.Board, pinned json.RawMessage) (map[string]kindDefinition, error) {
	kinds := make(map[string]kindDefinition)
	if len(pinned) != 0 {
		if err := json.Unmarshal(pinned, &kinds); err != nil {
			return nil, fmt.Errorf("read pinned migration kind definitions: %w", err)
		}
		return kinds, nil
	}
	for _, role := range slices.Sorted(maps.Keys(boards)) {
		list, err := conn.ListKinds(ctx, boards[role].ID)
		if err != nil {
			return nil, fmt.Errorf("list Takk kinds for role %d: %w", role, err)
		}
		for _, k := range list.Kinds {
			if k.Version > kinds[k.Key].Version {
				kinds[k.Key] = kindDefinition{Version: k.Version, Initial: k.Initial}
			}
		}
	}
	return kinds, nil
}

func (src source) items(boards map[int64]client.Board, kinds map[string]kindDefinition, humanID string) ([]client.ImportItem, error) {
	out := make([]client.ImportItem, 0, len(src.snapshot.Items))
	for _, i := range src.snapshot.Items {
		b := boards[i.RoleID]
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

// An unverified target may contain only rows from a partial import. After
// cutover, count previously imported source deletions and Takk-native
// items alongside the source rows that import will verify again.
func checkTarget(ctx context.Context, conn *client.Client, items []db.LegacyBoardItem, resume bool, verification *targetVerification) error {
	expected := make(map[int64]int64, len(items))
	for _, i := range items {
		expected[i.ID] = i.RoleID
	}
	counts, err := conn.BoardCounts(ctx, nil)
	if err != nil {
		return fmt.Errorf("inspect Takk target: %w", err)
	}
	boardRoles := make(map[int64]int64)
	for after := int64(0); ; {
		page, err := conn.ListBoards(ctx, client.BoardListQuery{AfterID: after})
		if err != nil {
			return fmt.Errorf("list boards before migration: %w", err)
		}
		for _, b := range page.Boards {
			if role, ok := board.RoleForExternalKey(b.ExternalKey); ok {
				boardRoles[b.ID] = role
				verification.roles[b.ID] = role
			}
		}
		if page.NextID == 0 {
			break
		}
		after = page.NextID
	}
	present := make(map[int64]bool, len(verification.previous))
	for _, b := range counts.Boards {
		if b.Open+b.Deferred+b.Closed+b.Returned == 0 {
			continue
		}
		filter := client.ListFilter{IncludeClosed: true, IncludeDeferred: true, Limit: 20}
		for {
			page, err := conn.ListItems(ctx, b.BoardID, filter)
			if err != nil {
				return fmt.Errorf("inspect Takk board %d: %w", b.BoardID, err)
			}
			for _, i := range page.Items {
				role := boardRoles[i.BoardID]
				previous, verified := verification.previous[i.ID]
				if verified && previous.RoleID != role {
					return fmt.Errorf("verified item %d moved to Takk board %d", i.ID, i.BoardID)
				}
				if verified {
					present[i.ID] = true
				}
				switch {
				case resume && role != 0 && expected[i.ID] == role:
					// Replay checks the original fingerprint, even if this live
					// item has already been read, edited or answered in Takk.
				case verified && expected[i.ID] == 0:
					verification.deleted++
					verification.count(i)
				case verification.previous != nil && role != 0 && expected[i.ID] == 0:
					verification.native++
					verification.count(i)
				default:
					return fmt.Errorf("migration target already contains item %d on Takk board %d", i.ID, i.BoardID)
				}
			}
			if page.NextID == 0 {
				break
			}
			filter.AfterID = page.NextID
		}
	}
	for id := range verification.previous {
		if !present[id] {
			return fmt.Errorf("verified item %d is missing from Takk", id)
		}
	}
	return nil
}

const (
	maxImportBytes = 2 << 20
	maxImportItems = 100
)

func importBatches(ctx context.Context, conn *client.Client, items []client.ImportItem, largest *int, verification *targetVerification) error {
	// The client marshals {"items":[...]}, with a comma between each item.
	const envelope = len(`{"items":[]}`)
	start, size := 0, envelope
	for n, i := range items {
		raw, err := json.Marshal(i)
		if err != nil {
			return fmt.Errorf("encode item %d for import: %w", i.ID, err)
		}
		*largest = max(*largest, len(raw))
		if envelope+len(raw) >= maxImportBytes {
			return fmt.Errorf("item %d and its historical receipts exceed the Takk import limit", i.ID)
		}
		if n-start == maxImportItems || n > start && size+1+len(raw) >= maxImportBytes {
			if err := importBatch(ctx, conn, items[start:n], verification); err != nil {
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
		return importBatch(ctx, conn, items[start:], verification)
	}
	return nil
}

func importBatch(ctx context.Context, conn *client.Client, batch []client.ImportItem, verification *targetVerification) error {
	result, err := conn.ImportItems(ctx, batch)
	if err != nil {
		var response *client.Error
		if len(batch) > 1 && errors.As(err, &response) && response.Code == "conflict" {
			// The HTTP conflict response omits the ID. Each failed batch rolls
			// back, so bisecting locates the item while keeping retries safe.
			mid := len(batch) / 2
			if err := importBatch(ctx, conn, batch[:mid], verification); err != nil {
				return err
			}
			return importBatch(ctx, conn, batch[mid:], verification)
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
		// Takk imports an open version 1 action as version 2, and an open todo
		// below version 4 as version 4, so a resumed migration with pinned
		// older definitions still matches.
		if want.Kind == "action" && want.KindVersion == 1 && !want.Terminal ||
			want.Kind == "todo" && want.KindVersion < 4 && want.State == "open" {
			want.KindVersion = i.KindVersion
		}
		previouslyVerified := verification != nil && verification.previous[want.ID].RoleID != 0
		if i.ID != want.ID || i.BoardID != want.BoardID || !previouslyVerified && !sameItem(i, want) {
			return fmt.Errorf("imported Takk item %d differs from the legacy snapshot", want.ID)
		}
		if verification != nil {
			verification.count(i)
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
			// Takk counts sent-back items apart from Open; Argus treats them as open.
			got := Counts{Open: c.Open + c.Returned, Deferred: c.Deferred, Resolved: c.Closed}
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
		if actual.Open+actual.Deferred+actual.Closed+actual.Returned > 0 {
			return fmt.Errorf("count mismatch: unexpected items on Takk board %d", id)
		}
	}
	return nil
}
