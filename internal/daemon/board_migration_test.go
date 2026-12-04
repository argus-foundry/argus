package daemon

import (
	"fmt"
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
	preview, err := RehearseBoardMigration(ctx, path, dir, true)
	testutil.NoError(t, err)
	_, err = os.Stat(dir)
	testutil.ErrorIs(t, err, os.ErrNotExist)
	database, err = db.OpenBoardMigrationCopy(path, true)
	testutil.NoError(t, err)
	target := takkconn.MigrationTarget(config.BoardConfig{}, dir)
	marker, err := database.BoardMigrationStatus(ctx, target)
	testutil.NoError(t, err)
	testutil.Equal(t, marker.Done, false)

	report, err := RehearseBoardMigration(ctx, path, dir, false)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, report, preview)
	marker, err = database.BoardMigrationStatus(ctx, target)
	testutil.NoError(t, err)
	testutil.Equal(t, marker.Done, true)
	testutil.NoError(t, database.Close())
	again, err := RehearseBoardMigration(ctx, path, dir, false)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, again, preview)
}

func TestRehearsalProtectsLivePaths(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx := t.Context()
	liveDB, err := db.Open(db.DefaultPath())
	testutil.NoError(t, err)
	testutil.NoError(t, liveDB.Close())
	_, err = RehearseBoardMigration(ctx, db.DefaultPath(), t.TempDir(), true)
	testutil.Contains(t, err.Error(), "use a copy")

	liveDir := takkconn.DataDir()
	testutil.NoError(t, os.MkdirAll(liveDir, 0o700))
	alias := filepath.Join(t.TempDir(), "alias")
	testutil.NoError(t, os.Symlink(liveDir, alias))
	for _, dir := range []string{liveDir, alias, filepath.Join(alias, "new-subdir")} {
		t.Run(dir, func(t *testing.T) {
			_, err := boardMigrationTarget(dir)
			testutil.Contains(t, err.Error(), "scratch Takk directory")
		})
	}

	path := filepath.Join(t.TempDir(), "copy.sql")
	missing := filepath.Join(t.TempDir(), "missing.sql")
	_, err = RehearseBoardMigration(ctx, missing, liveDir, false)
	testutil.ErrorIs(t, err, os.ErrNotExist)
	copyDB, err := db.Open(path)
	testutil.NoError(t, err)
	testutil.NoError(t, copyDB.Close())
	scratch := t.TempDir()
	lock, err := acquireSingletonLock(filepath.Join(scratch, "argus-migration.lock"), 0)
	testutil.NoError(t, err)
	defer lock.Close() //nolint:errcheck
	_, err = RehearseBoardMigration(ctx, path, scratch, false)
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
	o, err := database.CreateHeraOrchestrator("New legacy team", "")
	testutil.NoError(t, err)
	role, err := database.CreateHeraRole(db.CreateHeraRoleInput{OrchestratorID: o.ID, Name: "coord", Kind: db.HeraKindCoordinator})
	testutil.NoError(t, err)
	item, err := database.PostHeraBoardItem(role.ID, "fyi", "Created after first migration", "")
	testutil.NoError(t, err)
	testutil.NoError(t, d.migrateBoardOnStartup(ctx, cfg, nil))
	conn, err := takkconn.Open(cfg)
	testutil.NoError(t, err)
	got, err := conn.GetItem(ctx, item.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, got.Subject, item.Subject)
	second, err := database.PostHeraBoardItem(role.ID, "fyi", "Another legacy write", "")
	testutil.NoError(t, err)
	testutil.NoError(t, d.migrateBoardOnStartup(ctx, cfg, nil))
	kept, err := conn.GetItem(ctx, item.ID)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, kept, got)
	appended, err := conn.GetItem(ctx, second.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, appended.Subject, second.Subject)
	host.stop()
	testutil.NoError(t, d.migrateBoardOnStartup(ctx, cfg, nil))
}

func TestRehearsalRejectsInvalidTargetPaths(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "copy.sql")
	database, err := db.Open(path)
	testutil.NoError(t, err)
	testutil.NoError(t, database.Close())
	for _, tc := range []struct {
		name string
		make func(*testing.T, string)
		want string
	}{
		{"symlink loop", func(t *testing.T, path string) {
			t.Helper()
			testutil.NoError(t, os.Symlink(path, path))
		}, "too many links"},
		{"existing file", func(t *testing.T, path string) {
			t.Helper()
			testutil.NoError(t, os.WriteFile(path, nil, 0o600))
		}, "not a directory"},
		{"invalid target token", func(t *testing.T, path string) {
			t.Helper()
			testutil.NoError(t, os.Mkdir(path, 0o700))
			testutil.NoError(t, os.WriteFile(filepath.Join(path, takkconn.TokenFileName), []byte("two tokens"), 0o600))
		}, "must contain one token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "target")
			tc.make(t, dir)
			_, err := RehearseBoardMigration(t.Context(), path, dir, false)
			testutil.Contains(t, fmt.Sprint(err), tc.want)
		})
	}
}
