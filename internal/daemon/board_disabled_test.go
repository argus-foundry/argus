package daemon

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

// [board] enabled = false: no listener, no migration, no ~/.argus/takk, and a
// distinct disabled state on the board store, even when [board] url is set.
func TestServeWithBoardDisabled(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	database, err := db.Open(db.DefaultPath())
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	testutil.NoError(t, os.WriteFile(filepath.Join(db.DataDir(), config.FileName),
		[]byte("[board]\nenabled = false\nurl = 'http://127.0.0.1:7337'\n"), 0o600))

	d := New(database)
	d.usageBudgetProbe = nil
	d.codexProbe = nil
	d.EnableBoardService()
	sockPath := filepath.Join(t.TempDir(), "test.sock")
	serveErr := serveTestServer(t, d, sockPath)
	waitForSocket(t, sockPath)
	var resp PongResp
	testutil.NoError(t, dialRPC(t, sockPath).Call("Daemon.Ping", &Empty{}, &resp))
	testutil.True(t, resp.OK)

	cfg := database.Config().Board
	testutil.Equal(t, cfg.BoardEnabled(), false)
	marker, err := database.BoardMigrationStatus(t.Context(), takkconn.MigrationTarget(cfg, takkconn.DataDir()))
	testutil.NoError(t, err)
	testutil.Equal(t, marker.Done, false)
	testutil.Equal(t, marker.Error, "") // not a failed migration: none was attempted

	d.Shutdown()
	select {
	case err := <-serveErr:
		testutil.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not stop")
	}
	testutil.True(t, d.boardHost == nil)
	testutil.True(t, board.IsDisabled(d.board))
	_, _, err = d.board.HeraBoardRailUnread(0)
	testutil.ErrorIs(t, err, board.ErrBoardDisabled)
	_, err = os.Stat(takkconn.DataDir())
	testutil.ErrorIs(t, err, os.ErrNotExist)
}
