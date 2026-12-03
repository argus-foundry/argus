package tui

import (
	"errors"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/tui/hera"
	"github.com/argus-foundry/argus/internal/tui/keymap"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type taskBoardState struct {
	panel       *hera.TaskBoard
	right       *tview.Flex
	owner       taskBoardSnapshot
	override    map[string]bool
	enabled     bool
	display     string
	icons       bool
	open        bool
	gitMoved    bool
	entered     bool
	defaultOpen bool
}

type taskBoardSnapshot struct {
	taskID   string
	roleID   int64
	items    []*db.HeraBoardItem
	eligible bool
}

func taskBoardDisplayIndex(value string) int {
	switch value {
	case "on-demand":
		return 0
	case "all":
		return 2
	default:
		return 1
	}
}

var taskBoardDisplayLabels = [...]string{"On demand", "Expanded view", "Expanded and focus views"}

func (b *taskBoardState) wantsRail(zoom bool) bool {
	if !b.enabled || !b.owner.eligible {
		return false
	}
	if value, ok := b.override[b.owner.taskID]; ok {
		return value
	}
	mode := taskBoardDisplayIndex(b.display)
	return (b.defaultOpen || (!b.entered && b.owner.roleID != 0)) && (mode == 2 || (mode == 1 && !zoom))
}

func (a *App) initTaskBoard() {
	a.initTaskChecklist()
	b := &a.taskBoard
	b.panel = hera.NewTaskBoard()
	b.right = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(a.filePanel, 0, 1, false).
		AddItem(a.checklist.panel, 0, 0, false).
		AddItem(b.panel, 0, 0, false)
	b.override = make(map[string]bool)
	b.panel.OnFocus = func() {
		if a.tasksRailEnabled && a.tasksRailViewing {
			a.enterTasksRailTerminal()
		}
		a.focusTaskBoard()
	}
	a.agentPane.AllowPaste = func() bool { return a.agentFocus != focusBoard && a.agentFocus != focusChecklist }
}

func (a *App) readTaskBoard(id string) (taskBoardSnapshot, error) {
	result := taskBoardSnapshot{taskID: id}
	d, ok := a.db.(*db.DB)
	if !ok || id == "" {
		return result, nil
	}
	binding, err := d.HeraTaskBoard(id)
	if errors.Is(err, db.ErrHeraNotFound) {
		task, findErr := d.Get(id)
		if errors.Is(findErr, db.ErrTaskNotFound) {
			return result, nil
		}
		if findErr != nil {
			return result, findErr
		}
		if !task.Archived && task.Kind == "" {
			_, err = d.HeraLiveBindingByTask(id)
			result.eligible = errors.Is(err, db.ErrHeraNotFound)
			if !result.eligible && err != nil && !errors.Is(err, db.ErrHeraAmbiguous) {
				return result, err
			}
		}
		return result, nil
	}
	if err != nil {
		return result, err
	}
	result.roleID, result.eligible = binding.RoleID, true
	result.items, err = d.ListHeraBoardItemsForTUI(binding.RoleID)
	return result, err
}

func (a *App) resetTaskBoard(id string) {
	b := &a.taskBoard
	b.owner = taskBoardSnapshot{taskID: id}
	b.entered, b.defaultOpen = false, false
	b.panel.Reset()
	b.panel.OnDecide = nil
}

func (a *App) applyTaskBoard(board taskBoardSnapshot) {
	b := &a.taskBoard
	if board.taskID != b.owner.taskID {
		return
	}
	if !b.entered {
		b.entered, b.defaultOpen = true, board.roleID != 0
	}
	if b.owner.roleID != board.roleID || len(b.owner.items) != len(board.items) {
		uxlog.Log("[board] task snapshot task=%s role=%d items=%d", board.taskID, board.roleID, len(board.items))
	}
	if b.owner.roleID != board.roleID {
		b.panel.OnDecide = nil
		if board.roleID != 0 {
			b.panel.OnDecide = a.openTaskBoardDecide
		}
	}
	b.owner = board
	b.panel.SetItems(board.items)
}

func taskBoardAttention(items []*db.HeraBoardItem) int {
	count := 0
	for _, item := range items {
		if !item.Resolved && item.DeferredAt == nil &&
			(item.Kind == "decision" || item.Kind == "fyi" || (item.Kind == "action" && !item.TriggerPending)) {
			count++
		}
	}
	return count
}

// applyTaskBoardLayout runs before Flex arranges its children. Terminal size
// changes flow through the normal pane resize, including on narrow windows.
func (a *App) applyTaskBoardLayout(_ tcell.Screen, x, y, w, h int) (int, int, int, int) {
	b := &a.taskBoard
	c := &a.checklist
	open := b.wantsRail(a.agentZen) && w >= 76 && h >= 7
	checklistOpen := a.checklistFits(open, w, h)
	gitMoved := (open || checklistOpen) && !a.agentZen
	if b.gitMoved != gitMoved {
		if gitMoved {
			a.agentLeftCol.RemoveItem(a.gitPanel)
			b.right.Clear().AddItem(a.gitPanel, 0, 1, false).
				AddItem(a.filePanel, 0, 2, false).
				AddItem(c.panel, 0, 0, false).
				AddItem(b.panel, 0, 5, false)
		} else {
			b.right.RemoveItem(a.gitPanel)
			a.agentLeftCol.AddItem(a.gitPanel, 0, 1, false)
		}
		b.gitMoved = gitMoved
	}
	if b.open != open {
		uxlog.Log("[board] task rail task=%s visible=%v zoom=%v", b.owner.taskID, open, a.agentZen)
		b.open = open
	}
	c.open = checklistOpen
	c.panel.blocker = checklistBlocker(b.owner.items)
	c.panel.icons = b.icons
	left, file, board := 1, 1, 0
	width, proportion, checklistHeight := 0, 1, 0
	gitHeight, filesHeight := 0, 0
	if a.agentZen {
		left, file, proportion = 0, 0, 0
	}
	if open || checklistOpen {
		width, proportion = min(60, max(38, w/2)), 0
		if a.agentZen {
			width = min(48, width)
		}
		if gitMoved && a.attentionBar.DesiredHeight() == 0 && a.residentBox.DesiredHeight() == 0 {
			left = 0
		}
	}
	if open {
		board = 5
	}
	if checklistOpen {
		if gitMoved && open {
			gitHeight, filesHeight = checklistGitHeight, checklistFilesHeight
		}
		checklistHeight = min(c.panel.height(), h-checklistRailReserve(a.agentZen, open))
	} else if a.agentFocus == focusChecklist {
		a.leaveTaskBoardFocus(focusTerminal)
	}
	a.agentPanels.ResizeItem(a.agentLeftCol, 0, left)
	a.agentPanels.ResizeItem(b.right, width, proportion)
	if gitMoved {
		b.right.ResizeItem(a.gitPanel, gitHeight, 1)
	}
	b.right.ResizeItem(a.filePanel, filesHeight, file)
	b.right.ResizeItem(c.panel, checklistHeight, 0)
	b.right.ResizeItem(b.panel, 0, board)
	b.panel.Icons = b.icons
	a.gitPanel.PRIcons = b.icons
	b.panel.ContextPercent = 0
	if context := a.bridgeStates[b.owner.taskID].Context; context != nil && context.Percent != nil {
		b.panel.ContextPercent = int(*context.Percent)
	}
	if open {
		if state := a.tasklist.PRStateFor(b.owner.taskID); state.IsActionable() || state.IsTerminal() {
			a.gitPanel.PRLabel = state.String()
		} else {
			a.gitPanel.PRLabel = ""
		}
	} else {
		a.gitPanel.PRLabel = ""
		if a.agentFocus == focusBoard {
			a.leaveTaskBoardFocus(focusTerminal)
		}
	}
	return x, y, w, h
}

func (a *App) focusTaskBoard() {
	if !a.taskBoard.open {
		return
	}
	a.agentFocus = focusBoard
	a.updateFocusIndicators()
}

func (a *App) leaveTaskBoardFocus(next agentFocus) {
	a.agentFocus = next
	a.updateFocusIndicators()
}

func (a *App) toggleTaskBoard() {
	b := &a.taskBoard
	if !b.enabled || b.owner.taskID == "" || !b.owner.eligible {
		return
	}
	b.override[b.owner.taskID] = !b.wantsRail(a.agentZen)
}

func (a *App) openTaskBoardDecide() {
	roleID := a.taskBoard.owner.roleID
	if roleID == 0 {
		a.statusbar.SetInfo("No task board to open")
		return
	}
	var focus int64
	if item := a.taskBoard.panel.Selected(); a.agentFocus == focusBoard && item != nil {
		focus = item.ID
	}
	if launch := a.heraPage.OnBoardDecide; launch != nil {
		launch(roleID, focus)
	}
}

func (a *App) taskBoardPaletteRows(km *keymap.Keymap) []paletteRow {
	if !a.taskBoard.owner.eligible {
		return nil
	}
	toggle := keymap.ActAgentTaskBoard
	decide := keymap.ActAgentDecide
	bindingLabel := func(action keymap.Action) string {
		if binding, ok := km.BindingFor(keymap.CtxAgent, action); ok {
			return binding.String()
		}
		return ""
	}
	var rows []paletteRow
	if a.taskBoard.enabled {
		rows = append(rows, paletteRow{Label: km.ActionLabel(toggle), Key: bindingLabel(toggle), invoke: a.toggleTaskBoard})
	}
	if a.taskBoard.owner.roleID != 0 {
		rows = append(rows, paletteRow{Label: km.ActionLabel(decide), Key: bindingLabel(decide), invoke: a.openTaskBoardDecide})
	}
	return rows
}

func (a *App) boardAttentionChip() (int, bool) {
	if a.header.ActiveTab() == widget.TabHera || a.header.ActiveTab() == widget.TabResident {
		return a.heraPage.ClosedBoardAttention(), a.taskBoard.icons
	}
	if a.mode == modeAgent || (a.header.ActiveTab() == widget.TabTasks && a.tasksRailViewing) {
		return taskBoardAttention(a.taskBoard.owner.items), a.taskBoard.icons
	}
	return 0, false
}

// Keep this predicate in sync with the ordinary task eligibility check in
// readTaskBoard for the task creation path, where the ID may be empty.
func initialTaskBoardID(task *model.Task) string {
	if task.Archived || task.Kind != "" {
		return ""
	}
	return task.ID
}
