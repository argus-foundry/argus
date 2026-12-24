package hera

import (
	"fmt"
	"slices"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/tui/theme"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/gdamore/tcell/v2"
)

var boardTabKinds = [...]string{"decision", "fyi", "action", "todo", db.HeraBoardKindTask}
var boardTabLabels = [...]string{"Decisions", "FYIs", "Actions", "Todos", "Tasks"}

const boardTasksTab = len(boardTabKinds) - 1

func (b *boardView) isTasksTab() bool { return b.tab == boardTasksTab }

func (b *boardView) sourceItems() []*db.HeraBoardItem {
	if b.allItems != nil {
		return b.allItems
	}
	return b.items
}

func (b *boardView) counts() [5]int {
	var counts [5]int
	for _, item := range b.sourceItems() {
		if item.Resolved || item.SentBack != nil || (!b.showDeferred && item.DeferredAt != nil) {
			continue
		}
		if tab := slices.Index(boardTabKinds[:], item.Kind); tab >= 0 {
			counts[tab]++
		}
	}
	return counts
}

func (b *boardView) firstOpenTab() (int, bool) {
	for tab, count := range b.counts() {
		if count > 0 {
			return tab, true
		}
	}
	// Sent-back actions are not counted but stay reachable.
	for _, item := range b.sourceItems() {
		if item.SentBack != nil && !item.Resolved {
			return slices.Index(boardTabKinds[:], item.Kind), true
		}
	}
	return 0, false
}

func (b *boardView) toggleFinished() {
	if b.allItems == nil {
		b.allItems = b.items
	}
	var selected int64
	if item := b.selected(); item != nil {
		selected = item.ID
	}
	b.showFinished = !b.showFinished
	b.filter(selected)
	b.followCursor = true
}

func (b *boardView) toggleDeferred() {
	if b.allItems == nil {
		b.allItems = b.items
	}
	var selected int64
	if item := b.selected(); item != nil {
		selected = item.ID
	}
	b.showDeferred = !b.showDeferred
	b.filter(selected)
	b.offset = 0
	b.followCursor = true
}

func (b *boardView) filter(selected int64) {
	b.items = nil
	b.cursor = 0
	tasks := b.isTasksTab()
	for _, item := range b.allItems {
		if item.Kind != boardTabKinds[b.tab] || (!b.showDeferred && item.DeferredAt != nil) {
			continue
		}
		if item.Resolved && (!tasks || !b.showFinished) {
			continue
		}
		b.items = append(b.items, item)
	}
	if tasks {
		slices.SortFunc(b.items, db.CompareHeraBoardTasks)
	}
	expanded := false
	for n, item := range b.items {
		if item.ID == selected {
			b.cursor = n
		}
		if item.ID == b.expandedID {
			expanded = true
		}
	}
	if !expanded {
		b.expandedID = 0
	}
}

func (b *boardView) changeTab(tab int) bool {
	tab = max(0, min(len(boardTabKinds)-1, tab))
	if tab == b.tab {
		return false
	}
	var selected int64
	if item := b.selected(); item != nil {
		selected = item.ID
	}
	if b.allItems == nil {
		b.allItems = b.items
	}
	b.tab = tab
	b.filter(selected)
	b.offset = 0
	b.followCursor = true
	return true
}

func (p *HeraPage) changeBoardTab(tab int) {
	if !p.board.changeTab(tab) {
		return
	}
	if p.boardTabs == nil {
		p.boardTabs = make(map[int64]int)
	}
	p.boardTabs[p.boardOrchID] = p.board.tab
	uxlog.Log("[board] tab orch=%d kind=%s count=%d", p.boardOrchID, boardTabKinds[p.board.tab], len(p.board.items))
}

func (p *HeraPage) selectBoardItem(item *db.HeraBoardItem) {
	if tab := slices.Index(boardTabKinds[:], item.Kind); tab >= 0 {
		p.changeBoardTab(tab)
	}
	for n, candidate := range p.board.items {
		if candidate.ID == item.ID {
			p.board.cursor = n
			p.board.followCursor = true
			return
		}
	}
}

// Draw a window of whole tabs around the selection. A very narrow viewport
// gets the selected label alone, with no clipped pill or orphaned cap.
func (b *boardView) drawTabs(screen tcell.Screen, x, y, width int) {
	counts := b.counts()
	labels := boardTabLabels
	selected := widget.Pill{Icons: b.icons, Padded: true, Ink: theme.ColorBoardWhite, Under: theme.ColorBoardBG, Fill: theme.ColorBoardTab}
	badge := b.countPill()
	var numbers [5]string
	for i, count := range counts {
		numbers[i] = fmt.Sprint(count)
	}
	tabWidth := func(i int) int {
		labelWidth := len(labels[i])
		if i == b.tab {
			labelWidth = selected.Width(labels[i])
		}
		if counts[i] > 0 {
			return labelWidth + 1 + badge.Width(numbers[i])
		}
		return labelWidth + 2
	}
	total := 4
	for i := range labels {
		total += tabWidth(i)
	}
	if width <= 44 || total > width {
		labels = [5]string{"Dec", "FYI", "Act", "Todo", "Tk"}
	}
	used := tabWidth(b.tab)
	if used > width {
		widget.DrawText(screen, x, y, width, labels[b.tab], boardStyle.Foreground(theme.ColorBoardWhite).Bold(true))
		return
	}
	first, last := b.tab, b.tab
	for first > 0 && used+1+tabWidth(first-1) <= width {
		first--
		used += 1 + tabWidth(first)
	}
	for last < len(labels)-1 && used+1+tabWidth(last+1) <= width {
		last++
		used += 1 + tabWidth(last)
	}
	for i := first; i <= last; i++ {
		col := x
		if i == b.tab {
			selected.Draw(screen, col, y, labels[i])
			col += selected.Width(labels[i])
		} else {
			widget.DrawText(screen, col, y, len(labels[i]), labels[i], boardStyle.Foreground(theme.ColorBoardMuted))
			col += len(labels[i])
		}
		col++ // Leave one cell between the label (or its cap) and the count.
		if counts[i] > 0 {
			badge.Draw(screen, col, y, numbers[i])
		} else {
			widget.DrawText(screen, col, y, 1, "0", boardStyle.Foreground(theme.ColorBoardFaint))
		}
		x += tabWidth(i) + 1
	}
}

func (b *boardView) deferredCount() int {
	n := 0
	for _, i := range b.sourceItems() {
		if !i.Resolved && i.DeferredAt != nil {
			n++
		}
	}
	return n
}
