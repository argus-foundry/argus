package db

import (
	"database/sql"
	"errors"
	"time"
)

// The table rebuild copies board display data used by the local approval
// authority. Takk items may share IDs with legacy rows, but the foreign key
// and cross-table reads are no longer needed.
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

type ResidentApprovalBoardState struct {
	State, Note, Resolver string
	UpdatedAt             time.Time
}

// ResidentApprovalBoardStates supplies one local snapshot per role, including
// pending close operations that have yet to reach Takk.
func (d *DB) ResidentApprovalBoardStates(roleID int64) (map[int64]ResidentApprovalBoardState, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	rows, err := d.conn.Query(`SELECT board_id,state,board_note,board_resolver,board_updated_at FROM resident_approvals WHERE role_id=?`, roleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := make(map[int64]ResidentApprovalBoardState)
	for rows.Next() {
		var id int64
		var state ResidentApprovalBoardState
		var updated string
		if err := rows.Scan(&id, &state.State, &state.Note, &state.Resolver, &updated); err != nil {
			return nil, err
		}
		state.UpdatedAt = parseTime(updated)
		states[id] = state
	}
	return states, rows.Err()
}

func (d *DB) ResidentApprovalResponseError(id int64, now time.Time) error {
	return d.WithTx(func(tx *sql.Tx) error {
		return residentApprovalStateErrTx(tx, id, now)
	})
}

func (d *DB) WithdrawResidentApproval(id int64, note string, now time.Time) error {
	return d.WithTx(func(tx *sql.Tx) error {
		return d.withdrawResidentApprovalTx(tx, id, note, now)
	})
}

var errApprovalNeedsItem = errors.New("resident approval needs an external decision item")
