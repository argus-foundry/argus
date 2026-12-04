package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/argus-foundry/argus/internal/config"

	_ "modernc.org/sqlite"
)

const schemaVersion = 2

// DB is the SQLite-backed data store for tasks, projects, backends, and config.
type DB struct {
	externalBoard atomic.Bool
	conn          *sql.DB
	mu            sync.Mutex
	// resultMu orders result commits through publication without holding mu in the sink.
	resultMu sync.Mutex
	// Disk-backed handles share this directory with other processes. Memory
	// databases use their own map since they have no on-disk identity.
	sessionLockDir string
	sessionLocks   sync.Map
	// Timer DDL is deferred so ordinary task/test DBs pay no setup cost.
	// Guarded by mu; only successful initialization is cached.
	residentTimersReady bool

	// cfgLoader overlays ~/.argus/config.toml (next to the DB file) onto the
	// assembled Config in Config(). Nil for in-memory/test DBs so they never
	// read the real user file.
	cfgLoader *config.FileLoader
}

// DataDir returns the argus data directory (~/.argus).
func DataDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".argus")
}

// DefaultPath returns the default database path.
func DefaultPath() string {
	return filepath.Join(DataDir(), "data.sql")
}

// Open opens (or creates) the SQLite database at path.
// It creates tables if needed, seeds defaults, and fixes outdated backends.
func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("creating data dir: %w", err)
	}

	// foreign_keys(on) makes the hera_* table FK cascades (orchestrator → roles →
	// bindings / role_status) actually fire. SQLite defaults foreign_keys OFF
	// per-connection; the modernc _pragma DSN applies it to every pooled
	// connection. Safe for the rest of the schema — no other table declares an
	// FK, so enabling enforcement is a no-op for them.
	conn, err := sql.Open("sqlite", path+"?_pragma=journal_mode(wal)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(on)")
	if err != nil {
		return nil, fmt.Errorf("opening database: %w", err)
	}

	// config.toml lives next to the DB file (~/.argus/config.toml), so deriving
	// the path from the DB path keeps tests pointed at their temp dir.
	d := &DB{conn: conn, cfgLoader: config.NewFileLoader(filepath.Join(filepath.Dir(path), config.FileName))}
	if err := d.createTables(); err != nil {
		conn.Close()
		return nil, err
	}
	canonicalPath, err := filepath.EvalSymlinks(path)
	if err == nil {
		canonicalPath, err = filepath.Abs(canonicalPath)
	}
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("resolving database path: %w", err)
	}
	d.sessionLockDir = canonicalPath + ".session-locks"
	if err := d.migrate(); err != nil {
		conn.Close()
		return nil, err
	}
	if err := d.fixupBackends(); err != nil {
		conn.Close()
		return nil, err
	}
	if err := d.sweepLegacyKeybindings(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	d.markExistingResident()
	return d, nil
}

// OpenInMemory creates an in-memory database for testing.
func OpenInMemory() (*DB, error) {
	// Match Open: enable FK enforcement so hera_* cascade tests exercise the
	// same behavior as production.
	// Each connection is a clone of a once-built migrated template (see
	// memtemplate.go); Open(path) still replays the real migrations.
	conn := sql.OpenDB(&memConnector{})
	// Connect eagerly so a template build failure is returned here instead of
	// surfacing from the first query.
	if err := conn.Ping(); err != nil {
		_ = conn.Close()
		return nil, err
	}

	d := &DB{conn: conn}
	// Seed defaults for in-memory (no migration from files).
	if err := d.seedDefaults(); err != nil {
		conn.Close()
		return nil, err
	}
	if err := d.sweepLegacyKeybindings(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return d, nil
}

// Close closes the database connection.
func (d *DB) Close() error {
	return d.conn.Close()
}

// WithTx executes fn within a transaction, holding the DB mutex for the
// duration. If fn returns an error, the transaction is rolled back; otherwise
// it is committed.
//
// IMPORTANT: fn must operate on the provided *sql.Tx directly. It MUST NOT
// call any *DB methods (Get, Update, Tasks, etc.) as d.mu is held for the
// duration and Go's sync.Mutex is not reentrant — doing so will deadlock.
func (d *DB) WithTx(fn func(tx *sql.Tx) error) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	tx, err := d.conn.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// DataVersion returns SQLite's PRAGMA data_version counter for this
// connection: a cheap (near-O(1)) fingerprint that changes whenever ANY
// OTHER connection commits a write to this database file (confirmed to work
// identically in WAL mode, which this DB always opens with). It is a
// cache-invalidation probe, not a general change feed: SQLite does NOT bump
// the value THIS connection reads back for a write made through itself (the
// documented same-connection blind spot — verified against this driver).
// Callers that also write through d must pair this with their own explicit
// invalidation for writes made via this connection rather than relying on
// the returned value alone. See gotchas/hera-view.md.
func (d *DB) DataVersion() (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	var v int64
	if err := d.conn.QueryRow(`PRAGMA data_version`).Scan(&v); err != nil {
		return 0, fmt.Errorf("data_version: %w", err)
	}
	return v, nil
}

// --- Helpers ---

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339Nano)
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

// generateID returns a digit-only string. The HTTP API and the SPA
// interpolate task IDs into URL paths without encoding (e.g.
// `/api/tasks/${taskId}/git/diff?...`), so the format must stay URL-safe.
// If this ever changes to UUIDs/slugs, audit those callers.
func generateID() string {
	return fmt.Sprintf("%d", time.Now().UnixNano())
}

// splitCSV splits a comma-separated string into trimmed non-empty parts.
func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	var result []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}
