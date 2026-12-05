package hera

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/argus-foundry/argus/internal/app/agentview"
	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/tui/keymap"
	"github.com/argus-foundry/argus/internal/tui/theme"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
)

// BoardDisabledText is what a board pane and the TUI notices say when
// [board] enabled = false.
const BoardDisabledText = "Board disabled ([board] enabled = false)"

type boardView struct {
	unavailable  bool
	disabled     bool // [board] enabled = false
	showDeferred bool
	showFinished bool
	prFreshUntil time.Time
	allItems     []*db.HeraBoardItem
	tab          int
	items        []*db.HeraBoardItem
	cursor       int
	offset       int
	expandedID   int64
	followCursor bool
	icons        bool
	startKey     string // task view's configured Start it binding
	finishedKey  string // task view's configured Show finished binding
	deferredKey  string // task view's configured Show deferred binding
	decideKey    string // task view's configured Decide binding
	pickHint     string
	rect         widget.InnerRect
	edges        []boardEdge
	phase        int

	showPaletteContext bool
	titleCountPill     bool
}

func newBoardView() *boardView { return &boardView{} }

func (p *HeraPage) SetBoardAuto(enabled bool) {
	p.boardAuto = enabled
	p.rail.SetBoardAuto(enabled)
}

// BoardActions reports the board commands applicable to the current region.
// Physical dispatch stays in InputHandler so palette actions obey identical
// focus, filtering, and PTY forwarding rules.
func (p *HeraPage) BoardActions() []keymap.Action {
	if !p.detailsMode || p.rail.Filtering() {
		return nil
	}
	switch p.focus.State() {
	case FocusRail:
		return []keymap.Action{keymap.ActBoardToggle}
	case FocusAgent:
		if p.showBoard {
			var actions []keymap.Action
			for _, act := range keymap.ContextOrder(keymap.CtxHeraBoard) {
				if index := keymap.BoardOptionIndex(act); index >= 0 &&
					(p.IsRemote() || p.OnBoardAnswer == nil || index >= len(boardDecisionOptions(p.board.selected()))) {
					continue
				}
				if p.board.actionAvailable(act) {
					actions = append(actions, act)
				}
			}
			return actions
		}
		return []keymap.Action{keymap.ActBoardToggle}
	default:
		return nil
	}
}

func boardDecisionOptions(item *db.HeraBoardItem) []db.HeraBoardOption {
	if item == nil || item.Kind != "decision" || item.Resolved || item.ResidentApproval || item.Structured == nil {
		return nil
	}
	return item.Structured.Options
}

func (b *boardView) decisionPickHint(keys *keymap.Keymap, enabled bool) string {
	count := len(boardDecisionOptions(b.selected()))
	if !enabled || count == 0 {
		return ""
	}
	bindings := keys.BoardOptionBindings()
	count = min(count, len(bindings))
	labels := make([]string, 0, count)
	isDefault := true
	for index, binding := range bindings[:count] {
		label := binding.String()
		labels = append(labels, label)
		isDefault = isDefault && label == string(rune('1'+index))
	}
	if isDefault {
		return "1-9 pick"
	}
	return strings.Join(labels, "/") + " pick"
}

func (b *boardView) pickDecisionOption(index int, answer func(*db.HeraBoardItem, db.HeraBoardOption)) {
	item := b.selected()
	options := boardDecisionOptions(item)
	if answer == nil || index >= len(options) {
		uxlog.Log("[board] action skipped tab=%s option=%d", boardTabKinds[b.tab], index+1)
		return
	}
	answer(item, options[index])
}

func (b *boardView) actionAvailable(act keymap.Action) bool {
	tasks := b.isTasksTab()
	switch act {
	case keymap.ActBoardDismiss, keymap.ActBoardDefer, keymap.ActBoardShowDeferred, keymap.ActBoardCopy:
		return !tasks
	default:
		return true
	}
}

// coordBoardLevel is the envelope urgency for a coordinator row. Quiet items
// (todos, trigger-pending actions) never raise it, so those rows keep the
// ordinary coordinator glyph.
func (r *Rail) coordBoardLevel(orchID int64) heramodel.BoardLevel {
	if !r.boardAuto {
		return heramodel.BoardLevelNone
	}
	if o := r.model.OrchByID(orchID); o != nil {
		if c := o.CoordRole(); c != nil {
			return c.BoardLevel
		}
	}
	return heramodel.BoardLevelNone
}

func (r *Rail) coordMarker(orchID int64) rune {
	if r.coordBoardLevel(orchID) != heramodel.BoardLevelNone {
		return '\U000f01ee' // nf-md-email
	}
	return heraIconCoord
}

