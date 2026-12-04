package tui

import (
	"sync"
	"time"

	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/gdamore/tcell/v2"
)

const boardFrameInterval = time.Second / 6

// The timer only requests a frame. The repaint pump owns the sole outstanding
// UI update, and the tview loop owns the board geometry and screen writes.
type boardAnimation struct {
	mu                        sync.Mutex
	timer                     *time.Timer
	generation                uint64
	visible, blurred, stopped bool
	ready                     bool
}

func (b *boardAnimation) setVisible(visible bool, wake func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.visible != visible {
		b.visible = visible
		uxlog.Log("[board] animation visible=%v", visible)
	}
	b.schedule(wake)
}

func (b *boardAnimation) setFocused(focused bool, wake func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.blurred = !focused
	b.schedule(wake)
}

func (b *boardAnimation) schedule(wake func()) {
	if b.stopped || b.blurred || !b.visible {
		b.cancel()
		return
	}
	if b.timer != nil {
		return
	}
	generation := b.generation
	b.timer = time.AfterFunc(boardFrameInterval, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if generation == b.generation {
			// Leave timer set until the UI consumes the frame. At most one frame
			// can be outstanding even if the event loop is busy.
			b.ready = true
			wake()
		}
	})
}

func (b *boardAnimation) cancel() {
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
		b.generation++
		b.ready = false
	}
}

func (b *boardAnimation) stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopped = true
	b.cancel()
}

// frame runs on the UI loop. Checking generation state through the scheduled
// timer also suppresses the last queued wake if the board went away meanwhile.
func (b *boardAnimation) frame(paint, wake func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.ready {
		return
	}
	b.cancel()
	paint()
	b.schedule(wake)
}

func (a *App) boardVisible() bool {
	front, _ := a.pages.GetFrontPage()
	switch front {
	case "hera":
		return a.heraPage.BoardCanAnimate()
	case "agent":
		return a.taskBoard.open && a.taskBoard.panel.CanAnimate()
	case "tasks-rail":
		return a.tasksRailPage.Bound && a.tasksRailPage.ContentVisible() &&
			a.taskBoard.open && a.taskBoard.panel.CanAnimate()
	default:
		return false
	}
}

func (a *App) paintBoardFrame(screen tcell.Screen) {
	board, checklist := a.boardVisible(), a.checklistCanAnimate()
	if !board && !checklist {
		return
	}
	w, h := screen.Size()
	if w != a.lastScreenW || h != a.lastScreenH {
		return // The resize draw will establish new perimeter coordinates.
	}
	front, _ := a.pages.GetFrontPage()
	var drawn bool
	if board {
		if front == "hera" {
			drawn = a.heraPage.AnimateBoard(screen)
		} else {
			drawn = a.taskBoard.panel.Animate(screen)
		}
	}
	if checklist && a.checklist.panel.animate(screen) {
		drawn = true
	}
	if drawn {
		screen.Show()
	}
}

func (a *App) checklistCanAnimate() bool {
	c := &a.checklist
	return a.taskPanelsInFront() && c.open && c.enabled.Load() && len(c.panel.pulse) > 0
}
