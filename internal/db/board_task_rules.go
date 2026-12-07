package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// PrepareHeraBoardTask uses the same owner, role-link, and state rules as the
// SQLite store while taking the current authored state from the board store.
func (d *DB) PrepareHeraBoardTask(roleID int64, before *HeraBoardTask, patch *HeraBoardTaskPatch, now time.Time) (*HeraBoardTask, error) {
	var task *HeraBoardTask
	err := d.WithTx(func(tx *sql.Tx) error {
		if err := boardTaskOwner(tx, roleID); err != nil {
			return err
		}
		record, observed, err := mergeBoardTask(tx, roleID, before, patch, now)
		if err != nil {
			return err
		}
		task = projectBoardTask(record, observed, now, false)
		return nil
	})
	return task, err
}

// BoardTaskStorage preserves non-projected evidence and the head-bound grant.
func BoardTaskStorage(t *HeraBoardTask) (json.RawMessage, json.RawMessage, error) {
	authored, observed, err := encodeBoardTask(t.record, t.observation)
	return json.RawMessage(authored), json.RawMessage(observed), err
}

// ProjectStoredBoardTask recalculates freshness and effective state on read.
func ProjectStoredBoardTask(record, evidence json.RawMessage, now time.Time, resolved bool) (*HeraBoardTask, error) {
	return scanBoardTask(string(record), string(evidence), now, resolved)
}

// CheckBoardTaskResolution validates a task's terminal outcome and note.
func CheckBoardTaskResolution(outcome, note string) error {
	switch {
	case !utf8.ValidString(note):
		return fmt.Errorf("%w: note: must be valid UTF-8", ErrHeraBoardInvalid)
	case outcome != "done" && outcome != "dropped":
		return fmt.Errorf("%w: outcome %q: a task resolves as done or dropped", ErrHeraBoardInvalid, outcome)
	case outcome == "dropped" && strings.TrimSpace(note) == "":
		return fmt.Errorf("%w: note: required when dropping a task", ErrHeraBoardInvalid)
	}
	return nil
}

// ResolveHeraBoardTaskState prepares a terminal projection using the same
// tracked-PR verification as the evidence updater.
func (d *DB) ResolveHeraBoardTaskState(i *HeraBoardItem, outcome, note string, now time.Time) (*HeraBoardTask, error) {
	if err := CheckBoardTaskResolution(outcome, note); err != nil {
		return nil, err
	}
	var task *HeraBoardTask
	err := d.WithTx(func(tx *sql.Tx) error {
		if err := boardTaskOwner(tx, i.RoleID); err != nil {
			return err
		}
		record, observed, err := settleBoardTask(tx, i.Task, outcome)
		if err != nil {
			return err
		}
		task = projectBoardTask(record, observed, now, true)
		return nil
	})
	return task, err
}
