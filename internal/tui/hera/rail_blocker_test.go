package hera

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/tui/theme"
)

const blockerGlyph = "\U000f0026"

func simRow(t *testing.T, sim tcell.SimulationScreen, w int) string {
	t.Helper()
	var b strings.Builder
	for x := range w {
		s, _, _ := sim.Get(x, 0)
		b.WriteString(s)
	}
	return b.String()
}

func TestRailBlockerMark(t *testing.T) {
	tests := []struct {
		name     string
		blockers int
		auto     bool
		width    int
		want     bool
	}{
		{"read blocker", 2, true, 60, true},
		{"narrow rail shortens the name first", 2, true, 14, true},
		{"none", 0, true, 60, false},
		{"board markers off", 2, false, 60, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := NewRail()
			r.boardAuto = tc.auto
			m := envelopeModel()
			m.Active[0].Roles[0].BoardBlockers = tc.blockers
			r.SetModel(m)
			sim := tcell.NewSimulationScreen("UTF-8")
			testutil.NoError(t, sim.Init())
			t.Cleanup(sim.Fini)
			sim.SetSize(tc.width, 4)

			for _, draw := range []func(){
				func() { r.drawOrchRow(sim, 0, 0, tc.width, railRow{orch: &m.Active[0]}, false) },
				func() {
					role := &heramodel.RoleView{Name: "a-nested-team-with-a-long-name", Kind: m.Active[0].Roles[0].Kind}
					r.drawRoleRow(sim, 0, 0, tc.width, railRow{role: role, collOrchID: m.Active[0].ID}, false, theme.StyleNormal)
				},
			} {
				sim.Clear()
				draw()
				sim.Show()
				row := simRow(t, sim, tc.width)
				testutil.Equal(t, strings.Contains(row, blockerGlyph+"2"), tc.want)
				// A read blocker is not unread mail.
				testutil.Equal(t, strings.ContainsRune(row, 0xf01ee), false)
			}
		})
	}
}
