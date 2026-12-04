package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"io"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/board/migrate"
	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardMigrateCommand(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "data.sql")
	database, err := db.Open(path)
	testutil.NoError(t, err)
	testutil.NoError(t, database.Close())
	target := filepath.Join(t.TempDir(), "takk")
	var out bytes.Buffer
	testutil.NoError(t, runBoardCommand([]string{"migrate", "--db", path, "--takk-dir", target, "--dry-run"}, &out))
	var report migrate.Report
	testutil.NoError(t, json.Unmarshal(out.Bytes(), &report))
	testutil.Equal(t, len(report.Boards), 0)
	testutil.Equal(t, report.Items, 0)

	err = runBoardCommand([]string{"migrate", "--db", path, "--takk-dir", takkconn.DataDir()}, io.Discard)
	testutil.Contains(t, err.Error(), "scratch Takk directory")
	err = runBoardCommand([]string{"migrate"}, io.Discard)
	testutil.Contains(t, err.Error(), "requires --db and --takk-dir")
	err = runBoardCommand(nil, io.Discard)
	testutil.Contains(t, err.Error(), "usage:")
	testutil.ErrorIs(t, runBoardCommand([]string{"migrate", "--help"}, io.Discard), flag.ErrHelp)
}
