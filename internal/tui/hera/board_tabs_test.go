package hera

import (
	"fmt"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/tui/theme"
	"github.com/gdamore/tcell/v2"
)

func tabOrch(id int64, items []*db.HeraBoardItem) *heramodel.OrchView {
	return &heramodel.OrchView{ID: id, Roles: []heramodel.RoleView{{RoleID: id, Kind: db.HeraKindCoordinator, BoardItems: items}}}
}

func TestBoardTabsDefaultsAndMemory(t *testing.T) {
	for _, tc := range []struct {
		kind string
		want int
	}{{"decision", 0}, {"fyi", 1}, {"action", 2}, {"todo", 3}, {"task", 4}, {"", 0}} {
		t.Run(tc.kind, func(t *testing.T) {
			p := NewHeraPage(memDB(t))
			var items []*db.HeraBoardItem
			if tc.kind != "" {
				items = []*db.HeraBoardItem{{ID: 1, Kind: tc.kind}}
				if tc.kind == db.HeraBoardKindTask {
					items[0].Task = &db.HeraBoardTask{EffectiveState: db.HeraBoardTaskPending}
				}
			}
			o := tabOrch(1, items)
			p.updateBoard(o)
			testutil.Equal(t, p.board.tab, tc.want)
			p.changeBoardTab(4)
			p.updateBoard(tabOrch(2, kindItems()))
			testutil.Equal(t, p.board.tab, 0)
			p.updateBoard(nil)
			p.updateBoard(o)
			testutil.Equal(t, p.board.tab, 4)
		})
	}
}

func TestBoardTabsFilterAndCursor(t *testing.T) {
	p := NewHeraPage(memDB(t))
	o := tabOrch(1, kindItems())
	p.updateBoard(o)
	testutil.Equal(t, len(p.board.items), 1)
	p.changeBoardTab(4)
	testutil.Nil(t, p.board.selected())
	p.changeBoardTab(2)
	p.board.cursor = 1 // action #6
	p.board.expandedID = 6
	p.updateBoard(o)
	testutil.Equal(t, p.board.selected().ID, int64(6))
	testutil.Equal(t, p.board.expandedID, int64(6))
	p.changeBoardTab(1)
	testutil.Equal(t, p.board.selected().ID, int64(5))
	testutil.Equal(t, p.board.expandedID, int64(0))
	testutil.Equal(t, p.board.offset, 0)
	var dismissed int64
	p.OnBoardDismiss = func(_, id int64) { dismissed = id }
	p.handleBoardKey(tcell.NewEventKey(tcell.KeyRune, 'x', 0), nil)
	testutil.Equal(t, dismissed, int64(5))
	// Refresh never changes the selected kind or total counts.
	p.updateBoard(o)
	testutil.Equal(t, p.board.tab, 1)
	testutil.Equal(t, p.board.counts(), [5]int{1, 1, 3, 1, 0})
	p.changeBoardTab(0)
	p.handleBoardKey(tcell.NewEventKey(tcell.KeyLeft, 0, 0), nil)
	testutil.Equal(t, p.board.tab, 0)
	for range 7 {
		p.handleBoardKey(tcell.NewEventKey(tcell.KeyRight, 0, 0), nil)
	}
	testutil.Equal(t, p.board.tab, 4)
}

func boardTabRow(sim tcell.SimulationScreen, x, y, width int) string {
	var row strings.Builder
	for dx := range width {
		r, _, _ := sim.Get(x+dx, y)
		if r == "" {
			r = " "
		}
		row.WriteString(r)
	}
	return row.String()
}

