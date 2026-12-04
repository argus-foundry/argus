package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/gdamore/tcell/v2"
)

func TestSettingsBoardPaletteContext(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "settings.sqlite")
	d, err := db.Open(path)
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, d.Close()) })
	app := New(d, agent.NewRunner(nil), false)
	app.settings.Refresh()

	panel := app.taskBoard.panel
	panel.Focused = true
	panel.OnDecide = func() {}
	const narrow = "F show finished · D deferred · o decide"
	const normal = narrow + " · ←/→ tabs · ↑/↓ move · ⏎ expand"
	drawFooter := func(width int, want string) {
		t.Helper()
		sim := drawSim(t)
		sim.SetSize(width, 10)
		panel.SetRect(0, 0, width, 10)
		panel.Draw(sim)
		sim.Show()
		var row strings.Builder
		for x := 1; x < width-1; x++ {
			cell, _, _ := sim.Get(x, 8)
			row.WriteString(cell)
		}
		testutil.Equal(t, strings.TrimRight(row.String(), " "), want)
	}

	testutil.False(t, d.Config().UI.BoardPaletteContext)
	drawFooter(100, normal)
	drawFooter(46, narrow)

	for _, tc := range []struct {
		name string
		key  tcell.Key
		want string
		wide string
	}{
		{"enable", tcell.KeyEnter, "true", normal + " · Palette: Decide"},
		{"disable", tcell.KeyRight, "false", normal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			selectRowInCategory(t, app.settings, catAppearance, srBoardPaletteContext, "")
			testutil.True(t, app.settings.HandleKey(tcell.NewEventKey(tc.key, 0, 0)))
			saved, found, err := db.ReadConfigValueReadOnly(path, "ui.board_palette_context")
			testutil.NoError(t, err)
			testutil.True(t, found)
			testutil.Equal(t, saved, tc.want)
			drawFooter(100, tc.wide)
			drawFooter(80, normal)
			drawFooter(46, narrow)

			restarted := New(d, agent.NewRunner(nil), false)
			testutil.Equal(t, restarted.taskBoard.panel.ShowPaletteContext, tc.want == "true")
			app.settings.SetRect(0, 0, 100, 30)
			app.settings.Draw(drawSim(t))
		})
	}
}
