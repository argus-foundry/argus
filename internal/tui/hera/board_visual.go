package hera

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/tui/theme"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

var boardStyle = tcell.StyleDefault.Foreground(theme.ColorBoardText).Background(theme.ColorBoardBG)

type boardLineChip struct {
	column int
	label  string
	pill   widget.Pill
}

func boardRecommendationBG(screen tcell.Screen) tcell.Color {
	if screen.Colors() <= 256 {
		return theme.ColorBoardRecRow256
	}
	return theme.ColorBoardRecRow
}

func (b *boardView) countPill() widget.Pill {
	return widget.Pill{Icons: b.icons, Under: theme.ColorBoardBG, Ink: theme.ColorBoardBadgeInk, Fill: theme.ColorInReview}
}

func drawBoardCountPill(screen tcell.Screen, x, y, width int, label string, pill widget.Pill) int {
	pillWidth := pill.Width(label)
	if pillWidth > width {
		return 0
	}
	pill.Draw(screen, x, y, label)
	return pillWidth
}

func (b *boardView) drawTitle(screen tcell.Screen, x, y, width int, title string, style tcell.Style) {
	widget.DrawText(screen, x, y, width, title, style)
	col := runewidth.StringWidth(title)
	if count := b.openAttentionCount(); count > 0 {
		label := strconv.Itoa(count)
		if b.titleCountPill {
			col += drawBoardCountPill(screen, x+col, y, width-col, label, b.countPill())
		} else if col+len(label) <= width {
			widget.DrawText(screen, x+col, y, width-col, label+" ", style)
			col += len(label)
		}
	}
	if count := b.deferredCount(); count > 0 {
		label := fmt.Sprintf(" · %d deferred ", count)
		if col+runewidth.StringWidth(label) <= width {
			widget.DrawText(screen, x+col, y, width-col, label, style)
		}
	}
}

func (b *boardView) cardLines(item *db.HeraBoardItem, width int) []boardLine {
	expanded := b.expandedID == item.ID
	kind := boardKindLabel(item)
	if kind != "" {
		kind = strings.ToUpper(kind[:1]) + kind[1:]
		if kind == "Fyi" {
			kind = "FYI"
		}
	}
	mark := '●'
	if item.Read {
		mark = '○'
	}
	status := "Open"
	if item.SentBack != nil {
		status = "Sent back"
	}
	meta := fmt.Sprintf("%s #%d · %c %s", kind, item.ID, mark, status)
	lines := []boardLine{{text: meta, tone: boardTone(item), unreadMark: !item.Read}}
	subject := boardText(item.Subject)
	title := widget.WrapPreservingLines(subject, width)
	if !expanded {
		title = []string{runewidth.Truncate(subject, width, "…")}
	}
	for _, row := range title {
		lines = append(lines, boardLine{text: row, bold: true, ink: theme.ColorBoardWhite})
	}
	if item.SentBack != nil {
		reason := "↩ Not done: " + boardText(item.SentBack.Reason())
		rows := widget.WrapPreservingLines(reason, width)
		if !expanded {
			rows = []string{runewidth.Truncate(strings.ReplaceAll(reason, "\n", " "), width, "…")}
		}
		for _, row := range rows {
			lines = append(lines, boardLine{text: row, ink: theme.ColorBoardReason, italic: true})
		}
	}
	if expanded {
		if item.ResidentApproval {
			return append(lines, approvalBodyLines(item.Body, width)...)
		}
		lines = append(lines, b.bodyLines(item, width)...)
		lines = append(lines, boardMetaLines(item, width)...)
	}
	return lines
}

func (b *boardView) bodyLines(item *db.HeraBoardItem, width int) []boardLine {
	var lines []boardLine
	if item.Body != "" {
		lines = boardBodyLines(item.Body, width)
		for i := range lines {
			lines[i].ink = theme.ColorBoardMuted
		}
	}
	if item.Structured != nil {
		if len(lines) > 0 {
			lines = append(lines, boardLine{})
		}
		for n, option := range item.Structured.Options {
			lines = append(lines, b.optionLines(item.Structured, option, n+1, width)...)
		}
		if item.Structured.Recommended == "" {
			lines = append(lines, boardReasonLines(item.Structured.Reason, width)...)
		}
	}
	return lines
}

