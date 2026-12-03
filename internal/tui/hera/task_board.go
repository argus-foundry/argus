package hera

import (
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/tui/keymap"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// TaskBoard displays the shared Hera board renderer in the task agent view.
type TaskBoard struct {
	*tview.Box
	view           *boardView
	Focused        bool
	Icons          bool
	ContextPercent int
	OnFocus        func()
	Keys           func() *keymap.Keymap
	OnStart        func(*db.HeraBoardItem)
	OnDecide       func()
}

func NewTaskBoard() *TaskBoard {
	return &TaskBoard{Box: tview.NewBox(), view: newBoardView()}
}

func (b *TaskBoard) SetItems(items []*db.HeraBoardItem) {
	var selected int64
	if item := b.view.selected(); item != nil {
		selected = item.ID
	}
	b.view.allItems = items
	b.view.filter(selected)
}

func (b *TaskBoard) Reset() { b.view = newBoardView() }

func (b *TaskBoard) Selected() *db.HeraBoardItem { return b.view.selected() }

func (b *TaskBoard) Draw(screen tcell.Screen) {
	x, y, width, height := b.GetRect()
	b.view.icons = b.Icons
	b.view.contextPct = b.ContextPercent
	b.view.startKey = ""
	b.view.decideKey = ""
	if b.Keys != nil {
		keys := b.Keys()
		if binding, ok := keys.BindingFor(keymap.CtxHeraBoard, keymap.ActBoardStart); ok && b.OnStart != nil {
			b.view.startKey = binding.String()
		}
		if binding, ok := keys.BindingFor(keymap.CtxHeraBoard, keymap.ActBoardDecide); ok && b.OnDecide != nil {
			b.view.decideKey = binding.String()
		}
	}
	b.view.draw(screen, x, y, width, height, " Board ", b.Focused, nil)
}

func (b *TaskBoard) CanAnimate() bool { return len(b.view.edges) > 0 }

func (b *TaskBoard) Animate(screen tcell.Screen) bool { return b.view.animateBorder(screen) }

func (b *TaskBoard) HandleKey(e *tcell.EventKey) {
	v := b.view
	if b.Keys != nil {
		action, _ := b.Keys().Resolve(keymap.CtxHeraBoard, e)
		switch action {
		case keymap.ActBoardDecide:
			if b.OnDecide != nil {
				b.OnDecide()
				return
			}
		case keymap.ActBoardStart:
			if b.OnStart != nil {
				if item := v.selected(); todoCanStart(item) {
					b.OnStart(item)
				}
				return
			}
		}
	}
	switch e.Key() {
	case tcell.KeyLeft, tcell.KeyRight:
		step := 1
		if e.Key() == tcell.KeyLeft {
			step = -1
		}
		v.tab = max(0, min(4, v.tab+step))
		v.filter(0)
		v.offset = 0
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
