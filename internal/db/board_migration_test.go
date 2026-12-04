package db

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestLegacyBoardSnapshotAndMigrationMarker(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "data.sql")
	d, err := Open(path)
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, d.Close()) })
	ctx := t.Context()
	o := mkOrch(t, d, "Historical team")
	role := mkRole(t, d, o.ID, "coord", HeraKindCoordinator)
	deferred := time.Now().UTC()
	item := seedLegacyDBItem(t, d, HeraBoardItem{RoleID: role.ID, Kind: "fyi", Subject: "FYI", Body: "Details", DeferredAt: &deferred})
	receipt := HeraBoardFYIActionReceipt{RoleID: role.ID, Fingerprint: "legacy", HeraBoardFYIAction: HeraBoardFYIAction{ActionID: "history", ItemID: item.ID}, Item: item}
	raw, err := json.Marshal(receipt)
	testutil.NoError(t, err)
	_, err = d.conn.Exec(`INSERT INTO hera_board_fyi_receipts(role_id,action_id,fingerprint,receipt) VALUES(?,'history','legacy',?)`, role.ID, string(raw))
	testutil.NoError(t, err)
	testutil.NoError(t, d.Add(&model.Task{ID: "standalone", Name: "Standalone history", Status: model.StatusInProgress}))
	binding, err := d.EnsureHeraTaskBoard("standalone", func(int64) error { return nil })
	testutil.NoError(t, err)
	solo := seedLegacyDBItem(t, d, HeraBoardItem{RoleID: binding.RoleID, Kind: "decision", Subject: "Choose", Structured: decisionFixture()})
	started := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = d.conn.Exec(`UPDATE hera_board_items SET started_at=? WHERE id=?`, started, item.ID)
	testutil.NoError(t, err)

	source, err := OpenBoardMigrationCopy(path, true)
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, source.Close()) })
	before, err := source.ReadLegacyBoards(ctx)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, before.Owners, []LegacyBoardOwner{
		{RoleID: role.ID, Title: "Historical team"},
		{RoleID: solo.RoleID, Title: "Standalone history", Solo: true},
	})
	testutil.Equal(t, before.Items[0].ID, item.ID)
	testutil.Equal(t, before.Items[0].StartedAt.Format(time.RFC3339Nano), started)
	testutil.Equal(t, before.Items[0].DeferredAt != nil, true)
	testutil.DeepEqual(t, before.Items[1].Structured, solo.Structured)
	testutil.Equal(t, before.Receipts[0].ActionID, "history")

	const target = "dir:scratch"
	marker, err := source.BoardMigrationStatus(ctx, target)
	testutil.NoError(t, err)
	testutil.Equal(t, marker.Done, false)
	failed := BoardMigrationMarker{Error: "temporary Takk error"}
	testutil.NoError(t, d.SetBoardMigrationStatus(ctx, target, failed))
	marker, err = source.BoardMigrationStatus(ctx, target)
	testutil.NoError(t, err)
	testutil.Equal(t, marker.Error, failed.Error)
	digest, err := before.Digest()
	testutil.NoError(t, err)
	completed := BoardMigrationMarker{
		Done: true, Counts: json.RawMessage(`{"items":2}`), Digest: digest,
		Definitions: json.RawMessage(`{"fyi":{"version":2,"initial":"open"}}`),
	}
	testutil.NoError(t, d.SetBoardMigrationStatus(ctx, target, completed))
	testutil.NoError(t, d.SetBoardMigrationStatus(ctx, target, completed))
	marker, err = source.BoardMigrationStatus(ctx, target)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, marker, completed)
	marker, err = source.BoardMigrationStatus(ctx, "dir:different")
	testutil.NoError(t, err)
	testutil.Equal(t, marker.Done, false)
	after, err := source.ReadLegacyBoards(ctx)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, after, before)
	_, err = d.conn.Exec(`UPDATE tasks SET name='Renamed after cutover' WHERE id='standalone'`)
	testutil.NoError(t, err)
	_, err = d.conn.Exec(`INSERT INTO resident_approvals(board_id,role_id,identity,launch,created_at,state,expires_at)
		VALUES(?,?,'identity','launch',?,'approved','')`, solo.ID, solo.RoleID, started)
	testutil.NoError(t, err)
	after, err = source.ReadLegacyBoards(ctx)
	testutil.NoError(t, err)
	testutil.Equal(t, after.Owners[1].Title, "Renamed after cutover")
	metadataDigest, err := after.Digest()
	testutil.NoError(t, err)
	testutil.Equal(t, metadataDigest, digest)
	_, err = d.conn.Exec(`UPDATE hera_board_items SET body='late edit' WHERE id=?`, item.ID)
	testutil.NoError(t, err)
	stale := completed
	stale.Counts = json.RawMessage(`{"items":999}`)
	err = d.SetBoardMigrationStatus(ctx, target, stale)
	testutil.Contains(t, err.Error(), "legacy board history changed")
	marker, err = source.BoardMigrationStatus(ctx, target)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, marker, completed)
	testutil.Equal(t, source.SetBoardMigrationStatus(ctx, target, failed) != nil, true)
	_, err = OpenBoardMigrationCopy(filepath.Join(t.TempDir(), "missing-data.sql"), false)
	testutil.Equal(t, err != nil, true)
}