func (p *HeraPage) updateBoard(o *heramodel.OrchView) {
	if o == nil {
		finished := p.board.showFinished
		p.boardOrchID = 0
		p.showBoard = false
		p.board = newBoardView()
		p.board.showFinished = finished
		return
	}
	c := o.CoordRole()
	wasUnavailable := p.board.unavailable
	if p.boardOrchID != o.ID {
		finished := p.board.showFinished
		p.board = newBoardView()
		p.board.showFinished = finished
		p.showBoard = p.boardAuto && c != nil && (c.BoardUnread > 0 || c.BoardUnavailable)
		p.boardOrchID = o.ID
		uxlog.Log("[board] selection orch=%d board=%v", o.ID, p.showBoard)
	}
	p.board.unavailable = c != nil && c.BoardUnavailable
	p.board.disabled = p.boardDisabled
	if wasUnavailable && c != nil && c.BoardUnread > 0 && p.boardAuto {
		p.showBoard = true
	}
	var selected int64
	if i := p.board.selected(); i != nil {
		selected = i.ID
	}
	// Only newly unread versions trigger auto-show. A manual switch to the
	// plan must survive ordinary refreshes of the same open reminders.
	var arrival *db.HeraBoardItem
	if p.residentMode && p.boardAuto && !p.showBoard && c != nil {
		for _, item := range c.BoardItems {
			if !heramodel.BoardAttention(item) {
				continue
			}
			known := false
			for _, old := range p.board.sourceItems() {
				if old.ID == item.ID && !old.Read && old.UpdatedAt.Equal(item.UpdatedAt) {
					known = true
					break
				}
			}
			if !known {
				p.showBoard = true
				arrival = item
				uxlog.Log("[board] unread arrival orch=%d item=%d resident=%v", o.ID, item.ID, p.residentMode)
				break
			}
		}
	}
	p.board.allItems = []*db.HeraBoardItem{}
	p.board.prFreshUntil = time.Time{}
	if c != nil {
		// The model already sorts; sorting again keeps injected/remote models
		// in the shared order (blocking, ordinary, quiet) at no cost.
		p.board.allItems = append(p.board.allItems, c.BoardItems...)
		heramodel.SortBoardItems(p.board.allItems)
		var openTasks, finishedTasks, stalePRs int
		for _, item := range c.BoardItems {
			if item.Task == nil {
				continue
			}
			if item.Resolved {
				finishedTasks++
				continue
			}
			openTasks++
			evidence := item.Task.Evidence
			if evidence.PRURL != "" && !evidence.Fresh && (!evidence.PRAvailable || evidence.PRState != "merged") {
				stalePRs++
			}
			if evidence.Fresh && evidence.ObservedAt != nil {
				expiry := evidence.ObservedAt.Add(db.HeraBoardTaskPRFreshness)
				if p.board.prFreshUntil.IsZero() || expiry.Before(p.board.prFreshUntil) {
					p.board.prFreshUntil = expiry
				}
			}
		}
		uxlog.Log("[board] task snapshot role=%d open=%d finished=%d stale_or_unavailable_pr=%d", c.RoleID, openTasks, finishedTasks, stalePRs)
	}
	if p.boardTabs == nil {
		p.boardTabs = make(map[int64]int)
	}
	if tab, ok := p.boardTabs[o.ID]; ok {
		p.board.tab = tab
	} else {
		tab, hasItems := p.board.firstOpenTab()
		p.board.tab = tab
		if hasItems {
			p.boardTabs[o.ID] = tab
		}
	}
	expandedID := p.board.expandedID
	p.board.filter(selected)
	if arrival != nil {
		p.selectBoardItem(arrival)
	}
	if expandedID != 0 && p.board.expandedID == 0 {
		uxlog.Log("[board] expansion cleared orch=%d item=%d: no longer visible", o.ID, expandedID)
	}
}

func (b *boardView) selected() *db.HeraBoardItem {
	if b.cursor < 0 || b.cursor >= len(b.items) {
		return nil
	}
	return b.items[b.cursor]
}

func boardText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
}

func (b *boardView) openAttentionCount() int {
	n := 0
	for _, item := range b.sourceItems() {
		if !item.Resolved && !item.QuietForAttention() {
			n++
		}
	}
	return n
}

