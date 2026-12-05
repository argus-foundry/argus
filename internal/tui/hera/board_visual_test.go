package hera

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/tui/gitpanel"
	"github.com/argus-foundry/argus/internal/tui/theme"
	"github.com/gdamore/tcell/v2"
)

func boardSnapshotRow(screen tcell.SimulationScreen, y, width int) string {
	var row strings.Builder
	for x := range width {
		cell, _, _ := screen.Get(x, y)
		row.WriteString(cell)
	}
	return row.String()
}

func TestBoardAndPlanPaneFocusStyles(t *testing.T) {
	const width, height = 60, 15
	sim := tcell.NewSimulationScreen("UTF-8")
	testutil.NoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	sim.SetSize(width, height)

	panel := NewTaskBoard()
	panel.SetRect(0, 0, width, height)
	p := NewHeraPage(memDB(t))

	for _, pane := range []struct {
		name      string
		titleCol  int
		titleRune string
		draw      func(bool) int
	}{
		{"task board", 3, "B", func(focused bool) int {
			panel.Focused = focused
			panel.Draw(sim)
			return 0
		}},
		{"coordinator board", 3, "P", func(focused bool) int {
			p.showBoard = true
			p.focus.SetRegion(FocusCoord)
			if focused {
				p.focus.SetRegion(FocusAgent)
			}
			p.drawDetailsRegion(sim, 0, width, height)
			return p.board.rect.Y
		}},
		{"plan", 2, "P", func(focused bool) int {
			p.showBoard = false
			p.focus.SetRegion(FocusCoord)
			if focused {
				p.focus.SetRegion(FocusAgent)
			}
			p.drawDetailsRegion(sim, 0, width, height)
			_, y, _, _ := p.plan.GetRect()
			return y
		}},
	} {
		t.Run(pane.name, func(t *testing.T) {
			for _, state := range []struct {
				name    string
				focused bool
				style   tcell.Style
			}{
				{"unfocused", false, theme.StyleBorder},
				{"focused", true, theme.StyleFocusedBorder},
				{"blurred again", false, theme.StyleBorder},
			} {
				t.Run(state.name, func(t *testing.T) {
					y := pane.draw(state.focused)
					corner, border, _ := sim.Get(0, y)
					title, titleStyle, _ := sim.Get(pane.titleCol, y)
					testutil.Equal(t, corner, "╭")
					testutil.Equal(t, border, state.style)
					testutil.Equal(t, title, pane.titleRune)
					testutil.Equal(t, titleStyle, state.style.Bold(true))
				})
			}
		})
	}
}

