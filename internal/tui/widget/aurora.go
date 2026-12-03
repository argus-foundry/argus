package widget

import (
	"github.com/gdamore/tcell/v2"
)

// Aurora cycles through the board accent colors in cell space.
func Aurora(cell int) tcell.Color {
	colors := [...]int32{0x714ee8, 0xa46ff3, 0xe08add, 0x6ccfe5, 0x66ddc9, 0x6388ed}
	from := colors[(cell/5)%len(colors)]
	to := colors[(cell/5+1)%len(colors)]
	r, g, b := tcell.NewHexColor(from).RGB()
	tr, tg, tb := tcell.NewHexColor(to).RGB()
	step := int32(cell % 5)
	return tcell.NewRGBColor(r+(tr-r)*step/5, g+(tg-g)*step/5, b+(tb-b)*step/5)
}

// DrawBoardChip renders one styled cell per character, with optional Nerd Font
// caps. The caller reserves the returned width in the containing row.
func DrawBoardChip(screen tcell.Screen, x, y int, label string, icons bool, background tcell.Color) int {
	cells := []rune(" " + label + " ")
	for i, r := range cells {
		accent := Aurora(i)
		style := tcell.StyleDefault.Background(accent).Foreground(tcell.NewHexColor(0x0a1021)).Bold(true)
		if icons && (i == 0 || i == len(cells)-1) {
			r = '\ue0b6'
			if i > 0 {
				r = '\ue0b4'
			}
			style = style.Background(background).Foreground(accent)
		}
		screen.SetContent(x+i, y, r, nil, style)
	}
	return len(cells)
}
