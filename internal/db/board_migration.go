package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"time"
)

// OpenBoardMigrationCopy opens an existing database without running Argus's
// schema upgrades, seeding, or maintenance writes.
func OpenBoardMigrationCopy(path string, readOnly bool) (*DB, error) {
	mode := "rw"
	if readOnly {
		mode = "ro"
	}
	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "mode=" + mode + "&_pragma=busy_timeout(5000)"}
	conn, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	if err := conn.Ping(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &DB{conn: conn}, nil
}

type BoardMigrationMarker struct {
	Done   bool
	Counts json.RawMessage
	Error  string
}

// BoardMigrationStatus is scoped to the configured Takk target.
func (d *DB) BoardMigrationStatus(ctx context.Context, target string) (BoardMigrationMarker, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var exists bool
	err := d.conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='board_migration')`).Scan(&exists)
	if err != nil || !exists {
		return BoardMigrationMarker{}, err
	}
	var marker BoardMigrationMarker
	var counts string
	err = d.conn.QueryRowContext(ctx, `SELECT done, counts, error FROM board_migration WHERE target=?`, target).
		Scan(&marker.Done, &counts, &marker.Error)
	if errors.Is(err, sql.ErrNoRows) {
		return BoardMigrationMarker{}, nil
	}
	marker.Counts = json.RawMessage(counts)
	return marker, err
}

func (d *DB) SetBoardMigrationStatus(ctx context.Context, target string, marker BoardMigrationMarker) error {
	return d.WithTx(func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS board_migration (
			target TEXT PRIMARY KEY, done INTEGER NOT NULL, counts TEXT NOT NULL, error TEXT NOT NULL
		)`); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO board_migration(target,done,counts,error) VALUES(?,?,?,?)
			ON CONFLICT(target) DO UPDATE SET done=excluded.done, counts=excluded.counts, error=excluded.error
			WHERE done != excluded.done OR counts != excluded.counts OR error != excluded.error`,
			target, marker.Done, string(marker.Counts), marker.Error)
		return err
	})
}

type LegacyBoardOwner struct {
	RoleID int64
	Title  string
	Solo   bool
}

type LegacyBoardItem struct {
	HeraBoardItem
	TaskData, TaskEvidence json.RawMessage
}

type LegacyBoardSnapshot struct {
	Owners   []LegacyBoardOwner
	Items    []LegacyBoardItem
	Receipts []HeraBoardFYIActionReceipt
}

// ReadLegacyBoards takes one SQLite snapshot of all board history, including
// archived roles and the original authored Task data and evidence.
func (d *DB) ReadLegacyBoards(ctx context.Context) (LegacyBoardSnapshot, error) {
	var snapshot LegacyBoardSnapshot
	err := d.WithTx(func(tx *sql.Tx) error {
		owners, err := tx.QueryContext(ctx, `SELECT r.id, COALESCE(t.name,o.name), o.solo_task_id IS NOT NULL
			FROM hera_roles r JOIN hera_orchestrators o ON o.id=r.orchestrator_id
			LEFT JOIN tasks t ON t.id=o.solo_task_id
			WHERE r.kind='coordinator' OR EXISTS (SELECT 1 FROM hera_board_items i WHERE i.role_id=r.id)
			ORDER BY r.id`)
		if err != nil {
			return err
		}
		defer owners.Close()
		for owners.Next() {
			var o LegacyBoardOwner
			if err := owners.Scan(&o.RoleID, &o.Title, &o.Solo); err != nil {
				return err
			}
			snapshot.Owners = append(snapshot.Owners, o)
		}
		if err := owners.Err(); err != nil {
			return err
		}
		items, err := tx.QueryContext(ctx, `SELECT `+boardColumns+` FROM hera_board_items ORDER BY id`)
		if err != nil {
			return err
		}
		defer items.Close()
		for items.Next() {
			i, err := scanLegacyBoardItem(items)
			if err != nil {
				return fmt.Errorf("read legacy item %d: %w", i.ID, err)
			}
			snapshot.Items = append(snapshot.Items, i)
		}
		if err := items.Err(); err != nil {
			return err
		}
		receipts, err := tx.QueryContext(ctx, `SELECT role_id, action_id, fingerprint, receipt
			FROM hera_board_fyi_receipts ORDER BY role_id, action_id`)
		if err != nil {
			return err
		}
		defer receipts.Close()
		for receipts.Next() {
			var r HeraBoardFYIActionReceipt
			var role int64
			var id, fingerprint, raw string
			if err := receipts.Scan(&role, &id, &fingerprint, &raw); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(raw), &r); err != nil {
				return fmt.Errorf("read legacy board receipt %d/%s: %w", role, id, err)
			}
			if r.RoleID != role || r.ActionID != id || r.Fingerprint != fingerprint {
				return fmt.Errorf("legacy board receipt %d/%s has inconsistent identity (item %d)", role, id, r.ItemID)
			}
			snapshot.Receipts = append(snapshot.Receipts, r)
		}
		return receipts.Err()
	})
	return snapshot, err
}

func scanLegacyBoardItem(row rowScanner) (LegacyBoardItem, error) {
	var item LegacyBoardItem
	var created, updated, structured, task, evidence string
	var deferred, started sql.NullString
	i := &item.HeraBoardItem
	err := row.Scan(&i.ID, &i.RoleID, &i.Kind, &i.Subject, &i.Body, &created, &updated, &i.Read, &i.Resolved,
		&i.ResolvedBy, &i.ResolutionNote, &structured, &i.ResolutionChoice, &i.ApprovalState, &i.Blocking, &i.Trigger,
		&i.TriggerPending, &i.Command, &deferred, &started, &task, &evidence)
	if err != nil {
		return item, err
	}
	if structured != "" {
		if err := json.Unmarshal([]byte(structured), &i.Structured); err != nil {
			return item, err
		}
	}
	i.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return item, err
	}
	i.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	if err != nil {
		return item, err
	}
	for _, date := range []struct {
		source sql.NullString
		dest   **time.Time
	}{{deferred, &i.DeferredAt}, {started, &i.StartedAt}} {
		if date.source.Valid {
			at, err := time.Parse(time.RFC3339Nano, date.source.String)
			if err != nil {
				return item, err
			}
			*date.dest = &at
		}
	}
	item.TaskData, item.TaskEvidence = json.RawMessage(task), json.RawMessage(evidence)
	return item, nil
}