func (b *boardView) hints(keys *keymap.Keymap, focused bool) []string {
	label := func(act keymap.Action) string {
		binding, _ := keys.BindingFor(keymap.CtxHeraBoard, act)
		if binding.String() == "left" {
			return "←"
		}
		if binding.String() == "right" {
			return "→"
		}
		return binding.String()
	}
	if !focused {
		return []string{"⌘→ open board", label(keymap.ActBoardToggle) + " plan"}
	}
	hints := []string{
		label(keymap.ActBoardTabPrev) + "/" + label(keymap.ActBoardTabNext) + " tabs",
		label(keymap.ActBoardDown) + "/" + label(keymap.ActBoardUp) + " move",
		"⏎ expand",
		label(keymap.ActBoardReply) + " reply",
	}
	if !b.isTasksTab() {
		hints = append(hints,
			label(keymap.ActBoardDismiss)+" clear",
			label(keymap.ActBoardCopy)+" copy",
			label(keymap.ActBoardDefer)+" defer",
			label(keymap.ActBoardShowDeferred)+" deferred",
		)
	}
	return append(hints, label(keymap.ActBoardDecide)+" decide", label(keymap.ActBoardToggle)+" plan", "ctrl+q back")
}

func (b *boardView) finishedHint(binding string) string {
	if b.showFinished {
		return binding + " hide finished"
	}
	return binding + " show finished"
}

func drawBoardHints(screen tcell.Screen, x, y, width int, hints []string) {
	style := boardStyle.Foreground(theme.ColorBoardMuted)
	for i, hint := range hints {
		if i > 0 {
			hint = " · " + hint
		}
		cells := uniseg.StringWidth(hint)
		if cells > width {
			break
		}
		screen.PutStrStyled(x, y, hint, style)
		x += cells
		width -= cells
	}
}

type boardLine struct {
	text           string
	bold, selected bool
	boldRunes      []bool
	// tone colors a header: "blocking" stands out, "quiet" dims deferred work.
	tone                        string
	card                        boardCardLine
	active                      bool
	ink                         tcell.Color
	italic, strike, recommended bool
	unreadMark                  bool
	chips                       []boardLineChip
}

type boardCardLine uint8

const (
	cardTop boardCardLine = iota + 1
	cardBody
	cardBottom
)

// boardBold removes only paired, nonempty bold markers. Other syntax stays literal.
func boardBold(s string) (string, []bool) {
	var text strings.Builder
	var bold []bool
	appendText := func(s string, strong bool) {
		text.WriteString(s)
		for range s {
			bold = append(bold, strong)
		}
	}
	for len(s) > 0 {
		start := strings.Index(s, "**")
		if start < 0 {
			appendText(s, false)
			break
		}
		end := strings.Index(s[start+2:], "**")
		if end <= 0 {
			appendText(s[:start+2], false)
			s = s[start+2:]
			continue
		}
		appendText(s[:start], false)
		appendText(s[start+2:start+2+end], true)
		s = s[start+4+end:]
	}
	return text.String(), bold
}

// boardListPrefixLen returns the byte length of a list prefix: optional leading
// spaces (nesting, one level per two spaces) then "- ", "* " or "N. ". Zero
// means the line is not a list item and stays literal.
func boardListPrefixLen(line string) int {
	spaces := len(line) - len(strings.TrimLeft(line, " "))
	rest := line[spaces:]
	switch {
	case strings.HasPrefix(rest, "- "), strings.HasPrefix(rest, "* "):
		return spaces + 2
	}
	digits := 0
	for digits < len(rest) && digits < 9 && rest[digits] >= '0' && rest[digits] <= '9' {
		digits++
	}
	if digits > 0 && strings.HasPrefix(rest[digits:], ". ") {
		return spaces + digits + 2
	}
	return 0
}

func boardBodyLines(body string, width int) []boardLine {
	var lines []boardLine
	indent := strings.Repeat(" ", min(2, max(0, width-1)))
	body, allBold := boardBold(strings.TrimRight(boardText(body), "\n"))
	offset := 0
	for _, paragraph := range strings.Split(body, "\n") {
		length := utf8.RuneCountInString(paragraph)
		bold := allBold[offset : offset+length]
		offset += length + 1
		bullet := ""
		if n := boardListPrefixLen(paragraph); n > 0 {
			bullet, paragraph = paragraph[:n], paragraph[n:]
			bold = bold[n:]
		}
		source := []rune(paragraph)
		pos := 0
		padding := indent + strings.Repeat(" ", min(len(bullet), max(0, width-len(indent)-1)))
		for n, wrapped := range widget.WrapPreservingLines(paragraph, max(1, width-len(padding))) {
			prefix := padding
			if n == 0 && bullet != "" {
				prefix = indent + bullet[:len(padding)-len(indent)]
			}
			line := boardLine{text: prefix + wrapped, boldRunes: make([]bool, len(prefix))}
			// The shared wrapper normalizes whitespace; consume matching source
			// runes so styles survive word wraps and hard-broken tokens alike.
			for _, r := range wrapped {
				if r != ' ' {
					for pos < len(source) && source[pos] != r {
						pos++
					}
				}
				strong := pos < len(bold) && bold[pos]
				line.boldRunes = append(line.boldRunes, strong)
				if r == ' ' {
					for pos < len(source) && unicode.IsSpace(source[pos]) {
						pos++
					}
				} else if pos < len(source) {
					pos++
				}
			}
			lines = append(lines, line)
		}
	}
	return lines
}

