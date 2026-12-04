package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/argus-foundry/argus/internal/uxlog"
)

// migrateBoardKinds rebuilds the parent without renaming it first: SQLite
// rewrites child FK targets on rename. FK enforcement must be disabled on the
// SAME pinned connection, outside the transaction, to avoid cascading deletes.
func (d *DB) migrateBoardKinds() (result error) {
	ctx := context.Background()
	c, err := d.conn.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := c.Close(); result == nil {
			result = closeErr
		}
	}()
	var ddl string
	if err = c.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type='table' AND name='hera_board_items'`).Scan(&ddl); err != nil {
		return err
	}
	if strings.Contains(ddl, "'task'") {
		return nil
	}
	if _, err = c.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		return err
	}
	defer func() {
		_, restore := c.ExecContext(ctx, `PRAGMA foreign_keys=ON`)
		if result == nil {
			result = restore
		}
		if result != nil {
			uxlog.Log("[board] kind migration failed: %v", result)
		}
	}()
	tx, err := c.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	// Another process may have upgraded the table since the fast-path check.
	if err = tx.QueryRow(`SELECT sql FROM sqlite_master WHERE type='table' AND name='hera_board_items'`).Scan(&ddl); err != nil {
		return err
	}
	if strings.Contains(ddl, "'task'") {
		return nil
	}
	const (
		originalKinds = "'decision','fyi'"
		workKinds     = "'decision','fyi','action','todo'"
		taskKinds     = "'decision','fyi','action','todo','task'"
	)
	switch {
	case strings.Contains(ddl, workKinds):
		ddl = strings.Replace(ddl, workKinds, taskKinds, 1)
	case strings.Contains(ddl, originalKinds+")"):
		ddl = strings.Replace(ddl, originalKinds, taskKinds, 1)
	default:
		return fmt.Errorf("board migration: unrecognized kind constraint")
	}
	// Capture every explicit index/trigger before dropping the old parent.
	rows, err := tx.Query(`SELECT sql FROM sqlite_master WHERE tbl_name='hera_board_items' AND type IN ('index','trigger') AND sql IS NOT NULL`)
	if err != nil {
		return err
	}
	var dependentDDL []string
	for rows.Next() {
		var s string
		if err = rows.Scan(&s); err != nil {
			rows.Close()
			return err
		}
		dependentDDL = append(dependentDDL, s)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	var seq int64
	if err = tx.QueryRow(`SELECT COALESCE((SELECT seq FROM sqlite_sequence WHERE name='hera_board_items'),0)`).Scan(&seq); err != nil {
		return err
	}
	ddl = strings.Replace(ddl, "hera_board_items", "hera_board_items_new", 1)
	if _, err = tx.Exec(ddl); err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT INTO hera_board_items_new SELECT * FROM hera_board_items; DROP TABLE hera_board_items; ALTER TABLE hera_board_items_new RENAME TO hera_board_items;`); err != nil {
		return err
	}
	if _, err = tx.Exec(`ALTER TABLE hera_board_items ADD COLUMN task_data TEXT NOT NULL DEFAULT '';
		ALTER TABLE hera_board_items ADD COLUMN task_evidence TEXT NOT NULL DEFAULT '';`); err != nil {
		return err
	}
	for _, s := range dependentDDL {
		if _, err = tx.Exec(s); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(`UPDATE sqlite_sequence SET seq=MAX(seq,?) WHERE name='hera_board_items'`, seq); err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT INTO sqlite_sequence(name,seq) SELECT 'hera_board_items',? WHERE ?>0
		AND NOT EXISTS(SELECT 1 FROM sqlite_sequence WHERE name='hera_board_items')`, seq, seq); err != nil {
		return err
	}
	rows, err = tx.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	broken := rows.Next()
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if broken {
		return fmt.Errorf("board migration: foreign key integrity check failed")
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	uxlog.Log("[board] kind migration succeeded")
	return nil
}

// The table rebuild copies board display data used by the local approval
// authority. Takk items may share IDs with legacy rows, but the foreign key
// and cross-table reads end after the one-time schema upgrade.
func (d *DB) migrateResidentApprovalBoard() error {
	return d.WithTx(func(tx *sql.Tx) error {
		var legacy int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_list('resident_approvals') WHERE "table"='hera_board_items'`).Scan(&legacy); err != nil {
			return err
		}
		if legacy == 0 {
			return nil
		}
		_, err := tx.Exec(`
			ALTER TABLE resident_approvals RENAME TO resident_approvals_legacy;
			CREATE TABLE resident_approvals (
				board_id INTEGER PRIMARY KEY,
				role_id INTEGER NOT NULL REFERENCES hera_roles(id) ON DELETE CASCADE,
				identity TEXT NOT NULL,
				launch TEXT NOT NULL,
				created_at TEXT NOT NULL,
				state TEXT NOT NULL,
				expires_at TEXT NOT NULL,
				call_key TEXT NOT NULL DEFAULT '',
				decided_at TEXT NOT NULL DEFAULT '',
				closed_at TEXT NOT NULL DEFAULT '',
				superseded_by INTEGER NOT NULL DEFAULT 0,
				body TEXT NOT NULL DEFAULT '',
				board_note TEXT NOT NULL DEFAULT '',
				board_resolver TEXT NOT NULL DEFAULT '',
				board_updated_at TEXT NOT NULL DEFAULT ''
			);
			INSERT INTO resident_approvals
				SELECT a.board_id,a.role_id,a.identity,a.launch,a.created_at,a.state,a.expires_at,
					a.call_key,a.decided_at,a.closed_at,a.superseded_by,b.body,b.resolution_note,b.resolved_by,b.updated_at
				FROM resident_approvals_legacy a JOIN hera_board_items b ON b.id=a.board_id;
			DROP TABLE resident_approvals_legacy;
			CREATE INDEX idx_resident_approval_identity ON resident_approvals(identity,board_id);
			CREATE INDEX idx_resident_approval_open ON resident_approvals(state,call_key);
		`)
		return err
	})
}
