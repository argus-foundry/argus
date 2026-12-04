package db

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardKindsMigrationPreservesDependentsAndSequence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.sql")
	d, err := Open(path)
	testutil.NoError(t, err)
	c := mkRole(t, d, mkOrch(t, d, "legacy").ID, "coord", HeraKindCoordinator)
	i := seedLegacyDBItem(t, d, HeraBoardItem{RoleID: c.ID, Kind: "decision", Subject: "choose", Body: "body", Structured: decisionFixture(), Read: true})
	_, err = d.conn.Exec(`INSERT INTO resident_approvals(board_id,role_id,identity,launch,created_at,state,expires_at) VALUES(?,?,'identity','launch','created','pending','expires')`, i.ID, c.ID)
	testutil.NoError(t, err)
	_, err = d.conn.Exec(`INSERT INTO hera_board_fyi_receipts(role_id,action_id,fingerprint,receipt) VALUES(?,'old','hash',?)`, c.ID, fmt.Sprintf(`{"role_id":%d,"action_id":"old","fingerprint":"hash","item":{"id":%d,"role_id":%d},"item_id":%d}`, c.ID, i.ID, c.ID, i.ID))
	testutil.NoError(t, err)
	// Install the actual pre-change table shape while keeping its children. This
	// simulates a database made by the previous binary, never a live database.
	ctx := context.Background()
	conn, err := d.conn.Conn(ctx)
	testutil.NoError(t, err)
	_, err = conn.ExecContext(ctx, `PRAGMA foreign_keys=OFF;
CREATE TABLE hera_board_items_old (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 role_id INTEGER NOT NULL REFERENCES hera_roles(id) ON DELETE CASCADE,
 kind TEXT NOT NULL CHECK(kind IN ('decision','fyi')),
 subject TEXT NOT NULL, body TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
 is_read INTEGER NOT NULL DEFAULT 0, resolved INTEGER NOT NULL DEFAULT 0,
 resolved_by TEXT NOT NULL DEFAULT '', resolution_note TEXT NOT NULL DEFAULT '',
 structured TEXT NOT NULL DEFAULT '', resolution_choice TEXT NOT NULL DEFAULT '');
INSERT INTO hera_board_items_old SELECT id,role_id,kind,subject,body,created_at,updated_at,is_read,resolved,resolved_by,resolution_note,structured,resolution_choice FROM hera_board_items;
DROP TABLE hera_board_items;
ALTER TABLE hera_board_items_old RENAME TO hera_board_items;
CREATE INDEX board_custom_index ON hera_board_items(subject);
CREATE TABLE board_audit (id INTEGER);
CREATE TRIGGER board_custom_trigger AFTER UPDATE ON hera_board_items BEGIN INSERT INTO board_audit VALUES(NEW.id); END;
UPDATE sqlite_sequence SET seq=9000 WHERE name='hera_board_items';`)
	testutil.NoError(t, err)
	testutil.NoError(t, conn.Close())
	testutil.NoError(t, d.Close())
	for n := 0; n < 2; n++ {
		d, err = Open(path)
		testutil.NoError(t, err)
		source, e := d.ReadLegacyBoards(t.Context())
		testutil.NoError(t, e)
		legacy := source.Items[0]
		testutil.Equal(t, legacy.Read, true)
		testutil.Equal(t, legacy.UpdatedAt.Equal(i.UpdatedAt), true)
		testutil.DeepEqual(t, legacy.Structured, i.Structured)
		testutil.Equal(t, legacy.Blocking, false)
		testutil.Equal(t, legacy.Trigger, "")
		testutil.Equal(t, legacy.TriggerPending, false)
		var count, fk int
		testutil.NoError(t, d.conn.QueryRow(`SELECT COUNT(*) FROM resident_approvals WHERE board_id=?`, i.ID).Scan(&count))
		testutil.Equal(t, count, 1)
		testutil.NoError(t, d.conn.QueryRow(`SELECT COUNT(*) FROM hera_board_fyi_receipts WHERE action_id='old'`).Scan(&count))
		testutil.Equal(t, count, 1)
		testutil.NoError(t, d.conn.QueryRow(`PRAGMA foreign_keys`).Scan(&fk))
		testutil.Equal(t, fk, 1)
		_, e = d.conn.Exec(`INSERT INTO hera_board_items(role_id,kind,subject,body,created_at,updated_at) VALUES(-1,'todo','bad','','','')`)
		testutil.Error(t, e)
		testutil.NoError(t, d.conn.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name IN ('board_custom_index','board_custom_trigger')`).Scan(&count))
		testutil.Equal(t, count, 2)
		work := seedLegacyDBItem(t, d, HeraBoardItem{RoleID: c.ID, Kind: "action", Subject: "step", Blocking: true})
		testutil.True(t, work.ID > 9000)
		_, e = d.conn.Exec(`UPDATE hera_board_items SET is_read=1 WHERE id=?`, work.ID)
		testutil.NoError(t, e)
		testutil.NoError(t, d.conn.QueryRow(`SELECT COUNT(*) FROM board_audit WHERE id=?`, work.ID).Scan(&count))
		testutil.Equal(t, count, 1)
		testutil.NoError(t, d.Close())
	}
}

func TestBoardTasksMigrationPreservesActionTodoHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "four-kinds.sql")
	d, err := Open(path)
	testutil.NoError(t, err)
	c := mkRole(t, d, mkOrch(t, d, "legacy-work").ID, "coord", HeraKindCoordinator)
	open := seedLegacyDBItem(t, d, HeraBoardItem{RoleID: c.ID, Kind: "action", Subject: "step", Blocking: true})
	seedLegacyDBItem(t, d, HeraBoardItem{RoleID: c.ID, Kind: "todo", Subject: "later", Resolved: true, ResolvedBy: "agent", ResolutionChoice: "dropped", ResolutionNote: "No longer needed"})
	stamp := time.Now().UTC()
	seedLegacyDBItem(t, d, HeraBoardItem{RoleID: c.ID, Kind: "todo", Subject: "Approved work", StartedAt: &stamp})
	before, err := d.ReadLegacyBoards(t.Context())
	testutil.NoError(t, err)
	ctx := context.Background()
	conn, err := d.conn.Conn(ctx)
	testutil.NoError(t, err)
	var ddl string
	testutil.NoError(t, conn.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type='table' AND name='hera_board_items'`).Scan(&ddl))
	ddl = strings.Replace(ddl, "hera_board_items", "hera_board_previous", 1)
	ddl = strings.Replace(ddl, ",'task'", "", 1)
	_, err = conn.ExecContext(ctx, `PRAGMA foreign_keys=OFF`)
	testutil.NoError(t, err)
	_, err = conn.ExecContext(ctx, ddl)
	testutil.NoError(t, err)
	_, err = conn.ExecContext(ctx, `ALTER TABLE hera_board_previous DROP COLUMN task_data;
		ALTER TABLE hera_board_previous DROP COLUMN task_evidence;`)
	testutil.NoError(t, err)
	const oldCols = `id,role_id,kind,subject,body,created_at,updated_at,is_read,resolved,resolved_by,resolution_note,structured,resolution_choice,blocking,trigger,trigger_pending,command,deferred_at,started_at`
	_, err = conn.ExecContext(ctx, `INSERT INTO hera_board_previous(`+oldCols+`) SELECT `+oldCols+` FROM hera_board_items;
		DROP TABLE hera_board_items; ALTER TABLE hera_board_previous RENAME TO hera_board_items;`)
	testutil.NoError(t, err)
	testutil.NoError(t, conn.Close())
	testutil.NoError(t, d.Close())
	for range 2 {
		d, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		after, err := d.ReadLegacyBoards(t.Context())
		testutil.NoError(t, err)
		testutil.DeepEqual(t, after, before)
		testutil.Equal(t, after.Items[0].ID, open.ID)
		testutil.Equal(t, after.Items[1].ResolutionNote, "No longer needed")
		testutil.Equal(t, *after.Items[2].StartedAt, stamp)
		testutil.NoError(t, d.Close())
	}
}

