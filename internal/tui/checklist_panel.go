package tui

import (
	"fmt"
	"time"

	"github.com/argus-foundry/argus/internal/transcriptstate"
	"github.com/argus-foundry/argus/internal/tui/theme"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
)

type checklistPanel struct {
	*tview.Box
	steps                    []transcriptstate.Step
	openDone, focused, icons bool
	blocker                  string
	onFocus                  func()
	now                      func() time.Time
	phase                    int
	pulse                    []checklistCell
}

type checklistCell struct {
	x, y  int
	mark  rune
	style tcell.Style
}

func (p *checklistPanel) counts() (done, current, pending int) {
	current = -1
	for i, step := range p.steps {
		switch {
		case step.Status == transcriptstate.Done:
			done++
		case step.Status == transcriptstate.Current && current == -1:
			current = i
		default:
			pending++
		}
	}
	return
}

func (p *checklistPanel) height() int {
	done, current, pending := p.counts()
	height := 4 + pending
	if done > 0 {
		height++
		if p.openDone {
			height += done - 1
		}
	}
	if current >= 0 {
		height++
		if p.blocker != "" {
			height++
		}
	}
	if !p.openDone {
		height++
	}
	return height
}

func (p *checklistPanel) Draw(screen tcell.Screen) {
	p.pulse = p.pulse[:0]
	x, y, w, h := p.GetRect()
	if w < 18 || h < 5 || len(p.steps) == 0 {
		return
	}
	base := tcell.StyleDefault.Background(theme.ColorBoardBG)
	muted := base.Foreground(theme.ColorBoardMuted)
	faint := base.Foreground(theme.ColorBoardFaint)
	title := muted.Bold(true)
	if p.focused {
		title = title.Foreground(theme.ColorBoardWhite)
	}
	widget.FillArea(screen, x, y, w, h, ' ', base)
	widget.DrawBorder(screen, x, y, w, h, base.Foreground(theme.ColorBoardLine))
	widget.DrawText(screen, x+2, y, w-4, " Checklist ", title)
	done, current, pending := p.counts()
	position := done
	if current >= 0 {
		position = current + 1
	}
	right := fmt.Sprintf(" %d of %d ", position, len(p.steps))
	if w >= 16+len(right) {
		widget.DrawText(screen, x+w-1-len(right), y, len(right), right, muted)
	}

	ix, iw, row, bottom := x+2, w-4, y+1, y+h-1
	summary := fmt.Sprintf("%d done · %d to go", done, pending)
	p.drawMeter(screen, ix, row, iw, current, summary, faint, muted)
	row += 2
	// Keep the active row and its blocker visible when a long list runs out of space.
	activeRows := 0
	if current >= 0 {
		activeRows = 1
		if p.blocker != "" && bottom-row >= 2 {
			activeRows++
		}
	}
	if done > 0 && row < bottom-activeRows {
		row = p.drawDone(screen, ix, row, iw, bottom-activeRows, done, muted, faint)
	}
	for i, step := range p.steps {
		if row >= bottom {
			break
		}
		switch {
		case i == current:
			row = p.drawCurrent(screen, ix, row, iw, bottom, step, muted)
			activeRows = 0
		case step.Status != transcriptstate.Done && row < bottom-activeRows:
			screen.SetContent(ix, row, '○', nil, faint)
			checklistText(screen, ix+2, row, iw-2, step.Title, muted)
			row++
		}
	}
	p.paintPulse(screen)
}

func (p *checklistPanel) drawMeter(screen tcell.Screen, x, y, width, current int, summary string, faint, muted tcell.Style) {
	segments := min(len(p.steps), max(1, width-runewidth.StringWidth(summary)-1))
	for col := range segments {
		i := col
		if len(p.steps) > segments {
			i = col * len(p.steps) / segments
			if current >= i && current < (col+1)*len(p.steps)/segments {
				i = current
			}
		}
		switch {
		case i == current:
			p.pulse = append(p.pulse, checklistCell{x + col, y, '▰', faint})
		case p.steps[i].Status == transcriptstate.Done:
			color := widget.Aurora(float64(i) / float64(max(1, len(p.steps)-1)))
			screen.SetContent(x+col, y, '▰', nil, faint.Foreground(color))
		default:
			screen.SetContent(x+col, y, '▱', nil, faint)
		}
	}
	checklistText(screen, x+segments+1, y, width-segments-1, summary, muted)
}