func (l boardLine) draw(screen tcell.Screen, x, y, width int, focused bool) {
	col, index := 0, 0
	graphemes := uniseg.NewGraphemes(l.text)
	for graphemes.Next() {
		runes := graphemes.Runes()
		w := runewidth.StringWidth(graphemes.Str())
		if col+w > width {
			break
		}
		base := boardStyle
		switch l.tone {
		case boardToneBlocking:
			base = theme.StyleNeedsInput
		case boardToneQuiet:
			base = theme.StyleDimmed
		}
		if l.ink != tcell.ColorDefault {
			base = base.Foreground(l.ink)
		}
		style := base.Italic(l.italic).StrikeThrough(l.strike).Bold(l.bold || (index < len(l.boldRunes) && l.boldRunes[index])).Reverse(l.selected && focused && l.card == 0)
		if l.unreadMark && runes[0] == '●' {
			style = style.Foreground(theme.ColorBoardGreen)
		}
		if l.recommended {
			style = style.Background(boardRecommendationBG(screen))
		}
		if w > 0 {
			screen.SetContent(x+col, y, runes[0], runes[1:], style)
		}
		col += w
		index += len(runes)
	}
	for _, chip := range l.chips {
		chip.pill.Draw(screen, x+chip.column, y, chip.label)
	}
}

// Approval input is literal data: Markdown markers and repeated spaces are
// meaningful tool arguments, so the ordinary board Markdown wrapper is unsafe.
func approvalBodyLines(body string, width int) []boardLine {
	var safe strings.Builder
	for _, r := range body {
		if unicode.Is(unicode.Cf, r) || (unicode.IsControl(r) && r != '\n') {
			fmt.Fprintf(&safe, "\\u%04x", r)
		} else {
			safe.WriteRune(r)
		}
	}
	var lines []boardLine
	for _, paragraph := range strings.Split(safe.String(), "\n") {
		line, col := "", 0
		g := uniseg.NewGraphemes(paragraph)
		for g.Next() {
			w := runewidth.StringWidth(g.Str())
			if col+w > max(1, width-2) && line != "" {
				lines = append(lines, boardLine{text: "  " + line})
				line, col = "", 0
			}
			line += g.Str()
			col += w
		}
		lines = append(lines, boardLine{text: "  " + line})
	}
	return lines
}