func (b *boardView) optionLines(structure *db.HeraBoardStructure, option db.HeraBoardOption, number, width int) []boardLine {
	recommended := option.ID == structure.Recommended
	key := strconv.Itoa(number)
	keyStyle := widget.Pill{Icons: b.icons, Ink: theme.ColorBoardMuted, Under: theme.ColorBoardBG, Fill: theme.ColorBoardKey}
	// These widths also cover the tiny text-only layout.
	if width < keyStyle.Width(key)+3 {
		return []boardLine{{text: key + " " + boardText(option.Label), bold: recommended}}
	}
	recStyle := widget.Pill{
		Icons: b.icons, Padded: true, Ink: theme.ColorBoardBadgeInk,
		Ramp: func(t float64) tcell.Color { return widget.ColorRamp(theme.BoardPastel[:], t) },
	}
	const recommendation = "Recommended"
	keyX := width - keyStyle.Width(key)
	label := "○ " + boardText(option.Label)
	recX := keyX - recStyle.Width(recommendation)
	inline := recommended && runewidth.StringWidth(label) < recX
	lineWidth := keyX - 1
	if inline {
		lineWidth = recX - 1
	}
	var lines []boardLine
	for _, wrapped := range widget.WrapPreservingLines(label, lineWidth) {
		lines = append(lines, boardLine{text: wrapped, bold: recommended, recommended: recommended})
	}
	lines[0].chips = []boardLineChip{{keyX, key, keyStyle}}
	if recommended {
		lines[0].ink = theme.ColorBoardWhite
		switch {
		case inline:
			lines[0].chips = append(lines[0].chips, boardLineChip{recX, recommendation, recStyle})
		case recStyle.Width(recommendation) <= width:
			lines = append(lines, boardLine{recommended: true, chips: []boardLineChip{{0, recommendation, recStyle}}})
		default:
			lines = append(lines, boardLine{text: recommendation, recommended: true})
		}
		lines = append(lines, boardReasonLines(structure.Reason, width)...)
	}
	for _, detail := range []struct{ label, text string }{
		{"", option.Summary}, {"Upside: ", option.Upside}, {"Downside: ", option.Downside},
	} {
		if detail.text != "" {
			lines = append(lines, boardBodyLines(detail.label+detail.text, width)...)
		}
	}
	return lines
}

func boardReasonLines(reason string, width int) []boardLine {
	if strings.TrimSpace(reason) == "" {
		return nil
	}
	var lines []boardLine
	for n, row := range widget.WrapPreservingLines(boardText(reason), max(1, width-4)) {
		prefix := "    "
		if n == 0 {
			prefix = "  ↳ "
		}
		lines = append(lines, boardLine{text: prefix + row, ink: theme.ColorBoardReason, italic: true})
	}
	return lines
}

func (b *boardView) resolvedLine(item *db.HeraBoardItem, width int) boardLine {
	label := fmt.Sprintf("#%d %s", item.ID, boardText(item.Subject))
	line := boardLine{text: label, ink: theme.ColorBoardMuted, strike: true}
	check := widget.Pill{Icons: b.icons, Under: theme.ColorBoardBG, Ink: theme.ColorBoardBadgeInk, Ramp: widget.Aurora}
	prefix := strings.Repeat(" ", check.Width("✓")+1)
	if width <= len(prefix) {
		line.text = runewidth.Truncate(label, width, "…")
		return line
	}
	line.chips = []boardLineChip{{0, "✓", check}}
	var outcome string
	if item.Structured != nil {
		for _, option := range item.Structured.Options {
			if option.ID == item.ResolutionChoice {
				outcome = boardText(option.Label)
				break
			}
		}
	}
	if outcome != "" {
		chip := widget.Pill{Icons: b.icons, Padded: true, Under: theme.ColorBoardBG, Ink: theme.ColorBoardOutcomeInk, Fill: theme.ColorBoardOutcome}
		outcome = runewidth.Truncate(outcome, max(1, width/2-4), "…")
		col := width - chip.Width(outcome)
		if col > len(prefix)+1 {
			line.chips = append(line.chips, boardLineChip{col, outcome, chip})
			width = col - 1
		}
	}
	line.text = prefix + runewidth.Truncate(label, max(0, width-len(prefix)), "…")
	return line
}

