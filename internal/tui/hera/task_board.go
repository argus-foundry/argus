package hera

import (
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
	OnStart     func(*db.HeraBoardItem)
	OnDecide    func()
	OnAnswer    func(*db.HeraBoardItem, db.HeraBoardOption)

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
	b.tabSelected = false
}

func (b *TaskBoard) Selected() *db.HeraBoardItem { return b.view.selected() }

func (b *TaskBoard) Draw(screen tcell.Screen) {
	x, y, width, height := b.GetRect()
	b.view.icons = b.Icons
	b.view.showPaletteContext = b.ShowPaletteContext
	b.view.startKey, b.view.finishedKey, b.view.deferredKey, b.view.decideKey = "", "", "", ""
	keys := b.keys()
	b.view.pickHint = b.view.decisionPickHint(keys, b.Focused && b.OnAnswer != nil)
	if binding, ok := keys.BindingFor(keymap.CtxHeraBoard, keymap.ActBoardStart); ok && b.OnStart != nil {
		b.view.startKey = binding.String()
	}
	if binding, ok := keys.BindingFor(keymap.CtxHeraBoard, keymap.ActBoardShowFinished); ok {
		b.view.finishedKey = binding.String()
	}
	if binding, ok := keys.BindingFor(keymap.CtxHeraBoard, keymap.ActBoardShowDeferred); ok {
		b.view.deferredKey = binding.String()
	}
	if binding, ok := keys.BindingFor(keymap.CtxHeraBoard, keymap.ActBoardDecide); ok && b.OnDecide != nil {
		b.view.decideKey = binding.String()
	}
	b.view.draw(screen, x, y, width, height, " Board ", b.Focused, nil)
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
	case keymap.ActBoardStart:
		if item := v.selected(); b.OnStart != nil && todoCanStart(item) {
			b.OnStart(item)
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
	switch e.Key() {
	case tcell.KeyUp:
		v.cursor = max(0, v.cursor-1)
	case tcell.KeyDown:
		v.cursor = max(0, min(len(v.items)-1, v.cursor+1))
	case tcell.KeyPgUp:
		v.scroll(-max(1, v.rect.H-4))
		return
	case tcell.KeyPgDn:
		v.scroll(max(1, v.rect.H-4))
		return
	case tcell.KeyEnter:
		if item := v.selected(); item != nil {
			if v.expandedID == item.ID {
				v.expandedID = 0
			} else {
				v.expandedID = item.ID
			}
		}
	default:
		return
	}
	v.followCursor = true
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