func (b *boardView) draw(screen tcell.Screen, x, y, w, h int, title string, focused bool, keys *keymap.Keymap) {
	b.rect = widget.InnerRect{X: x, Y: y, W: w, H: h}
	b.edges = b.edges[:0]
	if w < 3 || h < 3 {
		b.offset = 0
		return
	}
	widget.FillArea(screen, x, y, w, h, ' ', boardStyle)
	border := theme.StyleBorder
	if focused {
		border = theme.StyleFocusedBorder
	}
	widget.DrawBorder(screen, x, y, w, h, border)
	if b.unavailable || b.disabled {
		widget.DrawText(screen, x+2, y, w-3, title, border.Bold(true))
		msg := "board unavailable"
		if b.disabled {
			msg = BoardDisabledText
		}
		widget.DrawText(screen, x+2, y+1, w-3, msg, theme.StyleDimmed)
		return
	}
	b.drawTitle(screen, x+2, y, w-3, title, border.Bold(true))
	inner := widget.InnerRect{X: x + 1, Y: y + 1, W: w - 2, H: h - 2}
	if inner.W <= 0 || inner.H <= 0 {
		b.offset = 0
		return
	}
	// Reserve the footer before layout and scrolling, including empty boards.
	hints := []string{"←/→ tabs", "↑/↓ move", "Enter expand"}
	if focused && b.decideKey != "" {
		hints = []string{b.decideKey + " decide", "←/→ tabs", "↑/↓ move", "⏎ expand"}
	}
	startKey := b.startKey
	finishedKey := b.finishedKey
	if keys != nil {
		hints = b.hints(keys, focused)
		if binding, ok := keys.BindingFor(keymap.CtxHeraBoard, keymap.ActBoardStart); ok {
			startKey = binding.String()
		}
		if binding, ok := keys.BindingFor(keymap.CtxHeraBoard, keymap.ActBoardShowFinished); ok {
			finishedKey = binding.String()
		}
	} else if focused && b.deferredKey != "" && !b.isTasksTab() {
		hints = append([]string{b.deferredKey + " deferred"}, hints...)
	}
	if focused && startKey != "" && todoCanStart(b.selected()) {
		hints = append([]string{startKey + " Start it"}, hints...)
	}
	if item := b.selected(); keys != nil && focused && item != nil && item.ResidentApproval {
		if item.ApprovalState != "" && item.ApprovalState != db.ApprovalPending {
			hints = []string{approvalStatusLine(item), "⏎ expand", "PgUp/PgDn scroll"}
		} else {
			reply, _ := keys.BindingFor(keymap.CtxHeraBoard, keymap.ActBoardReply)
			dismiss, _ := keys.BindingFor(keymap.CtxHeraBoard, keymap.ActBoardDismiss)
			hints = []string{reply.String() + " approve once", dismiss.String() + " deny", "⏎ expand", "PgUp/PgDn scroll"}
		}
	}
	if b.showPaletteContext {
		hints = append(hints, "Palette: Decide")
	}
	if focused && finishedKey != "" {
		if hint := b.finishedHint(finishedKey); uniseg.StringWidth(hint) <= inner.W {
			hints = append([]string{hint}, hints...)
		}
	}
	if focused && b.pickHint != "" && uniseg.StringWidth(b.pickHint) <= inner.W {
		hints = append([]string{b.pickHint}, hints...)
	}
	drawBoardHints(screen, inner.X, inner.Y+inner.H-1, inner.W, hints)
	inner.H--
	if inner.H == 0 {
		b.offset = 0
		return
	}
	if inner.W >= 34 {
		inner.X++
		inner.W -= 2
	}
	b.drawTabs(screen, inner.X, inner.Y, inner.W)
	inner.Y++
	inner.H--
	if inner.H <= 0 {
		b.offset = 0
		return
	}

	cards := inner.W >= 32 && inner.H >= 4
	var lines []boardLine
	selectedStart := 0
	if len(b.items) == 0 {
		message := "No open board items"
		if b.isTasksTab() {
			message = "No open tasks"
			if b.showFinished {
				message = "No tasks"
			}
		}
		lines = append(lines, boardLine{text: message, ink: theme.ColorBoardMuted})
	}
	group := ""
	for n, item := range b.items {
		selected := n == b.cursor
		if item.Task != nil {
			if next := taskGroup(item); next != group {
				group = next
				lines = append(lines, boardLine{text: group, bold: true, ink: theme.ColorBoardMuted})
				if selected && b.followCursor && b.offset >= len(lines) {
					b.offset = len(lines) - 1
				}
			}
		}
		start := len(lines)
		if selected {
			selectedStart = start
		}
		if item.Task != nil {
			marker := "▸"
			expanded := b.expandedID == item.ID
			if expanded {
				marker = "▾"
			}
			lines = append(lines, taskRowLines(item, marker, inner.W, selected, expanded)...)
			continue
		}
		if !cards {
			lines = append(lines, b.compactLines(item, inner.W, selected)...)
			continue
		}
		lines = append(lines, boardLine{}, boardLine{card: cardTop, active: selected})
		for _, line := range b.cardLines(item, inner.W-4) {
			line.card, line.active = cardBody, selected
			lines = append(lines, line)
		}
		lines = append(lines, boardLine{card: cardBottom, active: selected})
	}
	if b.showFinished && !b.isTasksTab() {
		for _, item := range b.sourceItems() {
			if !item.Resolved || boardTabKinds[b.tab] != item.Kind {
				continue
			}
			if cards {
				line := b.resolvedLine(item, inner.W-4)
				line.card = cardBody
				lines = append(lines, boardLine{}, boardLine{card: cardTop}, line, boardLine{card: cardBottom})
			} else {
				lines = append(lines, b.resolvedLine(item, inner.W))
			}
		}
	}
	if b.followCursor {
		if selectedStart < b.offset {
			b.offset = selectedStart
		}
		// Keep enough room below a newly selected card's top to read its title.
		lead := 0
		if cards {
			lead = min(3, inner.H-1)
		}
		if selectedStart+lead >= b.offset+inner.H {
			b.offset = selectedStart + lead - inner.H + 1
		}
		b.followCursor = false
	}
	b.offset = max(0, min(b.offset, max(0, len(lines)-inner.H)))
	b.drawRows(screen, inner, lines, focused)
}