type boardEdge struct {
	x, y     int
	position float64
	rune     rune
}

func (b *boardView) drawRows(screen tcell.Screen, inner widget.InnerRect, lines []boardLine, focused bool) {
	start, end := b.offset, min(len(lines), b.offset+inner.H)
	top, bottom := -1, -1
	for n, line := range lines {
		if line.active && line.card == cardTop {
			top = n
		}
		if line.active && line.card == cardBottom {
			bottom = n
			break
		}
	}
	if top >= 0 {
		ringBG := theme.ColorBoardRing
		if screen.Colors() <= 256 {
			ringBG = theme.ColorBoardRing256
		}
		for n := max(start, top-1); n < min(end, bottom+2); n++ {
			y := inner.Y + n - start
			style := boardStyle.Background(ringBG)
			if n < top || n > bottom {
				widget.FillArea(screen, inner.X-1, y, inner.W+2, 1, ' ', style)
			} else {
				screen.SetContent(inner.X-1, y, ' ', nil, style)
				screen.SetContent(inner.X+inner.W, y, ' ', nil, style)
			}
		}
	}
	for n := start; n < end; n++ {
		line, y := lines[n], inner.Y+n-start
		if line.card == 0 {
			line.draw(screen, inner.X, y, inner.W, focused)
			continue
		}
		if line.recommended {
			bg := boardRecommendationBG(screen)
			widget.FillArea(screen, inner.X+1, y, inner.W-2, 1, ' ', boardStyle.Background(bg))
			for i := range line.chips {
				line.chips[i].pill.Under = bg
				if line.chips[i].pill.Fill == theme.ColorBoardKey {
					line.chips[i].pill.Ink = theme.ColorBoardReason
				}
			}
		}
		drawEdge := func(col int, r rune, along int) {
			if line.active {
				perimeter := 2 * (inner.W - 1 + bottom - top)
				b.edges = append(b.edges, boardEdge{inner.X + col, y, float64(along) / float64(perimeter), r})
			} else {
				screen.SetContent(inner.X+col, y, r, nil, boardStyle.Foreground(theme.ColorBoardLine))
			}
		}
		w := inner.W
		switch line.card {
		case cardTop:
			drawEdge(0, '╭', 0)
			for col := 1; col < w-1; col++ {
				drawEdge(col, '─', col)
			}
			drawEdge(w-1, '╮', w-1)
		case cardBottom:
			drawEdge(0, '╰', 2*w+bottom-top-2)
			for col := 1; col < w-1; col++ {
				drawEdge(col, '─', 2*w+bottom-top-2-col)
			}
			drawEdge(w-1, '╯', w+bottom-top-1)
		default:
			drawEdge(0, '│', 2*(w+bottom-top-1)-(n-top))
			drawEdge(w-1, '│', w+n-top-1)
			line.draw(screen, inner.X+2, y, w-4, focused)
		}
	}
	b.paintBorder(screen)
}

func (b *boardView) paintBorder(screen tcell.Screen) {
	for _, edge := range b.edges {
		position := edge.position + float64(b.phase)/widget.BoardCycleFrames
		color := widget.BoardCycle(position)
		screen.SetContent(edge.x, edge.y, edge.rune, nil, boardStyle.Foreground(color))
	}
}

func (b *boardView) animateBorder(screen tcell.Screen) bool {
	if len(b.edges) == 0 {
		return false
	}
	b.phase = (b.phase + 1) % widget.BoardCycleFrames
	b.paintBorder(screen)
	return true
}
