package db

import (
	"database/sql"
	"encoding/json"
)

// BoardJob is work committed with local lifecycle state and applied by the
// board adapter. Job payloads do not refer to SQLite board rows.
type BoardJob struct {
	ID      int64 `json:"-"`
	Op      string
	RoleID  int64
	ItemID  int64
	Target  int64
	Subject string
	Kind    string
	Body    string
}

const boardJobsSchema = `CREATE TABLE IF NOT EXISTS board_jobs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	payload TEXT NOT NULL,
 attempts INTEGER NOT NULL DEFAULT 0,
 failure TEXT NOT NULL DEFAULT ''
)`

func enqueueBoardJob(tx *sql.Tx, job BoardJob) error {
	payload, err := json.Marshal(job)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO board_jobs(payload) VALUES (?)`, string(payload))
	return err
}

func (d *DB) PendingBoardJobs() ([]BoardJob, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	rows, err := d.conn.Query(`SELECT id,payload FROM board_jobs WHERE failure='' ORDER BY attempts,id LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []BoardJob
	for rows.Next() {
		var job BoardJob
		var id int64
		var payload []byte
		if err := rows.Scan(&id, &payload); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(payload, &job); err != nil {
			return nil, err
		}
		job.ID = id
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

// RetryBoardJob moves a transient failure behind fresh work. Permanent
// failures remain recorded for diagnosis and leave the runnable queue.
func (d *DB) RetryBoardJob(id int64, failure string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.conn.Exec(`UPDATE board_jobs SET attempts=attempts+1,failure=? WHERE id=? AND failure=''`, failure, id)
	return err
}

func (d *DB) CompleteBoardJob(id int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.conn.Exec(`DELETE FROM board_jobs WHERE id=?`, id)
	return err
}

// UseExternalBoard routes writes incidental to task transactions into the
// durable outbox. Select it before publishing the database to server callers.
func (d *DB) UseExternalBoard() { d.externalBoard.Store(true) }
