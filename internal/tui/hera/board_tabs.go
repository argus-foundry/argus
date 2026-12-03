package hera

import (
	"fmt"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/tui/theme"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/gdamore/tcell/v2"
)

var boardTabKinds = [5]string{"decision", "fyi", "action", "todo", "all"}
var boardTabLabels = [5]string{"Decisions", "FYIs", "Actions", "Todos", "All"}

func (b *boardView) sourceItems() []*db.HeraBoardItem {
	if b.allItems != nil {
		return b.allItems
	}
	return b.items
}

func (b *boardView) counts() [5]int {
	var counts [5]int
	for _, item := range b.sourceItems() {
		if item.Resolved || (!b.showDeferred && item.DeferredAt != nil) {
			continue
		}
		for n, kind := range boardTabKinds[:4] {
			if item.Kind == kind {
				counts[n]++
				counts[4]++
				break
			}
		}
	}
	return counts
}

func (b *boardView) filter(selected int64) {
	b.items = nil
	b.cursor = 0
	expanded := false
	for _, item := range b.allItems {
		if item.Resolved || (!b.showDeferred && item.DeferredAt != nil) {
			continue
		}
		if b.tab != 4 && item.Kind != boardTabKinds[b.tab] {
			continue
		}
		if item.ID == selected {
			b.cursor = len(b.items)
		}
		if item.ID == b.expandedID {
			expanded = true
		}
		b.items = append(b.items, item)
	}
	if !expanded {
		b.expandedID = 0
	}
}

func (p *HeraPage) changeBoardTab(tab int) {
	tab = max(0, min(4, tab))
	if tab == p.board.tab {
		return
	}
	var selected int64
	if item := p.board.selected(); item != nil {
		selected = item.ID
	}
	if p.board.allItems == nil {
		p.board.allItems = p.board.items
	}
	p.board.tab = tab
	if p.boardTabs == nil {
		p.boardTabs = make(map[int64]int)
	}
	p.boardTabs[p.boardOrchID] = tab
	p.board.filter(selected)
	p.board.offset = 0
	p.board.followCursor = true
	uxlog.Log("[board] tab orch=%d kind=%s count=%d", p.boardOrchID, boardTabKinds[tab], len(p.board.items))
}

// Draw a window of whole tabs around the selection. A very narrow viewport
// gets the selected label alone, with no clipped pill or orphaned cap.
func (b *boardView) drawTabs(screen tcell.Screen, x, y, width int) {
	counts := b.counts()
	labels := boardTabLabels
	selected := widget.Pill{Icons: b.icons, Padded: true, Ink: theme.ColorBoardWhite, Under: theme.ColorBoardBG, Fill: theme.ColorBoardTab}
	badge := widget.Pill{Icons: b.icons, Ink: theme.ColorBoardBadgeInk, Under: theme.ColorBoardBG, Ramp: widget.Aurora}
	var numbers [5]string
	for i, count := range counts {
		numbers[i] = fmt.Sprint(count)
	}
	tabWidth := func(i int) int {
		labelWidth := len(labels[i]) + 1
		if i == b.tab {
			labelWidth = selected.Width(labels[i])
		}
		if counts[i] > 0 {
			return labelWidth + badge.Width(numbers[i])
		}
		return labelWidth + 1
	}
	total := 4
	for i := range labels {
		total += tabWidth(i)
	}
	if width <= 44 || total > width {
		labels = [5]string{"Dec", "FYI", "Act", "Todo", "All"}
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
			col += len(labels[i]) + 1
		}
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
