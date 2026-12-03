package hera

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/tui/gitpanel"
	"github.com/gdamore/tcell/v2"
)

func visualBoardItems() []*db.HeraBoardItem {
	return []*db.HeraBoardItem{
		{ID: 4, Kind: "decision", Subject: "Make the two remaining competitor slides generic?",
			Body: `"Four ways we could be disrupted" and the BI/CDP slide still name vendors.`,
			Structured: &db.HeraBoardStructure{
				Options: []db.HeraBoardOption{
					{ID: "both", Label: "Make both generic"},
					{ID: "one", Label: "Only the disruption slide"},
					{ID: "none", Label: "Leave them as they are"},
					{ID: "other", Label: "Something else…"},
				}, Recommended: "both", Reason: "Matches the table slide; about 4 lines to re-record.",
			}},
		{ID: 3, Kind: "decision", Subject: "Narrator voice for re-takes", Resolved: true, Read: true,
			ResolutionChoice: "same", Structured: &db.HeraBoardStructure{Options: []db.HeraBoardOption{{ID: "same", Label: "Same voice"}}}},
		{ID: 5, Kind: "fyi", Subject: "Project files were recovered from git history",
			Body: "One line’s audio was re-taken; it may sound slightly different."},
	}
}

func TestBoardVisualSnapshots(t *testing.T) {
	for _, layout := range []string{"expanded", "focus", "coordinator"} {
		for _, icons := range []bool{true, false} {
			name := fmt.Sprintf("%s-icons-%t", layout, icons)
			t.Run(name, func(t *testing.T) {
				sim := tcell.NewSimulationScreen("UTF-8")
				testutil.NoError(t, sim.Init())
				t.Cleanup(sim.Fini)
				sim.SetSize(170, 46)
				var board *boardView
				if layout == "coordinator" {
					p := NewHeraPage(memDB(t))
					p.SetRect(0, 1, 170, 44)
					p.BoardIcons = icons
					o := tabOrch(1, visualBoardItems())
					o.Roles[0].BoardUnread = 2
					o.Roles[0].ContextPercent = 17
					p.Rail().SetModel(heramodel.Model{Active: []heramodel.OrchView{*o}})
					p.updateBoard(o)
					p.changeBoardTab(4)
					p.detailsMode = true
					p.board.expandedID = 4
					p.Draw(sim)
					board = p.board
				} else {
					panel := NewTaskBoard()
					panel.Icons = icons
					panel.ContextPercent = 17
					panel.view.tab = 0
					panel.SetItems(visualBoardItems())
					panel.view.expandedID = 4
					panel.SetRect(110, 10, 60, 35)
					if layout == "focus" {
						panel.SetRect(122, 1, 48, 44)
					} else {
						git := gitpanel.NewGitPanel()
						git.SetRect(110, 1, 60, 9)
						git.SetStatus(" M audio/final_mix.wav\n M slides/table.html\n A vo/s07c.wav", "", "")
						git.PRLabel, git.PRIcons = "#12 · CI", icons
						git.Draw(sim)
					}
					panel.Draw(sim)
					board = panel.view
				}
				rect := board.rect
				testutil.True(t, rect.W > 0)
				if layout == "expanded" {
					rect.Y -= 9
					rect.H += 9
				}
				var snapshot strings.Builder
				var styles strings.Builder
				for y := rect.Y; y < rect.Y+rect.H; y++ {
					var row strings.Builder
					for x := rect.X; x < rect.X+rect.W; x++ {
						cell, style, _ := sim.Get(x, y)
						row.WriteString(cell)
						fg, bg, attrs := style.Decompose()
						fmt.Fprintf(&styles, "%v,%v,%d;", fg, bg, attrs)
					}
					snapshot.WriteString(strings.TrimRight(row.String(), " "))
					snapshot.WriteByte('\n')
				}
				fmt.Fprintf(&snapshot, "\nCell styles SHA-256 %x\n", sha256.Sum256([]byte(styles.String())))
				path := filepath.Join("testdata", "board-"+name+".golden")
				if os.Getenv("UPDATE_BOARD_GOLDENS") == "1" {
					testutil.NoError(t, os.WriteFile(path, []byte(snapshot.String()), 0o644))
				}
				want, err := os.ReadFile(path)
				testutil.NoError(t, err)
				testutil.Equal(t, snapshot.String(), string(want))
			})
		}
	}
}

type boardPaintRecorder struct {
	tcell.Screen
	writes map[[2]int]tcell.Style
}

func (s boardPaintRecorder) SetContent(x, y int, r rune, combining []rune, style tcell.Style) {
	s.writes[[2]int{x, y}] = style
	s.Screen.SetContent(x, y, r, combining, style)
}

func TestBoardAnimationPaintsOnlyTheSelectedBorder(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	testutil.NoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	sim.SetSize(60, 35)
	panel := NewTaskBoard()
	panel.SetRect(0, 0, 60, 35)
	panel.SetItems(visualBoardItems())
	panel.view.expandedID = 4
	panel.Draw(sim)

	record := boardPaintRecorder{Screen: sim, writes: make(map[[2]int]tcell.Style)}
	bottom := 0
	for y := 4; y < 35; y++ {
		if r, _, _ := sim.Get(2, y); r == "╰" {
			bottom = y
			break
		}
	}
	testutil.True(t, bottom > 3)
	_, before, _ := sim.Get(2, 3)
	testutil.True(t, panel.Animate(record))
	_, after, _ := sim.Get(2, 3)
	testutil.True(t, before != after)
	for col := 2; col < 58; col++ {
		_, painted := record.writes[[2]int{col, 3}]
		testutil.True(t, painted)
	}
	for pos := range record.writes {
		x, y := pos[0], pos[1]
		testutil.True(t, y == 3 || y == bottom || ((x == 2 || x == 57) && y > 3 && y < bottom))
	}
}
