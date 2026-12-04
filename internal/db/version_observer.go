package db

import (
	"context"
	"database/sql"
)

// DataVersionObserver reads PRAGMA data_version from a dedicated connection.
// Every write through DB, or from another process, therefore changes its
// value. The value is meaningful only for the lifetime of this observer.
type DataVersionObserver struct {
	conn *sql.Conn
}

// ObserveDataVersion reserves a read connection for the caller to close. An
// in-memory DB has only one connection and cannot supply an observer.
func (d *DB) ObserveDataVersion(ctx context.Context) (*DataVersionObserver, error) {
	if d.sessionLockDir == "" {
		return nil, nil
	}
	conn, err := d.conn.Conn(ctx)
	if err != nil {
		return nil, err
	}
	return &DataVersionObserver{conn: conn}, nil
}

func (o *DataVersionObserver) Version(ctx context.Context) (int64, error) {
	var version int64
	err := o.conn.QueryRowContext(ctx, "PRAGMA data_version").Scan(&version)
	return version, err
}

func (o *DataVersionObserver) Close() error { return o.conn.Close() }