func TestBoardKindsMigrationIntegrityFailureRollsBack(t *testing.T) {
	d := heraTestDB(t)
	ctx := context.Background()
	c, err := d.conn.Conn(ctx)
	testutil.NoError(t, err)
	_, err = c.ExecContext(ctx, `PRAGMA foreign_keys=OFF;
DROP TABLE hera_board_items;
CREATE TABLE hera_board_items (
 id INTEGER PRIMARY KEY AUTOINCREMENT, role_id INTEGER REFERENCES hera_roles(id),
 kind TEXT CHECK(kind IN ('decision','fyi')), subject TEXT,body TEXT,created_at TEXT,updated_at TEXT,
 is_read INTEGER DEFAULT 0,resolved INTEGER DEFAULT 0,resolved_by TEXT DEFAULT '',resolution_note TEXT DEFAULT '',
 structured TEXT DEFAULT '',resolution_choice TEXT DEFAULT '',blocking INTEGER DEFAULT 0,
 trigger TEXT DEFAULT '',trigger_pending INTEGER DEFAULT 0,command TEXT DEFAULT '');
INSERT INTO hera_board_items(role_id,kind,subject) VALUES(-1,'fyi','orphan');
PRAGMA foreign_keys=ON;`)
	testutil.NoError(t, err)
	testutil.NoError(t, c.Close())
	err = d.migrateBoardKinds()
	testutil.Error(t, err)
	testutil.Contains(t, err.Error(), "foreign key integrity")
	var ddl string
	testutil.NoError(t, d.conn.QueryRow(`SELECT sql FROM sqlite_master WHERE name='hera_board_items'`).Scan(&ddl))
	testutil.Equal(t, strings.Contains(ddl, "'action'"), false)
	var count, fk int
	testutil.NoError(t, d.conn.QueryRow(`SELECT COUNT(*) FROM hera_board_items WHERE subject='orphan'`).Scan(&count))
	testutil.Equal(t, count, 1)
	testutil.NoError(t, d.conn.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name='hera_board_items_new'`).Scan(&count))
	testutil.Equal(t, count, 0)
	testutil.NoError(t, d.conn.QueryRow(`PRAGMA foreign_keys`).Scan(&fk))
	testutil.Equal(t, fk, 1)
}

func TestResidentApprovalMigrationDropsLegacyForeignKey(t *testing.T) {
	d := heraTestDB(t)
	role := mkRole(t, d, mkOrch(t, d, "legacy resident").ID, "coord", HeraKindCoordinator)
	original := seedLegacyDBItem(t, d, HeraBoardItem{RoleID: role.ID, Kind: "decision", Subject: "Approve", Body: "Exact tool call", Resolved: true, ResolvedBy: "human", ResolutionNote: "Approved"})
	_, err := d.conn.Exec(`DROP TABLE resident_approvals;
 CREATE TABLE resident_approvals(
 board_id INTEGER PRIMARY KEY REFERENCES hera_board_items(id) ON DELETE CASCADE,
 role_id INTEGER NOT NULL REFERENCES hera_roles(id) ON DELETE CASCADE,
 identity TEXT NOT NULL, launch TEXT NOT NULL, created_at TEXT NOT NULL, state TEXT NOT NULL, expires_at TEXT NOT NULL,
 call_key TEXT NOT NULL DEFAULT '', decided_at TEXT NOT NULL DEFAULT '', closed_at TEXT NOT NULL DEFAULT '',
 superseded_by INTEGER NOT NULL DEFAULT 0
 );
 INSERT INTO resident_approvals(board_id,role_id,identity,launch,created_at,state,expires_at)
 VALUES (?,?,'identity','launch',?,'approved','')`, original.ID, role.ID, formatTime(original.CreatedAt))
	testutil.NoError(t, err)
	testutil.NoError(t, d.migrateResidentApprovalBoard())
	testutil.NoError(t, d.migrateResidentApprovalBoard())
	_, err = d.conn.Exec(`DELETE FROM hera_board_items WHERE id=?`, original.ID)
	testutil.NoError(t, err)
	states, err := d.ResidentApprovalBoardStates(role.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, states[original.ID].State, ApprovalApproved)
	testutil.Equal(t, states[original.ID].Note, "Approved")
	testutil.Equal(t, states[original.ID].Resolver, "human")
	var body string
	testutil.NoError(t, d.conn.QueryRow(`SELECT body FROM resident_approvals WHERE board_id=?`, original.ID).Scan(&body))
	testutil.Equal(t, body, "Exact tool call")
}