func TestBoardCountPills(t *testing.T) {
	const width, height = 90, 10
	deferred := time.Now()
	items := []*db.HeraBoardItem{
		{ID: 1, Kind: "decision", Read: true},
		{ID: 2, Kind: "decision"},
		{ID: 3, Kind: "fyi", Read: true},
		{ID: 4, Kind: "fyi", DeferredAt: &deferred},
		{ID: 5, Kind: "action"},
		{ID: 6, Kind: "action", TriggerPending: true},
		{ID: 7, Kind: "todo"},
		{ID: 8, Kind: db.HeraBoardKindTask},
		{ID: 9, Kind: "decision", Resolved: true},
	}
	for _, icons := range []bool{true, false} {
		t.Run(fmt.Sprintf("icons=%t", icons), func(t *testing.T) {
			sim := tcell.NewSimulationScreen("UTF-8")
			testutil.NoError(t, sim.Init())
			t.Cleanup(sim.Fini)
			sim.SetSize(width, height)
			panel := NewTaskBoard()
			panel.Icons = icons
			panel.SetRect(0, 0, width, height)
			panel.SetItems(items)
			p := NewHeraPage(memDB(t))
			p.BoardIcons, p.showBoard = icons, true
			p.board.allItems = items
			p.board.filter(0)
			for _, surface := range []struct {
				name string
				draw func(tcell.Screen)
			}{
				{"coordinator", func(s tcell.Screen) { p.drawBoardRegion(s, 0, 0, width, height, true) }},
				{"task", panel.Draw},
			} {
				t.Run(surface.name, func(t *testing.T) {
					surface.draw(sim)
					sim.Show()
					title := []rune(boardSnapshotRow(sim, 0, width))
					countColumn := slices.Index(title, '4')
					if countColumn < 0 {
						t.Fatalf("open-attention pill missing from %q", string(title))
					}
					_, countStyle, _ := sim.Get(countColumn, 0)
					_, countBG, _ := countStyle.Decompose()
					if surface.name == "coordinator" {
						testutil.Contains(t, string(title), "Plan · Board 4")
						testutil.Equal(t, countStyle, theme.StyleFocusedBorder.Bold(true))
					} else {
						testutil.Equal(t, countBG, theme.ColorInReview)
					}

					tabs := []rune(boardSnapshotRow(sim, 1, width))
					labelEnd := 2 + 4 + len("Decisions")
					testutil.Equal(t, tabs[labelEnd], ' ')
					_, gapStyle, _ := sim.Get(labelEnd, 1)
					_, gapBG, _ := gapStyle.Decompose()
					testutil.Equal(t, gapBG, theme.ColorBoardBG)
					testutil.Equal(t, tabs[labelEnd+2], '2')
					for _, col := range []int{labelEnd + 1, labelEnd + 2, labelEnd + 3} {
						_, style, _ := sim.Get(col, 1)
						fg, bg, _ := style.Decompose()
						if icons && col != labelEnd+2 {
							testutil.Equal(t, fg, theme.ColorInReview)
						} else {
							testutil.Equal(t, bg, theme.ColorInReview)
						}
					}
				})
			}
			panel.SetItems(nil)
			panel.Draw(sim)
			sim.Show()
			testutil.False(t, strings.ContainsAny(boardSnapshotRow(sim, 0, width), "0123456789"))
		})
	}
}

func TestCoordinatorTitleCountFollowsVisiblePane(t *testing.T) {
	const width, height = 60, 15
	for _, icons := range []bool{true, false} {
		t.Run(fmt.Sprintf("icons=%t", icons), func(t *testing.T) {
			sim := tcell.NewSimulationScreen("UTF-8")
			testutil.NoError(t, sim.Init())
			t.Cleanup(sim.Fini)
			sim.SetSize(width, height)
			p := NewHeraPage(memDB(t))
			p.BoardIcons = icons
			p.board.allItems = []*db.HeraBoardItem{{ID: 1, Kind: "decision"}}

			for _, state := range []struct {
				name      string
				showBoard bool
				focus     Focus
				border    tcell.Style
			}{
				{"focused plan", false, FocusAgent, theme.StyleFocusedBorder},
				{"unfocused plan", false, FocusCoord, theme.StyleBorder},
				{"unfocused board", true, FocusCoord, theme.StyleBorder},
				{"focused board", true, FocusAgent, theme.StyleFocusedBorder},
			} {
				t.Run(state.name, func(t *testing.T) {
					p.showBoard = state.showBoard
					p.focus.SetRegion(state.focus)
					p.drawDetailsRegion(sim, 0, width, height)
					_, y, _, _ := p.plan.GetRect()
					if state.showBoard {
						y = p.board.rect.Y
					}
					row := boardSnapshotRow(sim, y, width)
					col := slices.Index([]rune(row), '1')
					if col < 0 {
						t.Fatalf("attention count missing from %q", row)
					}
					_, style, _ := sim.Get(col, y)
					if state.showBoard {
						testutil.Contains(t, row, "Plan · Board 1")
						testutil.Equal(t, style, state.border.Bold(true))
					} else {
						testutil.Contains(t, row, "Plan ")
						_, bg, _ := style.Decompose()
						testutil.Equal(t, bg, theme.ColorInReview)
						testutil.Equal(t, strings.ContainsRune(row, '\ue0b6'), icons)
					}
				})
			}
			p.board.allItems = nil
			for _, showBoard := range []bool{false, true} {
				p.showBoard = showBoard
				p.drawDetailsRegion(sim, 0, width, height)
				_, y, _, _ := p.plan.GetRect()
				if showBoard {
					y = p.board.rect.Y
				}
				row := boardSnapshotRow(sim, y, width)
				testutil.False(t, strings.ContainsAny(row, "0123456789\ue0b6\ue0b4"))
			}
		})
	}
}

