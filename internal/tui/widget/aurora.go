package widget

import (
	"math"

	"github.com/argus-foundry/argus/internal/tui/theme"
	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"github.com/rivo/uniseg"
)

// ColorRamp interpolates across the provided theme stops.
func ColorRamp(stops []tcell.Color, position float64) tcell.Color {
	offset := min(1, max(0, position)) * float64(len(stops)-1)
	index := min(int(offset), len(stops)-2)
	amount := offset - float64(index)
	r, g, b := stops[index].RGB()
	tr, tg, tb := stops[index+1].RGB()
	mix := func(from, to int32) int32 {
		return from + int32(math.Round(float64(to-from)*amount))
	}
	return tcell.NewRGBColor(mix(r, tr), mix(g, tg), mix(b, tb))
}

func Aurora(position float64) tcell.Color {
	return ColorRamp(theme.BoardAurora[:], position)
}

const BoardCycleFrames = 24

func BoardCycle(position float64) tcell.Color {
	return ColorRamp(theme.BoardCycle[:], position-math.Floor(position))
}

// Pill draws one row with either Nerd Font caps or square caps at the same
// cell positions. Padded pills leave an extra space on each side of the label.
type Pill struct {
	Icons, Padded    bool
	Ink, Under, Fill tcell.Color
	Ramp             func(float64) tcell.Color
}

func (p Pill) Width(label string) int {
	width := runewidth.StringWidth(label) + 2
	if p.Padded {
		width += 2
	}
	return width
}

func (p Pill) Draw(screen tcell.Screen, x, y int, label string) {
	if p.Padded {
		label = " " + label + " "
	}
	fill := func(position float64) tcell.Color {
		if p.Ramp != nil {
			return p.Ramp(position)
		}
		return p.Fill
	}
	style := tcell.StyleDefault.Foreground(p.Ink).Bold(true)
	width := runewidth.StringWidth(label)
	left, right := ' ', ' '
	leftStyle, rightStyle := style.Background(fill(0)), style.Background(fill(1))
	if p.Icons {
		left, right = '\ue0b6', '\ue0b4'
		leftStyle = leftStyle.Foreground(fill(0)).Background(p.Under).Bold(false)
		rightStyle = rightStyle.Foreground(fill(1)).Background(p.Under).Bold(false)
	}
	screen.SetContent(x, y, left, nil, leftStyle)
	screen.SetContent(x+width+1, y, right, nil, rightStyle)
	col := 0
	g := uniseg.NewGraphemes(label)
	for g.Next() {
		runes := g.Runes()
		w := runewidth.StringWidth(g.Str())
		if w > 0 {
			screen.SetContent(x+1+col, y, runes[0], runes[1:], style.Background(fill(float64(col)/float64(max(1, width-1)))))
			col += w
		}
	}
}

// DrawBoardChip draws a compact Aurora badge and returns its width.
func DrawBoardChip(screen tcell.Screen, x, y int, label string, icons bool, background tcell.Color) int {
	p := Pill{Icons: icons, Under: background, Ink: theme.ColorBoardBadgeInk, Ramp: Aurora}
	p.Draw(screen, x, y, label)
	return p.Width(label)
}
