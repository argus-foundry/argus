package tui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// fail-closed-signing-on-bad-config: the tick shows a persistent status-bar
// warning while config.toml is rejected, keeps it across ticks, and clears it
// once the file loads again. A missing file never warns.
func TestRefreshTickConfig_ConfigWarning(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	logPath := filepath.Join(t.TempDir(), "ux.log")
	uxlog.Close()
	testutil.NoError(t, uxlog.Init(logPath))
	t.Cleanup(uxlog.Close)

	dir := t.TempDir()
	path := filepath.Join(dir, config.FileName)
	testutil.NoError(t, os.WriteFile(path, []byte("[ui\n"), 0o644))
	d, err := db.Open(filepath.Join(dir, "data.sql"))
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	app := New(d, agent.NewRunner(nil), false)

	app.refreshTickConfig()
	testutil.Equal(t, app.statusbar.ConfigWarning(), configWarningText)
	app.refreshTickConfig()
	testutil.Equal(t, app.statusbar.ConfigWarning(), configWarningText)

	testutil.NoError(t, os.WriteFile(path, []byte("[ui]\ntheme = \"x\"\n"), 0o644))
	app.refreshTickConfig()
	testutil.Equal(t, app.statusbar.ConfigWarning(), "")

	raw, err := os.ReadFile(logPath)
	testutil.NoError(t, err)
	testutil.Contains(t, string(raw), "[config] config.toml rejected; status-bar warning shown: parsing ")
	testutil.Contains(t, string(raw), "[config] config.toml loads again; status-bar warning cleared")

	missing := New(testDBWithConfig(t, ""), agent.NewRunner(nil), false)
	missing.refreshTickConfig()
	testutil.Equal(t, missing.statusbar.ConfigWarning(), "")
}
