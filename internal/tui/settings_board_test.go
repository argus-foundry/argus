package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func drawBoardCategory(t *testing.T, sv *SettingsView) string {
	t.Helper()
	selectRowInCategory(t, sv, catBoard, srBoardInfo, "_board")
	sv.SetRect(0, 0, 120, 30)
	screen := drawSim(t)
	sv.Draw(screen)
	return screenText(screen, 120, 30)
}

func TestSettingsBoardCategoryIsAPointerOnly(t *testing.T) {
	sv := testSettingsView(t)
	testutil.Equal(t, catBoard.Label(), "Board")
	sv.setCategory(catBoard)
	testutil.Equal(t, len(sv.rows), 1)
	testutil.Equal(t, sv.rows[0].kind, srBoardInfo)
	testutil.Contains(t, sv.rows[0].label, "gear")
}

func TestSettingsBoardDetailShowsPortAndRestartNote(t *testing.T) {
	sv := testSettingsView(t)
	text := drawBoardCategory(t, sv)
	testutil.Contains(t, text, "Board settings")
	testutil.Contains(t, text, "launchctl kickstart -k")
	testutil.Equal(t, strings.Contains(text, "argus daemon restart"), false)
	testutil.Contains(t, text, "Configured board port: 7746")
}

func TestSettingsBoardDetailFollowsStoredPort(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "data.sql"))
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	testutil.NoError(t, database.SetConfigValue(db.ConfigKeyBoardPort, "7800"))
	sv := NewSettingsView(database)
	sv.Refresh()
	testutil.Contains(t, drawBoardCategory(t, sv), "Configured board port: 7800")
}

func TestSettingsBoardExternalBoard(t *testing.T) {
	sv := testSettingsViewWithConfigToml(t, "[board]\nurl = \"http://127.0.0.1:9999\"\n")
	sv.setCategory(catBoard)
	testutil.Contains(t, sv.rows[0].label, "external board")
	text := drawBoardCategory(t, sv)
	testutil.Contains(t, text, "external board")
	if containsText(text, "Configured board port") {
		t.Fatal("external board must not show an embedded port")
	}
}

func TestSettingsBoardRemoteHidesPort(t *testing.T) {
	sv := testSettingsView(t)
	sv.remote = true
	if containsText(drawBoardCategory(t, sv), "Configured board port") {
		t.Fatal("a remote client cannot know the daemon's board port")
	}
}

func containsText(haystack, needle string) bool { return strings.Contains(haystack, needle) }

func TestSettingsBoardDisabled(t *testing.T) {
	sv := testSettingsViewWithConfigToml(t, "[board]\nenabled = false\n")
	sv.setCategory(catBoard)
	testutil.Contains(t, sv.rows[0].label, "Board disabled ([board] enabled = false)")
	text := drawBoardCategory(t, sv)
	testutil.Contains(t, text, "switched off")
	testutil.Contains(t, text, "launchctl kickstart -k")
	if containsText(text, "Configured board port") {
		t.Fatal("a disabled board must not show a port")
	}
}
