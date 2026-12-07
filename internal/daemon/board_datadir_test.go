package daemon

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
)

// Standalone Takk (v1.2.2+) moves its old default data folder to ~/.takk/data
// and repoints its LaunchAgent on first run. Embedding passes DataDir, so none
// of that may happen to a user who also has a standalone install.
func TestEmbeddedBoardLeavesStandaloneTakkAlone(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("TAKK_DATA_DIR", "")
	userConfig, err := os.UserConfigDir()
	testutil.NoError(t, err)
	legacy := filepath.Join(userConfig, "takk")
	agents := filepath.Join(home, "Library", "LaunchAgents")
	planted := map[string]string{
		filepath.Join(legacy, "board.sqlite"):                "standalone database",
		filepath.Join(legacy, "config.toml"):                 "theme = \"ink\"\n",
		filepath.Join(agents, "io.argus-foundry.takk.plist"): "standalone agent",
	}
	for path, body := range planted {
		testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		testutil.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	}

	cfg := config.DefaultConfig().Board
	cfg.Port = 0
	for range 2 { // first start and a restart on the same store
		host, err := startBoard(t.Context(), cfg, takkconn.DataDir())
		testutil.NoError(t, err)
		admin, err := takkconn.Open(cfg)
		testutil.NoError(t, err)
		_, err = admin.ListBoards(t.Context(), client.BoardListQuery{})
		testutil.NoError(t, err)
		host.stop()
	}

	_, err = os.Stat(filepath.Join(home, ".argus", "takk", "board.sqlite"))
	testutil.NoError(t, err)
	_, err = os.Lstat(filepath.Join(home, ".takk"))
	testutil.ErrorIs(t, err, fs.ErrNotExist)
	for path, body := range planted {
		got, err := os.ReadFile(path)
		testutil.NoError(t, err)
		testutil.Equal(t, string(got), body)
	}
	// No renamed backup of the old folder and no second agent.
	for dir, want := range map[string]int{legacy: 2, agents: 1} {
		entries, err := os.ReadDir(dir)
		testutil.NoError(t, err)
		testutil.Equal(t, len(entries), want)
	}
	siblings, err := filepath.Glob(legacy + ".moved-*")
	testutil.NoError(t, err)
	testutil.Equal(t, len(siblings), 0)
}
