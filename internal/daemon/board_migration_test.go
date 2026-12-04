package daemon

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/board/migrate"
	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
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

func TestTakkDaemonWritesKeepLegacyBoardDigest(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx := t.Context()
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	team, err := database.CreateHeraOrchestrator("migration cycle", "")
	testutil.NoError(t, err)
	coord, err := database.CreateHeraRole(db.CreateHeraRoleInput{
		OrchestratorID: team.ID, Kind: db.HeraKindCoordinator, Name: "coord",
	})
	testutil.NoError(t, err)
	legacy, err := board.SQLite(database).PostHeraBoardItem(coord.ID, "fyi", "Before cutover", "")
	testutil.NoError(t, err)
	before, err := database.ReadLegacyBoards(ctx)
	testutil.NoError(t, err)
	dir := t.TempDir()
	host, err := startBoard(ctx, config.BoardConfig{HumanName: "Aaron"}, dir)
	testutil.NoError(t, err)
	t.Cleanup(host.stop)
	cfg := config.BoardConfig{Backend: "takk", URL: host.endpoint.URL, TokenFile: filepath.Join(dir, takkconn.TokenFileName)}
	d := New(database)
	testutil.NoError(t, d.migrateBoardOnStartup(ctx, cfg, nil))
	d.board = board.ForServer(ctx, database, cfg, nil)
	item, err := d.board.PostHeraBoardItem(coord.ID, "decision", "After cutover", "")
	testutil.NoError(t, err)
	testutil.True(t, item.ID > legacy.ID)
	result, err := d.board.AnswerHeraBoardItems(coord.ID, []db.HeraBoardAnswer{
		{ActionID: "cutover-test", ItemID: item.ID, ExpectedUpdatedAt: item.UpdatedAt, Choice: "other", Note: "Continue"},
	})
	testutil.NoError(t, err)
	testutil.Equal(t, result[0].Outcome, "resolved")
	testutil.NoError(t, d.board.ResolveHeraBoardItem(coord.ID, legacy.ID, "agent", "Settled"))
	closed, err := d.board.ListHeraBoardItems(coord.ID, true)
	testutil.NoError(t, err)
	testutil.Equal(t, len(closed), 2)
	testutil.True(t, closed[0].Resolved && closed[1].Resolved)
	after, err := database.ReadLegacyBoards(ctx)
	testutil.NoError(t, err)
	beforeDigest, err := before.Digest()
	testutil.NoError(t, err)
	afterDigest, err := after.Digest()
	testutil.NoError(t, err)
	testutil.Equal(t, beforeDigest, afterDigest)
	testutil.NoError(t, d.migrateBoardOnStartup(ctx, cfg, nil))
}

func TestTakkStartupAfterSoloPurge(t *testing.T) {
	for _, change := range []string{"purge only", "new legacy row", "changed legacy row", "live Takk changes"} {
		t.Run(change, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			ctx := t.Context()
			database, err := db.OpenInMemory()
			testutil.NoError(t, err)
			t.Cleanup(func() { testutil.NoError(t, database.Close()) })
			legacy := board.SQLite(database)
			task := &model.Task{ID: "purged", Name: "Purged task"}
			testutil.NoError(t, database.Add(task))
			solo, err := legacy.PostHeraTaskBoardItem(task.ID, "fyi", "Keep this history", "", db.HeraBoardMetadataPatch{})
			testutil.NoError(t, err)
			team, err := database.CreateHeraOrchestrator("Remaining team", "")
			testutil.NoError(t, err)
			role, err := database.CreateHeraRole(db.CreateHeraRoleInput{
				OrchestratorID: team.ID, Kind: db.HeraKindCoordinator, Name: "coord",
			})
			testutil.NoError(t, err)
			retained, err := legacy.PostHeraBoardItem(role.ID, "decision", "Continue rollout", "")
			testutil.NoError(t, err)

			dir := t.TempDir()
			host, err := startBoard(ctx, config.BoardConfig{HumanName: "Aaron"}, dir)
			testutil.NoError(t, err)
			t.Cleanup(host.stop)
			cfg := config.BoardConfig{Backend: "takk", URL: host.endpoint.URL, TokenFile: filepath.Join(dir, takkconn.TokenFileName)}
			d := New(database)
			testutil.NoError(t, d.migrateBoardOnStartup(ctx, cfg, nil))
			d.board = board.ForServer(ctx, database, cfg, nil)
			conn, err := takkconn.Open(cfg)
			testutil.NoError(t, err)
			purgedItem, err := conn.GetItem(ctx, solo.ID)
			testutil.NoError(t, err)
			testutil.NoError(t, database.Delete(task.ID))
			_, err = database.HeraRole(solo.RoleID)
			testutil.ErrorIs(t, err, db.ErrHeraNotFound)
			target := takkconn.MigrationTarget(cfg, "")
			needed, err := migrate.NeedsRun(ctx, database, target)
			testutil.NoError(t, err)
			testutil.True(t, needed)

			wantRetained, wantNative := 1, 0
			switch change {
			case "new legacy row":
				_, err := legacy.PostHeraBoardItem(role.ID, "fyi", "Legacy append", "")
				testutil.NoError(t, err)
				wantRetained++
			case "changed legacy row":
				_, err := legacy.UpdateHeraBoardItem(role.ID, retained.ID, retained.Kind, retained.Subject, "Edited on rollback")
				testutil.NoError(t, err)
			case "live Takk changes":
				testutil.NoError(t, d.board.ResolveHeraBoardItem(role.ID, retained.ID, "agent", "Resolved in Takk"))
				_, err := d.board.PostHeraBoardItem(role.ID, "fyi", "Native Takk item", "")
				testutil.NoError(t, err)
				wantNative++
			}

			// Restart Argus while the external Takk service remains running.
			restarted := New(database)
			err = restarted.migrateBoardOnStartup(ctx, cfg, nil)
			if change == "changed legacy row" {
				testutil.Error(t, err)
				testutil.Contains(t, err.Error(), fmt.Sprintf("import item %d", retained.ID))
				restarted.board = board.ForServer(ctx, database, cfg, err)
				_, err = restarted.board.ListHeraBoardItems(role.ID, true)
				testutil.ErrorIs(t, err, board.ErrBoardUnavailable)
				return
			}
			testutil.NoError(t, err)
			marker, err := database.BoardMigrationStatus(ctx, target)
			testutil.NoError(t, err)
			testutil.True(t, marker.Done)
			var counts migrate.Report
			testutil.NoError(t, json.Unmarshal(marker.Counts, &counts))
			testutil.Equal(t, counts.Retained, wantRetained)
			testutil.Equal(t, counts.DeletedAtSource, 1)
			testutil.Equal(t, counts.Native, wantNative)

			restarted.board = board.ForServer(ctx, database, cfg, nil)
			boardtest.Drain(t, restarted.board)
			purgedBoard, err := conn.GetBoard(ctx, purgedItem.BoardID)
			testutil.NoError(t, err)
			testutil.True(t, purgedBoard.Hidden)
			kept, err := conn.GetItem(ctx, solo.ID)
			testutil.NoError(t, err)
			testutil.DeepEqual(t, kept, purgedItem)
			items, err := restarted.board.ListHeraBoardItems(role.ID, true)
			testutil.NoError(t, err)
			testutil.Equal(t, len(items), wantRetained+wantNative)
			if change == "live Takk changes" {
				testutil.True(t, items[0].Resolved)
				testutil.Equal(t, items[0].ResolutionNote, "Resolved in Takk")
			}
		})
	}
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
