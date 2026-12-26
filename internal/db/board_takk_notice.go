package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// HasTakkBoardNotice also recognizes a notice whose messages have been read.
func (d *DB) HasTakkBoardNotice(noticeID int64) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var found bool
	err := d.conn.QueryRow(`SELECT EXISTS(SELECT 1 FROM hera_messages WHERE takk_notice_id=?)`, noticeID).Scan(&found)
	return found, err
}

// InsertTakkBoardNotice commits all of a batch's legacy doorbells before Takk
// is acknowledged. The first row identifies the whole transaction on replay.
func (d *DB) InsertTakkBoardNotice(roleID, noticeID int64, sentAt time.Time, messages []HeraMessage) error {
	if noticeID <= 0 || len(messages) == 0 {
		return fmt.Errorf("%w: notice: needs a positive id and at least one message", ErrHeraBoardInvalid)
	}
	return d.WithTx(func(tx *sql.Tx) error {
		for n, m := range messages {
			var key any
			if n == 0 {
				key = noticeID
			}
			var refs []byte
			if len(m.BoardAttachments) > 0 {
				var err error
				refs, err = json.Marshal(m.BoardAttachments)
				if err != nil {
					return fmt.Errorf("encode board attachments: %w", err)
				}
			}
			result, err := tx.Exec(`INSERT INTO hera_messages
				(from_role_id,to_role_id,body,tldr,sent_at,delivery_mode,takk_notice_id,board_attachments)
				VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(takk_notice_id) DO NOTHING`,
				roleID, roleID, m.Body, m.Tldr, formatTime(sentAt), HeraDeliveryPending, key, refs)
			if err != nil {
				return err
			}
			changed, err := result.RowsAffected()
			if err != nil || changed == 0 {
				return err
			}
		}
		return nil
	})
}
