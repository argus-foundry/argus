package hera

import (
	"time"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/tui/keymap"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// TaskBoard displays the shared Hera board renderer in the task agent view.
type TaskBoard struct {
	*tview.Box
	view        *boardView
	tabSelected bool
	Focused     bool
	Icons       bool
	OnFocus     func()
	Keys        func() *keymap.Keymap
	OnDecide    func()
	OnAnswer    func(*db.HeraBoardItem, db.HeraBoardOption)
	OnRead      func(roleID, itemID int64, updatedAt time.Time)
	OnDismiss   func(roleID, itemID int64)
	OnDefer     func(*db.HeraBoardItem, bool)
	OnComplete  func(*db.HeraBoardItem, string) // outcome "start" or "done"
	OnSendBack  func(*db.HeraBoardItem)
	OnCopy      func(*db.HeraBoardItem)
	OnReply     func(*db.HeraBoardItem)
	OnInfo      func(string)

	ShowPaletteContext bool
}

func NewTaskBoard() *TaskBoard {
	b := &TaskBoard{Box: tview.NewBox()}
	b.Reset()
	return b
}

func (b *TaskBoard) SetItems(items []*db.HeraBoardItem) {
	var selected int64
	if item := b.view.selected(); item != nil {
		selected = item.ID
	}
	b.view.allItems = items
	if !b.tabSelected {
		b.view.tab, b.tabSelected = b.view.firstOpenTab()
	}
	b.view.filter(selected)
}

func (b *TaskBoard) SetUnavailable(unavailable bool) { b.view.unavailable = unavailable }

// SetDisabled marks the board as switched off in config; the panel says so
// instead of reporting an outage.
func (b *TaskBoard) SetDisabled(disabled bool) { b.view.disabled = disabled }

func (b *TaskBoard) Reset() {
	b.view = newBoardView()
	b.view.titleCountPill = true
	b.view.taskView = true
	b.tabSelected = false
}

func (b *TaskBoard) Selected() *db.HeraBoardItem { return b.view.selected() }

func (b *TaskBoard) Draw(screen tcell.Screen) {
	x, y, width, height := b.GetRect()
	keys := b.syncView()
	b.view.draw(screen, x, y, width, height, " Board ", b.Focused, keys)
}

// syncView copies the host's current options into the shared view.
func (b *TaskBoard) syncView() *keymap.Keymap {
	keys := b.keys()
	v := b.view
	v.icons = b.Icons
	v.showPaletteContext = b.ShowPaletteContext
	v.canDecide = b.OnDecide != nil
	v.canStart = b.OnComplete != nil
	focus, _ := keys.BindingFor(keymap.CtxAgent, keymap.ActAgentPaneRight)
	v.focusKey = arrowLabel(focus.String())
	v.pickHint = v.decisionPickHint(keys, b.Focused && b.OnAnswer != nil)
	return keys
}

// Hints lists the focused board's keys for the status bar.
func (b *TaskBoard) Hints() []string {
	keys := b.syncView()
	return b.view.footerHints(keys, true)
}

func (b *TaskBoard) CanAnimate() bool { return len(b.view.edges) > 0 }

func (b *TaskBoard) Animate(screen tcell.Screen) bool { return b.view.animateBorder(screen) }

func (b *TaskBoard) keys() *keymap.Keymap {
	if b.Keys != nil {
		return b.Keys()
	}
	return keymap.DefaultKeymap()
}

func (b *TaskBoard) HandleKey(e *tcell.EventKey) {
	v := b.view
	action, _ := b.keys().Resolve(keymap.CtxHeraBoard, e)
	if index := keymap.BoardOptionIndex(action); index >= 0 {
		v.pickDecisionOption(index, b.OnAnswer)
		return
	}
	switch action {
	case keymap.ActBoardDecide:
		if b.OnDecide != nil {
			b.OnDecide()
		}
		return
	case keymap.ActBoardShowFinished:
		v.toggleFinished()
		uxlog.Log("[board] task board finished visibility show=%v rows=%d", v.showFinished, len(v.items))
		return
	case keymap.ActBoardShowDeferred:
		if v.actionAvailable(action) {
			v.toggleDeferred()
			uxlog.Log("[board] task board deferred visibility show=%v count=%d", v.showDeferred, v.deferredCount())
		}
		return
	case keymap.ActBoardTabPrev, keymap.ActBoardTabNext:
		step := 1
		if action == keymap.ActBoardTabPrev {
			step = -1
		}
		if v.changeTab(v.tab + step) {
			b.tabSelected = true
			uxlog.Log("[board] task board tab kind=%s count=%d", boardTabKinds[v.tab], len(v.items))
		}
		return
	}
	switch {
	case e.Key() == tcell.KeyUp || action == keymap.ActBoardUp:
		v.cursor = max(0, v.cursor-1)
		v.followCursor = true
	case e.Key() == tcell.KeyDown || action == keymap.ActBoardDown:
		v.cursor = max(0, min(len(v.items)-1, v.cursor+1))
		v.followCursor = true
	case e.Key() == tcell.KeyPgUp:
		v.scroll(-max(1, v.rect.H-4))
	case e.Key() == tcell.KeyPgDn:
		v.scroll(max(1, v.rect.H-4))
	default:
		item := v.selected()
		if item == nil || !v.actionAvailable(action) {
			return
		}
		v.itemKey(action, e.Key(), item, boardOps{
			read:     b.OnRead,
			dismiss:  b.OnDismiss,
			deferred: b.OnDefer,
			complete: b.OnComplete,
			sendBack: b.OnSendBack,
			copy:     b.OnCopy,
			reply:    b.OnReply,
			info:     b.OnInfo,
		})
	}
}

func (b *TaskBoard) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return b.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, _ func(tview.Primitive)) (bool, tview.Primitive) {
		if !b.InRect(event.Position()) {
			return false, nil
		}
		if (action == tview.MouseLeftDown || action == tview.MouseLeftClick) && b.OnFocus != nil {
			b.OnFocus()
			return true, nil
		}
		return b.view.handleMouse(action, event), nil
	})
}
