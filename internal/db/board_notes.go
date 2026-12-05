package db

import (
	"database/sql"
	"errors"
)

// Takk cannot accept NUL bytes in response text. Argus's dismissal endpoint
// accepts them, so retain the exact note independently of the transport marker.
const boardNotesSchema = `CREATE TABLE IF NOT EXISTS board_notes (
	role_id INTEGER NOT NULL REFERENCES hera_roles(id) ON DELETE CASCADE,
	item_id INTEGER NOT NULL,
	marker TEXT NOT NULL,
	note TEXT NOT NULL,
	PRIMARY KEY(role_id,item_id,marker)
)`

func (d *DB) SaveBoardNote(roleID, itemID int64, marker, note string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.conn.Exec(`INSERT INTO board_notes(role_id,item_id,marker,note) VALUES (?,?,?,?)`, roleID, itemID, marker, note)
	return err
}

func (d *DB) BoardNote(roleID, itemID int64, marker string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var note string
	err := d.conn.QueryRow(`SELECT note FROM board_notes WHERE role_id=? AND item_id=? AND marker=?`, roleID, itemID, marker).Scan(&note)
	if errors.Is(err, sql.ErrNoRows) {
		return marker, nil
	}
	return note, err
}
