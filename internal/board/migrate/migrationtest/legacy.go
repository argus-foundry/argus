// Package migrationtest seeds legacy fixtures for the Takk importer.
package migrationtest

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/argus-foundry/argus/internal/db"
)

func Post(d *db.DB, role int64, kind, subject, body string) (*db.HeraBoardItem, error) {
	return Put(d, db.HeraBoardItem{RoleID: role, Kind: kind, Subject: subject, Body: body})
}

func Put(d *db.DB, item db.HeraBoardItem) (*db.HeraBoardItem, error) {
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now().UTC()
	}
	if item.UpdatedAt.IsZero() {
		item.UpdatedAt = item.CreatedAt
	}
	structure, err := db.EncodeBoardStructure(item.Kind, item.Structured)
	if err != nil {
		return nil, err
	}
	stamp := func(t *time.Time) any {
		if t == nil {
			return nil
		}
		return t.Format(time.RFC3339Nano)
	}
	var task, evidence json.RawMessage
	if item.Task != nil {
		task, evidence, err = db.BoardTaskStorage(item.Task)
		if err != nil {
			return nil, err
		}
	}
	err = d.WithTx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO hera_board_items
  (role_id,kind,subject,body,created_at,updated_at,structured,is_read,resolved,resolved_by,resolution_choice,resolution_note,
   blocking,trigger,trigger_pending,command,deferred_at,started_at,task_data,task_evidence)
   VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			item.RoleID, item.Kind, item.Subject, item.Body, item.CreatedAt.Format(time.RFC3339Nano), item.UpdatedAt.Format(time.RFC3339Nano),
			structure, item.Read, item.Resolved, item.ResolvedBy, item.ResolutionChoice, item.ResolutionNote,
			item.Blocking, item.Trigger, item.TriggerPending, item.Command, stamp(item.DeferredAt), stamp(item.StartedAt), string(task), string(evidence))
		if err != nil {
			return err
		}
		item.ID, err = res.LastInsertId()
		return err
	})
	return &item, err
}

func EditBody(d *db.DB, id int64, body string) error {
	return d.WithTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE hera_board_items SET body=? WHERE id=?`, body, id)
		return err
	})
}

func Receipt(d *db.DB, receipt db.HeraBoardFYIActionReceipt) error {
	receipt.Fingerprint = fmt.Sprintf("%x", sha256.Sum256([]byte(receipt.ActionID)))
	raw, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	return d.WithTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO hera_board_fyi_receipts(role_id,action_id,fingerprint,receipt) VALUES (?,?,?,?)`,
			receipt.RoleID, receipt.ActionID, receipt.Fingerprint, string(raw))
		return err
	})
}

func Solo(d *db.DB, taskID, kind, subject, body string) (*db.HeraBoardItem, error) {
	binding, err := d.EnsureHeraTaskBoard(taskID, func(int64) error { return nil })
	if err != nil {
		return nil, err
	}
	return Post(d, binding.RoleID, kind, subject, body)
}
