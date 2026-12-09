// Package wizard is the full-screen tview renderer for the onboarding engine
// (internal/onboarding). It is a standalone screen (not a view inside the main
// TUI) drawn with the same theme colors, so `argus init` looks like Argus.
//
// The legend at the bottom and the key dispatch both read the same binding
// list (the screen's declared bindings plus a scroll binding when the content
// overflows), so a screen can never show a key it ignores or handle one it
// does not show.
package wizard

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"github.com/rivo/tview"

	"github.com/argus-foundry/argus/internal/onboarding"
	"github.com/argus-foundry/argus/internal/tui/theme"
)

const (
	headerRows = 4 // brand row, rule, blank, title
	footerRows = 3 // blank, rule, legend
	maxBodyW   = 96
	labelGap   = 2
)

var scrollBinding = onboarding.Binding{
	Keys:    []string{"up", "k", "down", "j", "pgup", "pgdn"},
	Display: "↑/↓",
	Label:   "scroll",
	Action:  onboarding.ActionScroll,
}

type seg struct {
	text  string
	style tcell.Style
}

type row []seg

// view is the wizard page widget. All methods run on the tview goroutine.
type view struct {
	*tview.Box
	screen   onboarding.Screen
	busy     string
	pending  func(onboarding.Action) // nil once an action fired or while busy
	rows     []row
	scroll   int
	overflow bool
	lastW    int
	lastH    int
}

func newView() *view {
	return &view{Box: tview.NewBox(), lastW: 80, lastH: 24}
}

// setScreen installs a page; fire is called at most once, with the action of
// the first binding key pressed.
func (v *view) setScreen(s onboarding.Screen, fire func(onboarding.Action)) {
	v.screen, v.busy, v.pending, v.scroll = s, "", fire, 0
	v.relayout(v.lastW, v.lastH)
}

func (v *view) setBusy(msg string) {
	v.busy, v.pending = msg, nil
}

// bindings is the effective binding list: what the legend shows and what the
// key handler dispatches.
func (v *view) bindings() []onboarding.Binding {
	if v.busy != "" {
		return nil
	}
	bs := append([]onboarding.Binding(nil), v.screen.Bindings...)
	if v.overflow {
		bs = append(bs, scrollBinding)
	}
	return bs
}

func (v *view) legend() string {
	if v.busy != "" {
		return "please wait"
	}
	return onboarding.Legend(v.bindings())
}

// handleKey dispatches a canonical key name and reports whether it was handled.
func (v *view) handleKey(key string) bool {
	for _, b := range v.bindings() {
		for _, k := range b.Keys {
			if k != key {
				continue
			}
			if b.Action == onboarding.ActionScroll {
				v.scrollBy(key)
				return true
			}
			if v.pending != nil {
				fire := v.pending
				v.pending = nil
				fire(b.Action)
			}
			return true
		}
	}
	return false
}

func (v *view) bodyHeight(h int) int { return max(h-headerRows-footerRows, 1) }

func (v *view) scrollBy(key string) {
	page := v.bodyHeight(v.lastH)
	switch key {
	case "up", "k":
		v.scroll--
	case "down", "j":
		v.scroll++
	case "pgup":
		v.scroll -= page
	case "pgdn":
		v.scroll += page
	}
	v.clampScroll()
}

func (v *view) clampScroll() {
	v.scroll = max(min(v.scroll, len(v.rows)-v.bodyHeight(v.lastH)), 0)
}

func (v *view) relayout(w, h int) {
	v.lastW, v.lastH = w, h
	v.rows = layoutRows(v.screen.Lines, min(w-4, maxBodyW))
	v.overflow = len(v.rows) > v.bodyHeight(h)
	v.clampScroll()
}

var (
	styleBrand = tcell.StyleDefault.Foreground(theme.ColorTitle).Bold(true)
	styleDim   = tcell.StyleDefault.Foreground(theme.ColorDimmed)
	styleRule  = tcell.StyleDefault.Foreground(theme.ColorBorder)
	styleText  = tcell.StyleDefault.Foreground(theme.ColorNormal)
	styleHead  = tcell.StyleDefault.Foreground(theme.ColorNormal).Bold(true)
	styleKey   = tcell.StyleDefault.Foreground(theme.ColorKeyHint)
	styleLabel = tcell.StyleDefault.Foreground(theme.ColorKeyLabel)
)

func toneStyle(t onboarding.Tone) (icon string, st tcell.Style) {
	base := tcell.StyleDefault
	switch t {
	case onboarding.ToneOK:
		return "✓", base.Foreground(theme.ColorComplete)
	case onboarding.ToneWarn:
		return "!", base.Foreground(theme.ColorInProgress)
	case onboarding.ToneFail:
		return "✗", base.Foreground(theme.ColorError)
	case onboarding.ToneMuted:
		return "·", styleDim
	}
	return "", styleText
}