func TestBoardTabStripStylesAndBounds(t *testing.T) {
	for tab, label := range boardTabLabels {
		for _, width := range []int{0, 1, 7, 22, 44, 56, 85} {
			t.Run(fmt.Sprintf("%s/%d", label, width), func(t *testing.T) {
				sim := tcell.NewSimulationScreen("UTF-8")
				testutil.NoError(t, sim.Init())
				t.Cleanup(sim.Fini)
				sim.SetSize(100, 3)
				b := newBoardView()
				b.allItems = kindItems()
				b.tab = tab
				b.icons = true
				b.drawTabs(sim, 3, 1, width)
				for x := range 100 {
					if x < 3 || x >= 3+width {
						r, _, _ := sim.Get(x, 1)
						testutil.True(t, r == " " || r == "")
					}
				}
				if width == 0 {
					return
				}
				row := boardTabRow(sim, 3, 1, width)
				testutil.Contains(t, row, label[:1])
				testutil.Equal(t, strings.Count(row, "\ue0b6"), strings.Count(row, "\ue0b4"))
				if width < 44 {
					return
				}
				want := label
				if width == 44 {
					want = [5]string{"Dec", "FYI", "Act", "Todo", "Tk"}[tab]
				}
				testutil.Contains(t, row, "\ue0b6 "+want+" \ue0b4")
				pos := strings.Index(row, "\ue0b6 "+want+" \ue0b4")
				if pos < 0 {
					return
				}
				_, style, _ := sim.Get(5+len([]rune(row[:pos])), 1)
				fg, bg, _ := style.Decompose()
				testutil.Equal(t, fg, theme.ColorBoardWhite)
				testutil.Equal(t, bg, theme.ColorBoardTab)
			})
		}
	}
}

func TestBoardTabsRefreshAndFilteredActions(t *testing.T) {
	p := NewHeraPage(memDB(t))
	items := kindItems()
	items[0].Read = true
	items = append(items, &db.HeraBoardItem{ID: 99, Kind: "decision", Resolved: true})
	o := tabOrch(1, items)
	p.updateBoard(o)
	testutil.Equal(t, p.board.counts(), [5]int{1, 1, 3, 1, 0})
	p.changeBoardTab(2)
	var copied, completed int64
	p.OnBoardCopy = func(i *db.HeraBoardItem) { copied = i.ID }
	p.OnBoardComplete = func(i *db.HeraBoardItem, outcome string) {
		completed = i.ID
		testutil.Equal(t, outcome, "done")
	}
	for _, r := range []rune{'c', 'x'} {
		p.handleBoardKey(tcell.NewEventKey(tcell.KeyRune, r, 0), nil)
	}
	testutil.Equal(t, copied, int64(3))
	testutil.Equal(t, completed, int64(3))
	p.handleBoardKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	testutil.Equal(t, p.board.expandedID, int64(3))
	p.board.cursor = 1 // ordinary action #6
	o.Roles[0].BoardItems = nil
	for _, item := range items {
		if item.ID != 6 {
			o.Roles[0].BoardItems = append(o.Roles[0].BoardItems, item)
		}
	}
	p.updateBoard(o)
	testutil.Equal(t, p.board.selected().ID, int64(3))
	testutil.Equal(t, p.board.tab, 2)
	p.changeBoardTab(0)
	testutil.Equal(t, p.board.openAttentionCount(), 3) // read decisions and other kinds still count
}

func TestBoardTabsAttentionJumpRevealsUnreadFYI(t *testing.T) {
	p := NewHeraPage(memDB(t))
	o := coordOf(1, "tabs", 10, "coord")
	o.Roles[0].BoardUnread, o.Roles[0].BoardJump = 1, 1
	o.Roles[0].BoardItems = []*db.HeraBoardItem{{ID: 1, Kind: "decision", Read: true}, {ID: 2, Kind: "fyi"}}
	p.Rail().SetModel(heramodel.Model{Active: []heramodel.OrchView{o}})
	testutil.True(t, p.SelectOrch(1))
	p.updateBoard(&o)
	testutil.Equal(t, p.board.tab, 0)
	// The jump must reveal the FYI even when the remembered decision tab has
	// no attention items, without acknowledging it.
	testutil.True(t, p.JumpToNextNeedsInput())
	testutil.Equal(t, p.board.tab, 1)
	testutil.Equal(t, p.board.selected().ID, int64(2))
	testutil.False(t, p.board.selected().Read)
	// Ordinary refresh with an active filter must not repeatedly auto-show
	// resident boards because another kind remains unread.
	p.changeBoardTab(0)
	p.residentMode = true
	p.showBoard = false
	p.updateBoard(&o)
	testutil.False(t, p.showBoard)
}