func (b *boardView) compactLines(i *db.HeraBoardItem, width int, selected bool) []boardLine {
	var lines []boardLine
	expanded := b.expandedID == i.ID
	marker := "▸"
	if expanded {
		marker = "▾"
	}
	unread := ""
	if !i.Read {
		unread = " •"
		if width == 1 {
			unread = "•"
		}
	}
	prefix := boardText(fmt.Sprintf("%s [%s] #%d ", marker, boardKindLabel(i), i.ID))
	subject := boardText(i.Subject)
	tone := boardTone(i)
	if expanded {
		// Leave room for a wide subject rune even in very narrow panels.
		prefix = runewidth.Truncate(prefix, max(0, width-runewidth.StringWidth(unread)-2), "")
		indent := strings.Repeat(" ", runewidth.StringWidth(prefix))
		markerOnly := unread != "" && width-runewidth.StringWidth(unread) < 2
		wrapWidth := max(1, width-len(indent)-runewidth.StringWidth(unread))
		if markerOnly {
			lines = append(lines, boardLine{text: unread, bold: true, selected: selected, tone: tone})
			wrapWidth = width
		}
		for n, wrapped := range widget.WrapPreservingLines(subject, wrapWidth) {
			header := indent + wrapped
			if n == 0 && !markerOnly {
				header = prefix + wrapped + unread
			}
			lines = append(lines, boardLine{text: header, bold: true, selected: selected && n == 0 && !markerOnly, tone: tone})
		}
		if i.ResidentApproval {
			lines = append(lines, approvalBodyLines(i.Body, width)...)
		} else {
			lines = append(lines, b.bodyLines(i, width)...)
			lines = append(lines, boardMetaLines(i, width)...)
		}
	} else {
		header := runewidth.Truncate(prefix+subject, max(0, width-runewidth.StringWidth(unread)), "…") + unread
		if width <= runewidth.StringWidth(unread) {
			header = unread
		}
		lines = append(lines, boardLine{text: header, bold: true, selected: selected, tone: tone})
	}
	return lines
}

func todoCanStart(item *db.HeraBoardItem) bool {
	return item != nil && item.Kind == "todo" && !item.Resolved && item.StartedAt == nil
}

func (b *boardView) scroll(delta int) {
	b.offset += delta
	b.followCursor = false
}

func (b *boardView) handleMouse(action tview.MouseAction, event *tcell.EventMouse) bool {
	x, y := event.Position()
	if x < b.rect.X || x >= b.rect.X+b.rect.W || y < b.rect.Y || y >= b.rect.Y+b.rect.H {
		return false
	}
	switch action {
	case tview.MouseScrollDown:
		b.scroll(3)
	case tview.MouseScrollUp:
		b.scroll(-3)
	default:
		return false
	}
	// Draw clamps against freshly wrapped content. Explicit scrolling must not
	// snap back to a header merely because cursor follow was pending.
	return true
}

