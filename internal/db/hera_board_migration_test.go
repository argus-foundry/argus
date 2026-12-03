package db

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardKindsMigrationPreservesDependentsAndSequence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.sql")
	d, err := Open(path)
	testutil.NoError(t, err)
	c := mkRole(t, d, mkOrch(t, d, "legacy").ID, "coord", HeraKindCoordinator)
	i, err := d.PostHeraBoardItem(c.ID, "decision", "choose", "body", decisionFixture())
	testutil.NoError(t, err)
	testutil.NoError(t, d.ReadHeraBoardItem(c.ID, i.ID))
	_, err = d.conn.Exec(`INSERT INTO resident_approvals(board_id,role_id,identity,launch,created_at,state,expires_at) VALUES(?,?,'identity','launch','created','pending','expires')`, i.ID, c.ID)
	testutil.NoError(t, err)
	_, err = d.conn.Exec(`INSERT INTO hera_board_fyi_receipts(role_id,action_id,fingerprint,receipt) VALUES(?,'old','hash','{}')`, c.ID)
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
		items, e := d.ListHeraBoardItems(c.ID, true)
		testutil.NoError(t, e)
		var legacy *HeraBoardItem
		for _, item := range items {
			if item.ID == i.ID {
				legacy = item
			}
		}
		testutil.NotNil(t, legacy)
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
		work, e := d.PostHeraBoardItemWithMetadata(c.ID, "action", "step", "body", HeraBoardMetadataPatch{Blocking: boardBool(true)})
		testutil.NoError(t, e)
		testutil.Equal(t, work.ID > 9000, true)
		testutil.NoError(t, d.ReadHeraBoardItem(c.ID, work.ID))
		testutil.NoError(t, d.conn.QueryRow(`SELECT COUNT(*) FROM board_audit WHERE id=?`, work.ID).Scan(&count))
		testutil.Equal(t, count, 1)
		task, e := d.PostHeraBoardItemWithMetadata(c.ID, HeraBoardKindTask, "team work", "body", HeraBoardMetadataPatch{Task: &HeraBoardTaskPatch{State: boardText(HeraBoardTaskDeferred)}})
		testutil.NoError(t, e)
		testutil.Equal(t, task.Task.State, HeraBoardTaskDeferred)
		testutil.NoError(t, d.Close())
	}
}

func TestBoardTasksMigrationPreservesActionTodoHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "four-kinds.sql")
	d, err := Open(path)
	testutil.NoError(t, err)
	c := mkRole(t, d, mkOrch(t, d, "legacy-work").ID, "coord", HeraKindCoordinator)
	open, err := d.PostHeraBoardItemWithMetadata(c.ID, "action", "step", "body", HeraBoardMetadataPatch{Blocking: boardBool(true)})
	testutil.NoError(t, err)
	todo, err := d.PostHeraBoardItem(c.ID, "todo", "later", "body")
	testutil.NoError(t, err)
	testutil.NoError(t, d.ResolveHeraBoardWorkItem(c.ID, todo.ID, "dropped", "No longer needed"))
	started, err := d.PostHeraBoardItem(c.ID, "todo", "Approved work", "body")
	testutil.NoError(t, err)
	result, err := d.FYIHeraBoardItems(c.ID, []HeraBoardFYIAction{{ActionID: "start-before-migration", ItemID: started.ID, ExpectedUpdatedAt: started.UpdatedAt, Action: "start"}})
	testutil.NoError(t, err)
	testutil.Equal(t, result[0].Outcome, "started")
	before, err := d.ListHeraBoardItems(c.ID, true)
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
		after, err := d.ListHeraBoardItems(c.ID, true)
		testutil.NoError(t, err)
		testutil.DeepEqual(t, after, before)
		testutil.Equal(t, after[0].ID, open.ID)
		testutil.Equal(t, after[1].ResolutionNote, "No longer needed")
		testutil.Equal(t, *after[2].StartedAt, *result[0].Item.StartedAt)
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
