package daemon

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestRehearseBoardMigration(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "data.sql")
	database, err := db.Open(path)
	testutil.NoError(t, err)
	testutil.NoError(t, database.Close())
	dir := filepath.Join(t.TempDir(), "takk")
	preview, err := RehearseBoardMigration(ctx, path, dir, true, false)
	testutil.NoError(t, err)
	_, err = os.Stat(dir)
	testutil.ErrorIs(t, err, os.ErrNotExist)
	database, err = db.OpenBoardMigrationCopy(path, true)
	testutil.NoError(t, err)
	target := takkconn.MigrationTarget(config.BoardConfig{}, dir)
	marker, err := database.BoardMigrationStatus(ctx, target)
	testutil.NoError(t, err)
	testutil.Equal(t, marker.Done, false)

	report, err := RehearseBoardMigration(ctx, path, dir, false, false)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, report, preview)
	marker, err = database.BoardMigrationStatus(ctx, target)
	testutil.NoError(t, err)
	testutil.Equal(t, marker.Done, true)
	testutil.NoError(t, database.Close())
	again, err := RehearseBoardMigration(ctx, path, dir, false, false)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, again, preview)
}

func TestRehearsalProtectsLivePaths(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx := t.Context()
	liveDB, err := db.Open(db.DefaultPath())
	testutil.NoError(t, err)
	testutil.NoError(t, liveDB.Close())
	_, err = RehearseBoardMigration(ctx, db.DefaultPath(), t.TempDir(), true, false)
	testutil.Contains(t, err.Error(), "use a copy")

	liveDir := takkconn.DataDir()
	testutil.NoError(t, os.MkdirAll(liveDir, 0o700))
	alias := filepath.Join(t.TempDir(), "alias")
	testutil.NoError(t, os.Symlink(liveDir, alias))
	for _, dir := range []string{liveDir, alias, filepath.Join(alias, "new-subdir")} {
		t.Run(dir, func(t *testing.T) {
			_, _, err := boardMigrationTarget(dir, false)
			testutil.Contains(t, err.Error(), "without --allow-live-target")
			_, live, err := boardMigrationTarget(dir, true)
			testutil.NoError(t, err)
			testutil.Equal(t, live, true)
		})
	}

	path := filepath.Join(t.TempDir(), "copy.sql")
	missing := filepath.Join(t.TempDir(), "missing.sql")
	_, err = RehearseBoardMigration(ctx, missing, liveDir, false, true)
	testutil.ErrorIs(t, err, os.ErrNotExist)
	copyDB, err := db.Open(path)
	testutil.NoError(t, err)
	testutil.NoError(t, copyDB.Close())
	lock, err := acquireSingletonLock(daemonLockPath(DefaultSocketPath()), 0)
	testutil.NoError(t, err)
	defer lock.Close() //nolint:errcheck
	_, err = RehearseBoardMigration(ctx, path, liveDir, false, true)
	testutil.ErrorIs(t, err, ErrDaemonAlreadyRunning)
}

func TestMigrateExternalBoardOnStartup(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx := t.Context()
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	dir := t.TempDir()
	host, err := startBoard(ctx, config.BoardConfig{HumanName: "Aaron"}, dir)
	testutil.NoError(t, err)
	t.Cleanup(host.stop)
	d := &Daemon{db: database}
	cfg := config.BoardConfig{Backend: "takk", URL: host.endpoint.URL}
	err = d.migrateBoardOnStartup(ctx, cfg, nil)
	testutil.Contains(t, err.Error(), "requires [board] token_file")
	cfg.TokenFile = filepath.Join(dir, takkconn.TokenFileName)
	testutil.NoError(t, d.migrateBoardOnStartup(ctx, cfg, nil))
	host.stop()
	testutil.NoError(t, d.migrateBoardOnStartup(ctx, cfg, nil))
}