// layoutRows flattens lines into drawable rows: an icon column, a padded label
// column, wrapped text, and an indented fix row.
func layoutRows(lines []onboarding.Line, width int) []row {
	labelW := 0
	for _, l := range lines {
		labelW = max(labelW, runewidth.StringWidth(l.Label))
	}
	var out []row
	for _, l := range lines {
		icon, st := toneStyle(l.Tone)
		lead := 0
		if l.Tone != onboarding.ToneText {
			lead = 2
		}
		textX := lead
		if l.Label != "" {
			textX += labelW + labelGap
		}
		wrapped := wrap(l.Text, max(width-textX, 10))
		if len(wrapped) == 0 {
			wrapped = []string{""}
		}
		for i, part := range wrapped {
			var r row
			switch {
			case i == 0 && lead > 0:
				r = append(r, seg{icon + " ", st})
			case lead > 0:
				r = append(r, seg{strings.Repeat(" ", lead), styleText})
			}
			if l.Label != "" {
				lab := ""
				if i == 0 {
					lab = l.Label
				}
				r = append(r, seg{pad(lab, labelW+labelGap), styleDim})
			}
			ts := styleText
			if l.Tone == onboarding.ToneMuted {
				ts = styleDim
			}
			out = append(out, append(r, seg{part, ts}))
		}
		if l.Fix != "" {
			out = append(out, row{
				{strings.Repeat(" ", textX), styleText},
				{"fix: ", styleDim},
				{l.Fix, styleKey},
			})
		}
	}
	return out
}

func pad(s string, w int) string {
	if n := w - runewidth.StringWidth(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

// wrap breaks s on spaces to at most width columns.
func wrap(s string, width int) []string {
	var out []string
	cur := ""
	for _, word := range strings.Fields(s) {
		switch {
		case cur == "":
			cur = word
		case runewidth.StringWidth(cur)+1+runewidth.StringWidth(word) <= width:
			cur += " " + word
		default:
			out = append(out, cur)
			cur = word
		}
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

func put(screen tcell.Screen, x, y, maxX int, text string, st tcell.Style) int {
	for _, r := range text {
		w := runewidth.RuneWidth(r)
		if x+w > maxX {
			break
		}
		screen.SetContent(x, y, r, nil, st)
		x += w
	}
	return x
}

// Draw renders the page, filling its whole rect.
func (v *view) Draw(screen tcell.Screen) {
	v.Box.DrawForSubclass(screen, v)
	x, y, w, h := v.GetInnerRect()
	if w <= 0 || h <= 0 {
		return
	}
	for yy := y; yy < y+h; yy++ {
		for xx := x; xx < x+w; xx++ {
			screen.SetContent(xx, yy, ' ', nil, tcell.StyleDefault)
		}
	}
	v.relayout(w, h)
	left, right := x+2, x+w-2

	put(screen, left, y, right, "ARGUS SETUP", styleBrand)
	if p := v.screen.Progress; p.Total > 0 {
		txt := "step " + itoa(p.Index) + " of " + itoa(p.Total)
		put(screen, right-runewidth.StringWidth(txt), y, right, txt, styleDim)
	}
	for xx := left; xx < right; xx++ {
		screen.SetContent(xx, y+1, '─', nil, styleRule)
	}
	put(screen, left, y+3, right, v.screen.Title, styleHead)

	bodyTop, bodyH := y+headerRows, v.bodyHeight(h)
	bodyRight := min(right, left+maxBodyW)
	if v.busy != "" {
		put(screen, left, bodyTop, bodyRight, v.busy, styleDim)
	} else {
		for i := 0; i < bodyH && v.scroll+i < len(v.rows); i++ {
			cx := left
			for _, s := range v.rows[v.scroll+i] {
				cx = put(screen, cx, bodyTop+i, bodyRight, s.text, s.style)
			}
		}
		if v.overflow {
			put(screen, right-6, y+3, right, scrollHint(v.scroll, len(v.rows), bodyH), styleDim)
		}
	}

	for xx := left; xx < right; xx++ {
		screen.SetContent(xx, y+h-2, '─', nil, styleRule)
	}
	v.drawLegend(screen, left, y+h-1, right)
}

func scrollHint(off, total, page int) string {
	switch {
	case off == 0:
		return "more ↓"
	case off+page >= total:
		return "more ↑"
	}
	return "↑↓"
}

func (v *view) drawLegend(screen tcell.Screen, x, y, maxX int) {
	if v.busy != "" {
		put(screen, x, y, maxX, "please wait", styleDim)
		return
	}
	for i, b := range v.bindings() {
		if i > 0 {
			x = put(screen, x, y, maxX, " · ", styleDim)
		}
		x = put(screen, x, y, maxX, b.Shown(), styleKey)
		x = put(screen, x, y, maxX, " "+b.Label, styleLabel)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// keyName maps a tcell event to the canonical names bindings use. Unnamed
// keys return "".
func keyName(ev *tcell.EventKey) string {
	switch ev.Key() {
	case tcell.KeyEnter:
		return "enter"
	case tcell.KeyEscape:
		return "esc"
	case tcell.KeyUp:
		return "up"
	case tcell.KeyDown:
		return "down"
	case tcell.KeyPgUp:
		return "pgup"
	case tcell.KeyPgDn:
		return "pgdn"
	case tcell.KeyCtrlC:
		return "ctrl+c"
	case tcell.KeyRune:
		if ev.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) != 0 {
			return ""
		}
		if ev.Rune() == ' ' {
			return "space"
		}
		return string(ev.Rune())
	}
	return ""
}