func (p *HeraPage) handleBoardKey(event *tcell.EventKey, setFocus func(tview.Primitive)) {
	act, _ := p.keys().Resolve(keymap.CtxHeraBoard, event)
	if index := keymap.BoardOptionIndex(act); index >= 0 {
		answer := p.OnBoardAnswer
		if p.IsRemote() {
			answer = nil
		}
		p.board.pickDecisionOption(index, answer)
		return
	}
	if !p.board.actionAvailable(act) {
		uxlog.Log("[board] action skipped orch=%d tab=%s action=%s", p.boardOrchID, boardTabKinds[p.board.tab], act)
		return
	}
	switch {
	case act == keymap.ActBoardShowFinished:
		p.board.toggleFinished()
		uxlog.Log("[board] finished visibility orch=%d show=%v rows=%d", p.boardOrchID, p.board.showFinished, len(p.board.items))
	case act == keymap.ActBoardShowDeferred:
		p.board.toggleDeferred()
		uxlog.Log("[board] deferred visibility orch=%d show=%v count=%d", p.boardOrchID, p.board.showDeferred, p.board.deferredCount())
	case act == keymap.ActBoardTabPrev:
		p.changeBoardTab(p.board.tab - 1)
	case act == keymap.ActBoardTabNext:
		p.changeBoardTab(p.board.tab + 1)
	case act == keymap.ActBoardDecide:
		if p.IsRemote() {
			return
		}
		var role, focus int64
		if o := p.rail.model.OrchByID(p.boardOrchID); o != nil {
			if c := o.CoordRole(); c != nil {
				role = c.RoleID
			}
		}
		if i := p.board.selected(); i != nil {
			role = i.RoleID
			if !i.Resolved || i.Kind == db.HeraBoardKindTask {
				focus = i.ID
			}
		}
		uxlog.Log("[board] open attempt role=%d focus=%d", role, focus)
		if p.OnBoardDecide != nil {
			p.OnBoardDecide(role, focus)
		}
	case event.Key() == tcell.KeyDown || act == keymap.ActBoardDown:
		p.board.cursor = min(len(p.board.items)-1, p.board.cursor+1)
		p.board.followCursor = true
	case event.Key() == tcell.KeyUp || act == keymap.ActBoardUp:
		p.board.cursor = max(0, p.board.cursor-1)
		p.board.followCursor = true
	case event.Key() == tcell.KeyPgDn:
		p.board.offset += max(1, p.boardHeight-4)
	case event.Key() == tcell.KeyPgUp:
		p.board.offset = max(0, p.board.offset-max(1, p.boardHeight-4))
	default:
		i := p.board.selected()
		if i == nil {
			return
		}
		switch {
		case event.Key() == tcell.KeyEnter:
			p.board.followCursor = true
			if p.board.expandedID == i.ID {
				p.board.expandedID = 0
			} else {
				p.board.expandedID = i.ID
				if i.Kind != db.HeraBoardKindTask && p.OnBoardRead != nil {
					p.OnBoardRead(i.RoleID, i.ID, i.UpdatedAt)
				}
			}
			uxlog.Log("[board] expansion orch=%d item=%d expanded=%v", p.boardOrchID, i.ID, p.board.expandedID == i.ID)
		case act == keymap.ActBoardDefer:
			if i.Kind != db.HeraBoardKindTask && !i.Resolved && p.OnBoardDefer != nil {
				p.OnBoardDefer(i, i.DeferredAt == nil)
			}
		case act == keymap.ActBoardReply:
			if i.ResidentApproval {
				p.decideBoardApproval(i, true)
			} else {
				p.replyToBoard(i)
			}
		case act == keymap.ActBoardStart:
			p.completeBoardItem(i, "start")
		case act == keymap.ActBoardDismiss:
			switch {
			case i.Kind == db.HeraBoardKindTask:
				uxlog.Log("[board] clear skipped task item=%d", i.ID)
			case i.ResidentApproval:
				p.decideBoardApproval(i, false)
			case i.Kind == "todo" || i.Kind == "action":
				p.completeBoardItem(i, "done")
			case p.OnBoardDismiss != nil:
				uxlog.Log("[board] clear role=%d item=%d kind=%s outcome=dismiss", i.RoleID, i.ID, i.Kind)
				p.OnBoardDismiss(i.RoleID, i.ID)
			default:
				uxlog.Log("[board] clear skipped item=%d kind=%s: no dismiss handler", i.ID, i.Kind)
			}
		case act == keymap.ActBoardCopy:
			p.copyBoardCommand(i)
		}
	}
}

func (p *HeraPage) decideBoardApproval(i *db.HeraBoardItem, approve bool) {
	// A decided or lapsed item never reopens the approve/deny dialog; say
	// what already happened instead.
	if i.ApprovalState != "" && i.ApprovalState != db.ApprovalPending {
		if p.OnInfo != nil {
			p.OnInfo(approvalStatusLine(i))
		}
		return
	}
	if p.board.expandedID != i.ID {
		p.board.expandedID = i.ID
		if p.OnBoardRead != nil {
			p.OnBoardRead(i.RoleID, i.ID, i.UpdatedAt)
		}
		if p.OnInfo != nil {
			p.OnInfo("Review the exact call, then reply to approve once or dismiss to deny")
		}
		return
	}
	if p.OnApprovalDecision != nil {
		uxlog.Log("[board] approval requested role=%d item=%d approve=%v", i.RoleID, i.ID, approve)
		p.OnApprovalDecision(i, approve)
	}
}

// approvalStatusLine summarizes a decided approval item from its stored
// state and resolution note (which carries the decision times).
func approvalStatusLine(i *db.HeraBoardItem) string {
	line := fmt.Sprintf("#%d %s", i.ID, i.ApprovalState)
	if i.ResolutionNote != "" {
		line += ": " + i.ResolutionNote
	}
	return line
}

