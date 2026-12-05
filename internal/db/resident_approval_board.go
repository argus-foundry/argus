package db

import (
	"database/sql"
	"errors"
	"time"
)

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
