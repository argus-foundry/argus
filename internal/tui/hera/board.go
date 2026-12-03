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

type boardView struct {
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
	aurora       bool
	icons        bool
	contextPct   int
	startKey     string // task view's configured Start it binding
	rect         widget.InnerRect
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

func (b *boardView) actionAvailable(act keymap.Action) bool {
	tasks := b.tab == boardTasksTab
	switch act {
	case keymap.ActBoardDismiss, keymap.ActBoardDefer, keymap.ActBoardShowDeferred, keymap.ActBoardCopy:
		return !tasks
	case keymap.ActBoardShowFinished:
		return tasks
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
	if p.boardOrchID != o.ID {
		finished := p.board.showFinished
		p.board = newBoardView()
		p.board.showFinished = finished
		p.showBoard = p.boardAuto && c != nil && c.BoardUnread > 0
		p.boardOrchID = o.ID
		uxlog.Log("[board] selection orch=%d board=%v", o.ID, p.showBoard)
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
			if evidence.PRURL != "" && !evidence.Fresh && !(evidence.PRAvailable && evidence.PRState == "merged") {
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
		p.board.tab = 0
		counts := p.board.counts()
		for n, count := range counts {
			if count > 0 {
				p.board.tab = n
				p.boardTabs[o.ID] = n
				break
			}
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

func (p *HeraPage) boardTitle() string {
	if !p.boardAuto && !p.showBoard {
		return " Plan "
	}
	unread := 0
	for _, i := range p.board.sourceItems() {
		if heramodel.BoardAttention(i) {
			unread++
		}
	}
	if n := p.board.deferredCount(); n > 0 {
		return fmt.Sprintf(" Plan · Board (%d) · %d deferred ", unread, n)
	}
	return fmt.Sprintf(" Plan · Board (%d) ", unread)
}

func (p *HeraPage) ClosedBoardAttention() int {
	if !p.detailsMode || p.board.rect.W > 0 {
		return 0
	}
	n := 0
	for _, item := range p.board.sourceItems() {
		if !item.Resolved && item.DeferredAt == nil &&
			(item.Kind == "decision" || item.Kind == "fyi" || (item.Kind == "action" && !item.TriggerPending)) {
			n++
		}
	}
	return n
}

func (b *boardView) hint(keys *keymap.Keymap, focused bool) string {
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
		return "⌘→ open board · " + label(keymap.ActBoardToggle) + " plan"
	}
	start := fmt.Sprintf("%s/%s tabs · %s/%s move · ⏎ expand · %s reply",
		label(keymap.ActBoardTabPrev), label(keymap.ActBoardTabNext), label(keymap.ActBoardDown), label(keymap.ActBoardUp), label(keymap.ActBoardReply))
	end := fmt.Sprintf(" · %s decide · %s plan · ctrl+q back", label(keymap.ActBoardDecide), label(keymap.ActBoardToggle))
	if b.tab == boardTasksTab {
		verb := "show finished"
		if b.showFinished {
			verb = "hide finished"
		}
		return start + " · " + label(keymap.ActBoardShowFinished) + " " + verb + end
	}
	return start + fmt.Sprintf(" · %s clear · %s copy · %s defer · %s deferred",
		label(keymap.ActBoardDismiss), label(keymap.ActBoardCopy),
		label(keymap.ActBoardDefer), label(keymap.ActBoardShowDeferred)) + end
}

type boardLine struct {
	text           string
	bold, selected bool
	boldRunes      []bool
	// tone colors a header: "blocking" stands out, "quiet" dims deferred work.
	tone string
	card boardCardLine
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
		base := theme.StyleNormal
		switch l.tone {
		case boardToneBlocking:
			base = theme.StyleNeedsInput
		case boardToneQuiet:
			base = theme.StyleDimmed
		}
		style := base.Bold(l.bold || (index < len(l.boldRunes) && l.boldRunes[index])).Reverse(l.selected && focused && l.card == 0)
		if l.card == cardBody {
			style = style.Background(tcell.NewHexColor(0x232039))
		}
		if w > 0 {
			screen.SetContent(x+col, y, runes[0], runes[1:], style)
		}
		col += w
		index += len(runes)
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
	border := theme.StyleBorder
	if focused {
		border = theme.StyleFocusedBorder
	}
	inner := widget.DrawBorderedPanel(screen, x, y, w, h, title, border)
	if inner.W <= 0 || inner.H <= 0 {
		b.offset = 0
		return
	}
	// Reserve the footer before layout and scrolling, including empty boards.
	hintText := "←/→ tabs · ↑/↓ move · Enter expand · Palette: Decide"
	startKey := b.startKey
	if keys != nil {
		hintText = b.hint(keys, focused)
		if binding, ok := keys.BindingFor(keymap.CtxHeraBoard, keymap.ActBoardStart); ok {
			startKey = binding.String()
		}
	}
	if focused && startKey != "" && todoCanStart(b.selected()) {
		hintText = startKey + " Start it · " + hintText
	}
	if item := b.selected(); keys != nil && focused && item != nil && item.ResidentApproval {
		if item.ApprovalState != "" && item.ApprovalState != db.ApprovalPending {
			hintText = approvalStatusLine(item) + " · ⏎ expand · PgUp/PgDn scroll"
		} else {
			reply, _ := keys.BindingFor(keymap.CtxHeraBoard, keymap.ActBoardReply)
			dismiss, _ := keys.BindingFor(keymap.CtxHeraBoard, keymap.ActBoardDismiss)
			hintText = fmt.Sprintf("%s approve once · %s deny · ⏎ expand · PgUp/PgDn scroll", reply.String(), dismiss.String())
		}
	}
	hint := runewidth.Truncate(hintText, inner.W, "")
	tview.Print(screen, tview.Escape(hint), inner.X, inner.Y+inner.H-1, inner.W, tview.AlignLeft, theme.ColorDimmed)
	inner.H--
	if inner.H == 0 {
		b.offset = 0
		return
	}
	b.drawTabs(screen, inner.X, inner.Y, inner.W)
	inner.Y++
	inner.H--
	if b.aurora && b.contextPct > 0 && inner.W >= 24 && inner.H >= 3 {
		widget.DrawText(screen, inner.X, inner.Y, 8, "Context ", theme.StyleDimmed)
		for col := range 10 {
			r, color := '▱', theme.ColorDimmed
			if col*10 < b.contextPct {
				r, color = '▰', widget.Aurora(col*2)
			}
			screen.SetContent(inner.X+8+col, inner.Y, r, nil, theme.StyleNormal.Foreground(color))
		}
		widget.DrawText(screen, inner.X+19, inner.Y, inner.W-19, fmt.Sprintf("%d%%", b.contextPct), theme.StyleDimmed)
		inner.Y++
		inner.H--
	}
	if inner.H == 0 {
		b.offset = 0
		return
	}
	var lines []boardLine
	selectedStart := 0
	group := ""
	for n, i := range b.items {
		selected := n == b.cursor
		groupStart := -1
		if i.Task != nil {
			if next := taskGroup(i); next != group {
				group = next
				groupStart = len(lines)
				lines = append(lines, boardLine{text: group, bold: true, tone: boardToneQuiet})
			}
		}
		if selected {
			selectedStart = len(lines)
			if groupStart >= 0 && inner.H > 1 && b.followCursor && b.offset > groupStart {
				b.offset = groupStart
			}
		}
		card := i.Task == nil && b.aurora && selected && inner.W >= 16 && inner.H >= 3
		width := inner.W
		if card {
			width -= 2
			lines = append(lines, boardLine{card: cardTop})
		}
		marker := "▸"
		if b.expandedID == i.ID {
			marker = "▾"
		}
		if i.Task != nil {
			lines = append(lines, taskRowLines(i, marker, inner.W, selected, b.expandedID == i.ID)...)
			continue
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
		if b.expandedID == i.ID {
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
				lines = append(lines, boardBodyLines(boardItemBody(i), width)...)
				lines = append(lines, boardMetaLines(i, width)...)
			}
		} else {
			header := runewidth.Truncate(prefix+subject, max(0, width-runewidth.StringWidth(unread)), "…") + unread
			if width <= runewidth.StringWidth(unread) {
				header = unread
			}
			lines = append(lines, boardLine{text: header, bold: true, selected: selected, tone: tone})
		}
		if card {
			for j := selectedStart + 1; j < len(lines); j++ {
				lines[j].card = cardBody
			}
			lines = append(lines, boardLine{card: cardBottom})
		}
	}
	if len(lines) == 0 {
		b.offset = 0
		message := "No open board items"
		if b.tab == boardTasksTab {
			message = "No open tasks"
			if b.showFinished {
				message = "No tasks"
			}
		}
		widget.DrawText(screen, inner.X, inner.Y, inner.W, message, theme.StyleDimmed)
		return
	}
	if b.followCursor {
		if selectedStart < b.offset {
			b.offset = selectedStart
		}
		if selectedStart >= b.offset+inner.H {
			b.offset = selectedStart - inner.H + 1
		}
		b.followCursor = false
	}
	b.offset = max(0, min(b.offset, max(0, len(lines)-inner.H)))
	phase := int(time.Now().UnixMilli() / 160 % 30)
	for n := b.offset; n < len(lines) && n-b.offset < inner.H; n++ {
		row := inner.Y + n - b.offset
		if lines[n].card != 0 {
			lines[n].drawCard(screen, inner.X, row, inner.W, phase+n, focused)
		} else {
			lines[n].draw(screen, inner.X, row, inner.W, focused)
		}
	}
}

func todoCanStart(item *db.HeraBoardItem) bool {
	return item != nil && item.Kind == "todo" && !item.Resolved && item.StartedAt == nil
}

func (l boardLine) drawCard(screen tcell.Screen, x, y, width, phase int, focused bool) {
	left, fill, right := '│', ' ', '│'
	switch l.card {
	case cardTop:
		left, fill, right = '╭', '─', '╮'
	case cardBottom:
		left, fill, right = '╰', '─', '╯'
	}
	for col := range width {
		r := fill
		switch col {
		case 0:
			r = left
		case width - 1:
			r = right
		}
		screen.SetContent(x+col, y, r, nil, theme.StyleNormal.Foreground(widget.Aurora(phase+col)).Background(tcell.NewHexColor(0x232039)))
	}
	if l.card == cardBody {
		l.draw(screen, x+1, y, width-2, focused)
	}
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
	if !p.board.actionAvailable(act) {
		uxlog.Log("[board] action skipped orch=%d tab=%s action=%s", p.boardOrchID, boardTabKinds[p.board.tab], act)
		return
	}
	switch {
	case act == keymap.ActBoardShowFinished:
		var selected int64
		if item := p.board.selected(); item != nil {
			selected = item.ID
		}
		p.board.showFinished = !p.board.showFinished
		p.board.filter(selected)
		p.board.followCursor = true
		uxlog.Log("[board] finished visibility orch=%d show=%v rows=%d", p.boardOrchID, p.board.showFinished, len(p.board.items))
	case act == keymap.ActBoardShowDeferred:
		if p.board.allItems == nil {
			p.board.allItems = p.board.items
		}
		var selected int64
		if i := p.board.selected(); i != nil {
			selected = i.ID
		}
		p.board.showDeferred = !p.board.showDeferred
		p.board.filter(selected)
		p.board.offset = 0
		p.board.followCursor = true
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

func boardItemBody(i *db.HeraBoardItem) string {
	if i.Structured == nil {
		return i.Body
	}
	var b strings.Builder
	b.WriteString(i.Body)
	b.WriteString("\n\n**Options**\n\n")
	for _, o := range i.Structured.Options {
		fmt.Fprintf(&b, "- **%s**", o.Label)
		if o.ID == i.Structured.Recommended {
			b.WriteString(" (recommended)")
		}
		b.WriteString("\n")
		if o.Summary != "" {
			fmt.Fprintf(&b, "  - %s\n", o.Summary)
		}
		fmt.Fprintf(&b, "  - Upside: %s\n  - Downside: %s\n", o.Upside, o.Downside)
	}
	if i.Structured.Reason != "" {
		fmt.Fprintf(&b, "\n**Recommendation:** %s", i.Structured.Reason)
	}
	return b.String()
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
