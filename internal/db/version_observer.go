package db

import (
	"context"
	"database/sql"
	"log/slog"
	"time"
)

// DataVersionObserver reads PRAGMA data_version from a dedicated connection.
// Every write through DB, or from another process, therefore changes its
// value. The value is meaningful only for the lifetime of this observer.
type DataVersionObserver struct {
	db   *sql.DB
	gate chan struct{}
	conn *sql.Conn

	closed       bool
	reconnecting bool
	lastRaw      int64
	version      int64
	retryAt      time.Time
}

const dataVersionReconnectDelay = 50 * time.Millisecond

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
	return &DataVersionObserver{db: d.conn, conn: conn, gate: make(chan struct{}, 1)}, nil
}

func (o *DataVersionObserver) Version(ctx context.Context) (int64, error) {
	select {
	case o.gate <- struct{}{}:
		defer func() { <-o.gate }()
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	if o.closed {
		return 0, sql.ErrConnDone
	}
	if o.conn == nil {
		timer := time.NewTimer(time.Until(o.retryAt))
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-timer.C:
		}
		conn, err := o.db.Conn(ctx)
		if err != nil {
			o.retryAt = time.Now().Add(dataVersionReconnectDelay)
			return 0, err
		}
		o.conn = conn
		// PRAGMA counters are connection-local. Force a new sequence
		// value even when the replacement reports the same raw counter.
		o.lastRaw = -1
	}
	var raw int64
	if err := o.conn.QueryRowContext(ctx, "PRAGMA data_version").Scan(&raw); err != nil {
		if ctx.Err() == nil {
			_ = o.conn.Close()
			o.conn = nil
			o.retryAt = time.Now().Add(dataVersionReconnectDelay)
			if !o.reconnecting {
				slog.Warn("[decide] SQLite version observer disconnected", "err", err)
				o.reconnecting = true
			}
		}
		return 0, err
	}
	if o.version == 0 || raw != o.lastRaw {
		o.lastRaw = raw
		o.version++
	}
	if o.reconnecting {
		slog.Info("[decide] SQLite version observer reconnected")
		o.reconnecting = false
	}
	return o.version, nil
}

func (o *DataVersionObserver) Close() error {
	o.gate <- struct{}{}
	defer func() { <-o.gate }()
	o.closed = true
	if o.conn == nil {
		return nil
	}
	err := o.conn.Close()
	o.conn = nil
	return err
}