func (p *checklistPanel) drawDone(screen tcell.Screen, x, row, width, bottom, done int, muted, faint tcell.Style) int {
	if !p.openDone {
		widget.DrawBoardChip(screen, x, row, "✓", p.icons, theme.ColorBoardBG)
		count := fmt.Sprintf("%d done", done)
		widget.DrawText(screen, x+4, row, width-4, count, muted)
		widget.DrawText(screen, x+6+len(count), row, width-6-len(count), "↵ show", faint)
		return row + 1
	}
	first := row
	for _, step := range p.steps {
		if row >= bottom || step.Status != transcriptstate.Done {
			continue
		}
		widget.DrawBoardChip(screen, x, row, "✓", p.icons, theme.ColorBoardBG)
		checklistText(screen, x+4, row, width-12, step.Title, muted)
		if row == first {
			widget.DrawText(screen, x+width-6, row, 6, "↵ hide", faint)
		}
		row++
	}
	return row
}

func (p *checklistPanel) drawCurrent(screen tcell.Screen, x, y, width, bottom int, step transcriptstate.Step, muted tcell.Style) int {
	height := 1
	if p.blocker != "" && y+1 < bottom {
		height = 2
	}
	bg := theme.ColorBoardRing
	if screen.Colors() <= 256 {
		bg = theme.ColorBoardRing256
	}
	tint := muted.Background(bg)
	widget.FillArea(screen, x-1, y, width+2, height, ' ', tint)
	p.pulse = append(p.pulse, checklistCell{x, y, '▸', tint.Bold(true)})
	room := width - 2
	if !step.Started.IsZero() {
		elapsed := checklistElapsed(p.now().Sub(step.Started))
		clockCol := width - max(4, len(elapsed))
		widget.DrawText(screen, x+clockCol, y, width-clockCol, elapsed, tint)
		room = min(room, clockCol-5)
	}
	checklistText(screen, x+2, y, room, step.Title, tint.Foreground(theme.ColorBoardWhite).Bold(true))
	if height == 2 {
		checklistText(screen, x+2, y+1, width-2, "↳ waiting on you · "+p.blocker, tint.Foreground(theme.ColorBoardReason).Italic(true))
	}
	return y + height
}

func checklistElapsed(d time.Duration) string {
	d = max(0, d)
	switch {
	case d >= time.Hour:
		return fmt.Sprintf("%dh%02dm", d/time.Hour, d%time.Hour/time.Minute)
	case d >= time.Minute:
		return fmt.Sprintf("%dm", d/time.Minute)
	default:
		return fmt.Sprintf("%ds", d/time.Second)
	}
}

func checklistText(screen tcell.Screen, x, y, width int, text string, style tcell.Style) {
	if width <= 0 {
		return
	}
	g := uniseg.NewGraphemes(runewidth.Truncate(text, width, "…"))
	for g.Next() {
		if cells := runewidth.StringWidth(g.Str()); cells > 0 {
			screen.Put(x, y, g.Str(), style)
			x += cells
		}
	}
}

func (p *checklistPanel) paintPulse(screen tcell.Screen) {
	color := widget.BoardCycle(float64(p.phase) / widget.BoardCycleFrames)
	for _, cell := range p.pulse {
		screen.SetContent(cell.x, cell.y, cell.mark, nil, cell.style.Foreground(color))
	}
}

func (p *checklistPanel) animate(screen tcell.Screen) bool {
	if len(p.pulse) == 0 {
		return false
	}
	p.phase = (p.phase + 1) % widget.BoardCycleFrames
	p.paintPulse(screen)
	return true
}

func (p *checklistPanel) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return p.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, _ func(tview.Primitive)) (bool, tview.Primitive) {
		_, _, w, h := p.GetRect()
		if w > 0 && h > 0 && p.InRect(event.Position()) && (action == tview.MouseLeftClick || action == tview.MouseLeftDown) {
			p.onFocus()
			return true, nil
		}
		return false, nil
	})
}
