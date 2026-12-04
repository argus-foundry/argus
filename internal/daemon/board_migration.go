package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/argus-foundry/argus/internal/board/migrate"
	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
)

// RehearseBoardMigration runs the importer against an offline database copy.
func RehearseBoardMigration(ctx context.Context, dbPath, takkDir string, dryRun, allowLiveTarget bool) (migrate.Report, error) {
	source, err := filepath.Abs(config.ExpandHome(dbPath))
	if err != nil {
		return migrate.Report{}, err
	}
	info, err := os.Stat(source)
	if err != nil {
		return migrate.Report{}, err
	}
	if live, err := os.Stat(db.DefaultPath()); err == nil && os.SameFile(info, live) {
		return migrate.Report{}, errors.New("use a copy of the live Argus database for board migration")
	}
	dir, liveTarget, err := boardMigrationTarget(takkDir, allowLiveTarget)
	if err != nil {
		return migrate.Report{}, err
	}
	database, err := db.OpenBoardMigrationCopy(source, dryRun)
	if err != nil {
		return migrate.Report{}, err
	}
	defer database.Close() //nolint:errcheck
	if dryRun {
		return migrate.Inspect(ctx, database)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return migrate.Report{}, err
	}
	lockPath := filepath.Join(dir, "argus-migration.lock")
	if liveTarget {
		lockPath = daemonLockPath(DefaultSocketPath())
	}
	lock, err := acquireSingletonLock(lockPath, 0)
	if err != nil {
		return migrate.Report{}, fmt.Errorf("lock Takk for offline migration: %w", err)
	}
	defer lock.Close() //nolint:errcheck
	cfg := config.DefaultConfig().Board
	cfg.Port = 0
	host, err := startBoard(ctx, cfg, dir)
	if err != nil {
		return migrate.Report{}, err
	}
	defer host.stop()
	conn, err := takkconn.OpenLocal(dir, host.endpoint)
	if err != nil {
		return migrate.Report{}, err
	}
	return migrate.Run(ctx, database, conn, takkconn.MigrationTarget(cfg, dir), host.endpoint.HumanID)
}

func boardMigrationTarget(dir string, allowLive bool) (string, bool, error) {
	target, err := takkconn.CanonicalPath(config.ExpandHome(dir))
	if err != nil {
		return "", false, err
	}
	live, err := takkconn.CanonicalPath(takkconn.DataDir())
	if err != nil {
		return "", false, err
	}
	liveTarget := target == live || strings.HasPrefix(target, live+string(filepath.Separator))
	if !liveTarget {
		if liveInfo, err := os.Stat(live); err == nil {
			for dir := target; ; dir = filepath.Dir(dir) {
				info, err := os.Stat(dir)
				if err == nil && os.SameFile(info, liveInfo) {
					liveTarget = true
					break
				}
				if dir == filepath.Dir(dir) {
					break
				}
			}
		}
	}
	if liveTarget && !allowLive {
		return "", false, errors.New("refusing to target the live Argus Takk directory without --allow-live-target")
	}
	return target, liveTarget, nil
}