func TestLegacyBoardSnapshotRejectsMalformedHistory(t *testing.T) {
	for _, tc := range []struct {
		name, mutation, want string
	}{
		{"structured", `UPDATE hera_board_items SET structured='{' WHERE id=?`, "read legacy item"},
		{"created", `UPDATE hera_board_items SET created_at='bad' WHERE id=?`, "read legacy item"},
		{"updated", `UPDATE hera_board_items SET updated_at='bad' WHERE id=?`, "read legacy item"},
		{"deferred", `UPDATE hera_board_items SET deferred_at='bad' WHERE id=?`, "read legacy item"},
		{"receipt payload", `INSERT INTO hera_board_fyi_receipts(role_id,action_id,fingerprint,receipt) VALUES(?,'receipt','hash','{')`, "read legacy board receipt"},
		{"receipt identity", `INSERT INTO hera_board_fyi_receipts(role_id,action_id,fingerprint,receipt) VALUES(?,'receipt','hash','{}')`, "inconsistent identity"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := heraTestDB(t)
			o := mkOrch(t, d, "Team")
			role := mkRole(t, d, o.ID, "coord", HeraKindCoordinator)
			item := seedLegacyDBItem(t, d, HeraBoardItem{RoleID: role.ID, Kind: "fyi", Subject: "FYI"})
			// The fixture has exactly one role and one item, both with ID 1.
			testutil.Equal(t, item.ID, role.ID)
			_, err := d.conn.Exec(tc.mutation, item.ID)
			testutil.NoError(t, err)
			_, err = d.ReadLegacyBoards(t.Context())
			testutil.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestLegacyBoardSnapshotRequiresItsSourceTables(t *testing.T) {
	for _, tc := range []struct{ table, ddl string }{
		{"tasks", "ALTER TABLE tasks RENAME TO detached_tasks"},
		{"hera_board_fyi_receipts", "ALTER TABLE hera_board_fyi_receipts RENAME TO detached_receipts"},
	} {
		t.Run(tc.table, func(t *testing.T) {
			d := heraTestDB(t)
			_, err := d.conn.Exec(tc.ddl)
			testutil.NoError(t, err)
			_, err = d.ReadLegacyBoards(t.Context())
			testutil.Contains(t, err.Error(), "no such table: "+tc.table)
		})
	}
}

func seedLegacyDBItem(t *testing.T, d *DB, item HeraBoardItem) *HeraBoardItem {
	t.Helper()
	item.CreatedAt = time.Now().UTC()
	item.UpdatedAt = item.CreatedAt
	structured, err := EncodeBoardStructure(item.Kind, item.Structured)
	testutil.NoError(t, err)
	stamp := func(p *time.Time) any {
		if p == nil {
			return nil
		}
		return formatTime(*p)
	}
	res, err := d.conn.Exec(`INSERT INTO hera_board_items(role_id,kind,subject,body,structured,created_at,updated_at,is_read,
 resolved,resolved_by,resolution_choice,resolution_note,blocking,deferred_at,started_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		item.RoleID, item.Kind, item.Subject, item.Body, structured, formatTime(item.CreatedAt), formatTime(item.UpdatedAt), item.Read,
		item.Resolved, item.ResolvedBy, item.ResolutionChoice, item.ResolutionNote, item.Blocking, stamp(item.DeferredAt), stamp(item.StartedAt))
	testutil.NoError(t, err)
	item.ID, err = res.LastInsertId()
	testutil.NoError(t, err)
	return &item
}