func (p *HeraPage) replyToBoard(i *db.HeraBoardItem) {
	var sess agentview.TerminalAdapter
	if p.resolve != nil {
		sess = p.resolve(p.coordBound)
	}
	if sess == nil || !sess.Alive() {
		uxlog.Log("[board] reply skipped role=%d item=%d: no live coordinator", i.RoleID, i.ID)
		if p.OnInfo != nil {
			p.OnInfo("Restart the coordinator before replying")
		}
		return
	}
	data := []byte(fmt.Sprintf("\x1b[200~Re: %s (#%d)\n\n\x1b[201~", i.Subject, i.ID))
	n, err := sess.WriteInput(data, agentview.OriginUser)
	if err != nil || n != len(data) {
		uxlog.Log("[board] reply failed role=%d item=%d bytes=%d/%d: %v", i.RoleID, i.ID, n, len(data), err)
		if p.OnInfo != nil {
			p.OnInfo("Board reply paste failed; check the coordinator composer")
		}
		return
	}
	p.coordPane.ResetScroll()
	p.focus.SetRegion(FocusCoord)
	uxlog.Log("[board] reply composed role=%d item=%d", i.RoleID, i.ID)
}

const (
	boardToneBlocking = "blocking"
	boardToneQuiet    = "quiet"
)

// boardKindLabel names the item's kind, marking blocking actions and later
// (trigger-pending) work so the state is readable without expanding the row.
func boardKindLabel(i *db.HeraBoardItem) string {
	switch {
	case i.StartedAt != nil && !i.Resolved:
		if i.DeferredAt != nil {
			return "todo started · deferred"
		}
		return "todo started"
	case i.DeferredAt != nil:
		return i.Kind + " deferred"
	case i.Kind == "action" && i.Blocking:
		return "action BLOCKING"
	case (i.Kind == "action" || i.Kind == "todo") && i.TriggerPending:
		return i.Kind + " later"
	}
	return i.Kind
}

func boardTone(i *db.HeraBoardItem) string {
	switch {
	case i.DeferredAt != nil:
		return boardToneQuiet
	case i.Kind == "action" && i.Blocking:
		return boardToneBlocking
	case heramodel.BoardQuiet(i):
		return boardToneQuiet
	}
	return ""
}

// boardMetaLines renders trigger/readiness and the exact step for action and
// todo items. The command is literal data (never Markdown-parsed) so the text
// shown is the text Copy puts on the clipboard.
func boardMetaLines(i *db.HeraBoardItem, width int) []boardLine {
	if i.Kind != "action" && i.Kind != "todo" {
		return nil
	}
	var lines []boardLine
	if t := strings.TrimSpace(i.Trigger); t != "" {
		state := "ready"
		if i.TriggerPending {
			state = "later"
		}
		label := fmt.Sprintf("Trigger (%s)", state)
		if i.StartedAt != nil {
			label = "Trigger"
		}
		lines = append(lines, boardBodyLines(fmt.Sprintf("**%s:** %s", label, t), width)...)
	}
	if i.Command != "" {
		lines = append(lines, boardLine{text: "  Step:", bold: true})
		lines = append(lines, approvalBodyLines(i.Command, width)...)
	}
	return lines
}

func (p *HeraPage) info(msg string) {
	if p.OnInfo != nil {
		p.OnInfo(msg)
	}
}

// completeBoardItem requests a work action for the selected item at its
// visible revision. Pending items stay completable: Aaron
// may finish deferred work early.
func (p *HeraPage) completeBoardItem(i *db.HeraBoardItem, outcome string) {
	if outcome == "start" && (i.Kind != "todo" || i.Resolved) {
		uxlog.Log("[board] start skipped item=%d kind=%s: not an open todo", i.ID, i.Kind)
		p.info("Start it applies to open todos")
		return
	}
	if i.StartedAt != nil {
		uxlog.Log("[board] work action skipped item=%d outcome=%s: todo already started", i.ID, outcome)
		p.info("Todo already started. The coordinator will close it.")
		return
	}
	if (i.Kind != "action" && i.Kind != "todo") || i.Resolved {
		uxlog.Log("[board] complete skipped item=%d kind=%s: not an open action/todo", i.ID, i.Kind)
		p.info("Done applies to open actions and todos")
		return
	}
	if p.OnBoardComplete == nil {
		uxlog.Log("[board] complete skipped item=%d: no handler (remote)", i.ID)
		return
	}
	uxlog.Log("[board] clear role=%d item=%d kind=%s outcome=%s", i.RoleID, i.ID, i.Kind, outcome)
	p.OnBoardComplete(i, outcome)
}

func (p *HeraPage) copyBoardCommand(i *db.HeraBoardItem) {
	if i.Kind != "action" || i.Command == "" {
		uxlog.Log("[board] copy skipped item=%d kind=%s: no step", i.ID, i.Kind)
		p.info("Nothing to copy: this item has no command or step")
		return
	}
	if p.OnBoardCopy == nil {
		return
	}
	p.OnBoardCopy(i)
}
