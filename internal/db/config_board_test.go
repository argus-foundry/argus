package db

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardPortLayers(t *testing.T) {
	open := func(t *testing.T, toml string) *DB {
		t.Helper()
		dir := t.TempDir()
		if toml != "" {
			testutil.NoError(t, os.WriteFile(filepath.Join(dir, config.FileName), []byte(toml), 0o600))
		}
		d, err := Open(filepath.Join(dir, "data.sql"))
		testutil.NoError(t, err)
		t.Cleanup(func() { _ = d.Close() })
		return d
	}

	t.Run("default", func(t *testing.T) {
		d := open(t, "")
		testutil.Equal(t, d.Config().Board.Port, config.DefaultBoardPort)
		testutil.Equal(t, d.BoardPortFromConfigToml(), false)
	})
	t.Run("settings value beats default", func(t *testing.T) {
		d := open(t, "")
		testutil.NoError(t, d.SetConfigValue(ConfigKeyBoardPort, "7800"))
		testutil.Equal(t, d.Config().Board.Port, 7800)
		testutil.Equal(t, d.BoardPortFromConfigToml(), false)
	})
	t.Run("config.toml beats settings value", func(t *testing.T) {
		d := open(t, "[board]\nport = 7900\n")
		testutil.NoError(t, d.SetConfigValue(ConfigKeyBoardPort, "7800"))
		testutil.Equal(t, d.Config().Board.Port, 7900)
		testutil.Equal(t, d.BoardPortFromConfigToml(), true)
	})
	t.Run("other board keys do not lock the port", func(t *testing.T) {
		d := open(t, "[board]\ntheme = \"ink\"\n")
		testutil.NoError(t, d.SetConfigValue(ConfigKeyBoardPort, "7800"))
		testutil.Equal(t, d.Config().Board.Port, 7800)
		testutil.Equal(t, d.BoardPortFromConfigToml(), false)
	})
	t.Run("garbage stored value is ignored", func(t *testing.T) {
		d := open(t, "")
		testutil.NoError(t, d.SetConfigValue(ConfigKeyBoardPort, "abc"))
		testutil.Equal(t, d.Config().Board.Port, config.DefaultBoardPort)
	})
	t.Run("in-memory database reports no toml override", func(t *testing.T) {
		d, err := OpenInMemory()
		testutil.NoError(t, err)
		t.Cleanup(func() { _ = d.Close() })
		testutil.Equal(t, d.BoardPortFromConfigToml(), false)
	})
}
