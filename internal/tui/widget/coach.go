package widget

import (
	"strconv"
	"strings"

	"github.com/argus-foundry/argus/internal/tui/theme"
	"github.com/argus-foundry/argus/internal/tutorial"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// CoachHeight is the rows the docked coach panel occupies while shown
// (border included). The rest of the TUI shrinks to fit.
const CoachHeight = 10

// CoachPanel is the tutorial coach: a bordered panel docked under the page
// content. It is a pure observer — it never takes focus and never consumes a
// key; its MouseHandler swallows clicks so they cannot steal focus either.
type CoachPanel struct {
	*tview.Box
	view   tutorial.View
	legend []tutorial.Segment
	have   bool
}

// NewCoachPanel creates an empty (blank) coach panel.
func NewCoachPanel() *CoachPanel { return &CoachPanel{Box: tview.NewBox()} }

// SetContent replaces what the panel draws.
func (c *CoachPanel) SetContent(v tutorial.View, legend []tutorial.Segment) {
	c.view, c.legend, c.have = v, legend, true
}

// View returns the last content set (test accessor).
func (c *CoachPanel) View() tutorial.View { return c.view }

// MouseHandler swallows clicks inside the panel without moving focus: tview's
// default Box handler would steal focus from the real UI on click.
func (c *CoachPanel) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
	return c.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, _ func(p tview.Primitive)) (bool, tview.Primitive) {
		if event == nil {
			return false, nil
		}
		if mx, my := event.Position(); !c.InRect(mx, my) {
			return false, nil
		}
		return true, nil
	})
}

// styled is one word with its style, ready to lay out.
type styled struct {
	text  string
	style tcell.Style
}

func words(segs []tutorial.Segment, text, key tcell.Style) []styled {
	var out []styled
	space := styled{}
	for _, s := range segs {
		if s.Key {
			out = append(out, styled{s.Text, key})
			continue
		}
		if strings.HasPrefix(s.Text, " ") {
			out = append(out, space)
		}
		for i, w := range strings.Fields(s.Text) {
			if i > 0 {
				out = append(out, space)
			}
			out = append(out, styled{w, text})
		}
		if strings.HasSuffix(s.Text, " ") {
			out = append(out, space)
		}
	}
	return out
}

// drawWrapped lays words out with single spaces and returns rows used.
func drawWrapped(screen tcell.Screen, x, y, w, maxRows int, ws []styled) int {
	row, col := 0, 0
	pendingSpace := false
	for _, wd := range ws {
		if wd.text == "" {
			pendingSpace = true
			continue
		}
		n := len([]rune(wd.text))
		need := n
		if col > 0 && pendingSpace {
			need++
		}
		if col > 0 && col+need > w {
			row++
			col = 0
			pendingSpace = false
		}
		if row >= maxRows {
			return maxRows
		}
		if col > 0 && pendingSpace {
			col++
		}
		DrawText(screen, x+col, y+row, w-col, wd.text, wd.style)
		col += n
		pendingSpace = false
	}
	if col > 0 {
		row++
	}
	return row
}

// Draw renders the panel.
func (c *CoachPanel) Draw(screen tcell.Screen) {
	c.Box.DrawForSubclass(screen, c)
	x, y, w, h := c.GetRect()
	if !c.have || w < 4 || h < 4 {
		return
	}
	v := c.view
	title := " Tutorial · " + v.Lesson + " · step " + strconv.Itoa(v.Step) + " of " + strconv.Itoa(v.Total) + " "
	in := DrawBorderedPanel(screen, x, y, w, h, title, theme.StyleFocusedBorder)
	if in.W <= 0 || in.H <= 0 {
		return
	}
	text := theme.StyleNormal
	key := theme.StyleSelected.Reverse(true)
	row := in.Y
	if v.Flash != "" {
		DrawText(screen, in.X, row, in.W, "✓ "+v.Flash, theme.StyleComplete)
	}
	row++
	bodyRows := in.H - 4 // flash line, spacer rows and the legend line
	if bodyRows < 1 {
		bodyRows = 1
	}
	used := drawWrapped(screen, in.X, row, in.W, bodyRows, words(v.Segments, text, key))
	row += used
	if len(v.Hint) > 0 && row < in.Y+in.H-1 {
		row++
		hint := append([]tutorial.Segment{{Text: "Hint: "}}, v.Hint...)
		drawWrapped(screen, in.X, row, in.W, in.Y+in.H-1-row, words(hint, theme.StyleDimmed, key))
	}
	drawWrapped(screen, in.X, in.Y+in.H-1, in.W, 1, words(c.legend, theme.StyleDimmed, key))
}