func TestBoardResolvedHistoryToggle(t *testing.T) {
	const width, height = 30, 12
	for _, kind := range boardTabKinds[:boardTasksTab] {
		t.Run(kind, func(t *testing.T) {
			sim := tcell.NewSimulationScreen("UTF-8")
			testutil.NoError(t, sim.Init())
			t.Cleanup(sim.Fini)
			sim.SetSize(width, height)
			open := &db.HeraBoardItem{ID: 1, Kind: kind, Subject: "Open"}
			resolved := &db.HeraBoardItem{ID: 2, Kind: kind, Subject: "Old row", Resolved: true}
			panel := NewTaskBoard()
			panel.Focused = true
			panel.SetRect(0, 0, width, height)
			panel.SetItems([]*db.HeraBoardItem{open, resolved})
			p := NewHeraPage(memDB(t))
			p.updateBoard(tabOrch(1, []*db.HeraBoardItem{open, resolved}))
			for _, surface := range []struct {
				name   string
				view   *boardView
				draw   func(tcell.Screen)
				toggle func()
			}{
				{"coordinator", p.board, func(s tcell.Screen) { p.drawBoardRegion(s, 0, 0, width, height, true) }, func() { p.handleBoardKey(key('F'), nil) }},
				{"task", panel.view, panel.Draw, func() { panel.HandleKey(key('F')) }},
			} {
				t.Run(surface.name, func(t *testing.T) {
					check := func(hint string, visible bool) {
						t.Helper()
						surface.draw(sim)
						sim.Show()
						testutil.Contains(t, boardSnapshotRow(sim, height-2, width), hint)
						var board strings.Builder
						for y := 2; y < height-2; y++ {
							board.WriteString(boardSnapshotRow(sim, y, width))
						}
						testutil.Equal(t, strings.Contains(board.String(), resolved.Subject), visible)
						testutil.Equal(t, surface.view.selected(), open)
						testutil.Equal(t, surface.view.counts()[surface.view.tab], 1)
					}
					check("F show finished", false)
					surface.toggle()
					check("F hide finished", true)
					surface.toggle()
					check("F show finished", false)
				})
			}
		})
	}
}

func TestNarrowPlanAndBoardHaveDistinctTitles(t *testing.T) {
	const width, height = 30, 15
	sim := tcell.NewSimulationScreen("UTF-8")
	testutil.NoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	sim.SetSize(width, height)
	p := NewHeraPage(memDB(t))
	p.board.allItems = []*db.HeraBoardItem{{ID: 1, Kind: "decision", Subject: "Choose"}}
	p.board.filter(0)
	p.drawDetailsRegion(sim, 0, width, height)
	sim.Show()
	_, planY, _, _ := p.plan.GetRect()
	testutil.False(t, strings.Contains(boardSnapshotRow(sim, planY, width), "Board"))
	var plan strings.Builder
	for y := planY + 1; y < height; y++ {
		plan.WriteString(boardSnapshotRow(sim, y, width))
	}
	testutil.Contains(t, plan.String(), "No plan authored")
	testutil.False(t, strings.Contains(plan.String(), "Author on"))
	p.showBoard = true
	p.drawDetailsRegion(sim, 0, width, height)
	sim.Show()
	testutil.Contains(t, boardSnapshotRow(sim, planY, width), "Plan · Board")
	testutil.Contains(t, boardSnapshotRow(sim, planY+2, width), "Choose")
}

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
					p.changeBoardTab(0)
					p.detailsMode = true
					p.board.expandedID = 4
					p.Draw(sim)
					board = p.board
				} else {
					panel := NewTaskBoard()
					panel.Icons = icons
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
				testutil.False(t, strings.Contains(snapshot.String(), "Context "))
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
