package tui

import (
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/transcriptstate"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/rivo/tview"
)

type taskChecklist struct {
	panel    *checklistPanel
	enabled  atomic.Bool
	open     bool
	taskID   string
	unfolded map[string]bool

	// Owned by the tick loop. The UI receives a copy of the steps.
	readID string
	tail   transcriptstate.Checklist
}

const (
	checklistGitHeight   = 6
	checklistFilesHeight = 3
	checklistBoardMin    = 7
)

func (a *App) initTaskChecklist() {
	c := &a.checklist
	c.unfolded = make(map[string]bool)
	c.panel = &checklistPanel{Box: tview.NewBox(), now: time.Now}
	c.panel.onFocus = func() {
		if a.tasksRailEnabled && a.tasksRailViewing {
			a.enterTasksRailTerminal()
		} else {
			a.tapp.SetFocus(a.agentPane)
		}
		a.focusTaskChecklist()
	}
}

func (a *App) setAgentChecklist(enabled bool) {
	_, local := a.db.(*db.DB)
	a.checklist.enabled.Store(enabled && local)
	if !enabled {
		a.checklist.panel.steps = nil
	}
}

func (a *App) resetTaskChecklist(id string) {
	c := &a.checklist
	c.taskID = id
	c.panel.steps = nil
	c.panel.openDone = c.unfolded[id]
	c.panel.phase = 0
}

func (a *App) readTaskChecklist(id string) []transcriptstate.Step {
	c := &a.checklist
	if !c.enabled.Load() {
		id = ""
	}
	if id != c.readID {
		c.readID, c.tail = id, transcriptstate.Checklist{}
	}
	if id == "" {
		return nil
	}
	task, err := a.db.Get(id)
	if errors.Is(err, db.ErrTaskNotFound) {
		return nil
	}
	if err == nil && task.Worktree != "" {
		err = agent.ReadChecklist(task, a.db.Config(), &c.tail)
	}
	if err != nil {
		uxlog.Log("[checklist] transcript read failed task=%s: %v", id, err)
		return nil
	}
	return slices.Clone(c.tail.Steps)
}

func (a *App) applyTaskChecklist(id string, steps []transcriptstate.Step) {
	c := &a.checklist
	if id != c.taskID || !c.enabled.Load() {
		return
	}
	if !slices.Equal(c.panel.steps, steps) {
		uxlog.Log("[checklist] transcript snapshot task=%s steps=%d", id, len(steps))
		c.panel.steps = steps
	}
}

func checklistBlocker(items []*db.HeraBoardItem) string {
	for _, item := range items {
		if item.Resolved || item.DeferredAt != nil || item.TriggerPending || item.SentBack != nil {
			continue
		}
		switch {
		case item.Kind == "decision":
			return fmt.Sprintf("Decision #%d", item.ID)
		case item.Kind == "action" && item.Blocking:
			return fmt.Sprintf("Action #%d", item.ID)
		}
	}
	return ""
}

func (a *App) focusTaskChecklist() {
	if a.checklist.open {
		a.agentFocus = focusChecklist
		a.updateFocusIndicators()
	}
}

func (a *App) toggleChecklistDone() {
	c := &a.checklist
	if done, _, _ := c.panel.counts(); done > 0 {
		c.panel.openDone = !c.panel.openDone
		c.unfolded[c.taskID] = c.panel.openDone
	}
}

func (a *App) taskPanelsInFront() bool {
	front, _ := a.pages.GetFrontPage()
	return front == "agent" || (front == "tasks-rail" && a.tasksRailPage.Bound && a.tasksRailPage.ContentVisible())
}

func (a *App) checklistFits(boardOpen bool, width, height int) bool {
	c := &a.checklist
	rail := boardOpen || !a.agentZen
	return c.enabled.Load() && len(c.panel.steps) > 0 && rail && width >= 76 &&
		checklistRoom(a.agentZen, boardOpen, height) >= 5
}

// checklistRoom is the height the checklist may take in the right rail. In the
// split layout with a board, the checklist shares the bottom half with it and
// the board keeps its minimum; without a board it sits under Git and Workspace.
func checklistRoom(zoom, boardOpen bool, height int) int {
	switch {
	case zoom && boardOpen:
		return height - checklistBoardMin
	case zoom:
		return height
	case boardOpen:
		return height - height/2 - checklistBoardMin
	default:
		return height - checklistGitHeight - checklistFilesHeight
	}
}

func (a *App) checklistChip() (string, bool) {
	c := &a.checklist
	if !c.enabled.Load() || !a.taskPanelsInFront() {
		return "", false
	}
	// Flex defers the focused page's draw until after the status bar.
	// Evaluate the current preference even if layout has yet to apply it.
	_, _, w, h := a.agentPanels.GetRect()
	if a.checklistFits(a.taskBoard.wantsRail(), w, h) {
		return "", false
	}
	_, current, _ := c.panel.counts()
	if current < 0 {
		return "", false
	}
	return fmt.Sprintf("▸ %d/%d %s", current+1, len(c.panel.steps), c.panel.steps[current].Title), a.taskBoard.icons
}
