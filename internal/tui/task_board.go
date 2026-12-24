package tui

import (
	"errors"
	"strings"

	"github.com/argus-foundry/argus/internal/board"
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
	panel    *hera.TaskBoard
	right    *tview.Flex
	owner    taskBoardSnapshot
	enabled  bool
	icons    bool
	open     bool
	gitMoved bool
	width    int
}

type taskBoardSnapshot struct {
	taskID      string
	roleID      int64
	items       []*db.HeraBoardItem
	eligible    bool
	unavailable bool
	disabled    bool
}

// taskRailMinWidth is the narrowest right rail; taskRailWindowShare is the
// share of the whole window the rail takes in the persistent Tasks layout
// while the board shows.
const (
	taskRailMinWidth    = 38
	taskRailWindowShare = 25
)

// wantsRail is the whole visibility rule: the Tasks board setting is on and
// the task can own a board. There is no per-task or per-layout preference.
func (b *taskBoardState) wantsRail() bool {
	return b.enabled && b.owner.eligible
}

func (a *App) initTaskBoard() {
	a.initTaskChecklist()
	b := &a.taskBoard
	b.panel = hera.NewTaskBoard()
	b.right = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(a.filePanel, 0, 1, false).
		AddItem(a.checklist.panel, 0, 0, false).
		AddItem(b.panel, 0, 0, false)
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
	// Board ownership is stored locally by Argus.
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
	result.items, err = a.readBoardItems(binding.RoleID)
	if errors.Is(err, board.ErrBoardDisabled) {
		// Deliberately off: the panel says so; this is not an outage.
		result.disabled = true
		return result, nil
	}
	result.unavailable = err != nil
	return result, err
}

func (a *App) resetTaskBoard(id string) {
	b := &a.taskBoard
	b.owner = taskBoardSnapshot{taskID: id}
	b.panel.Reset()
	b.panel.OnDecide = nil
	// Prime eligibility synchronously so the rail opens at its final width
	// with the task instead of resizing the terminal on the next tick. This
	// only reads; it never creates board storage.
	if id != "" {
		if snapshot, err := a.readTaskBoard(id); err == nil {
			a.applyTaskBoard(snapshot)
		}
	}
}

func (a *App) applyTaskBoard(board taskBoardSnapshot) {
	b := &a.taskBoard
	if board.taskID != b.owner.taskID {
		return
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
	b.panel.SetUnavailable(board.unavailable)
	b.panel.SetDisabled(board.disabled)
}

// applyTaskBoardLayout runs before Flex arranges its children. Terminal size
// changes flow through the normal pane resize, including on narrow windows.
func (a *App) applyTaskBoardLayout(_ tcell.Screen, x, y, w, h int) (int, int, int, int) {
	b := &a.taskBoard
	c := &a.checklist
	open := b.wantsRail() && w >= 76 && h >= 7
	checklistOpen := a.checklistFits(open, w, h)
	gitMoved := (open || checklistOpen) && !a.agentZen
	if b.gitMoved != gitMoved {
		if gitMoved {
			a.agentLeftCol.RemoveItem(a.gitPanel)
			b.right.Clear().AddItem(a.gitPanel, 0, 1, false).
				AddItem(a.filePanel, 0, 2, false).
				AddItem(c.panel, 0, 0, false).
				AddItem(b.panel, 0, 1, false)
		} else {
			b.right.RemoveItem(a.gitPanel)
			a.agentLeftCol.AddItem(a.gitPanel, 0, 1, false)
		}
		b.gitMoved = gitMoved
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
		width, proportion = min(60, max(taskRailMinWidth, w/2)), 0
		if a.agentZen {
			width = min(48, width)
		}
		if open && a.tasksRailEnabled && a.tasksRailViewing {
			_, _, windowW, _ := a.root.GetRect()
			width = max(taskRailMinWidth, windowW*taskRailWindowShare/100)
		}
		if gitMoved && a.attentionBar.DesiredHeight() == 0 && a.residentBox.DesiredHeight() == 0 {
			left = 0
		}
	}
	if open {
		board = 1
	}
	if gitMoved && open {
		// Equal halves: Git and Workspace (1:2) over checklist and board.
		top := h / 2
		gitHeight = max(top/3, 1)
		filesHeight = max(top-gitHeight, 1)
	}
	if checklistOpen {
		checklistHeight = min(c.panel.height(), checklistRoom(a.agentZen, open, h))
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
	if b.open != open || (open && b.width != width) {
		uxlog.Log("[board] task rail task=%s visible=%v zoom=%v width=%d window=%d", b.owner.taskID, open, a.agentZen, width, w)
	}
	b.open, b.width = open, width
	b.panel.Icons = b.icons
	a.gitPanel.PRIcons = b.icons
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

// wireTaskBoardItems gives the task view's board the coordinator board's
// mutations. Call after the heraPage board callbacks are set.
func (a *App) wireTaskBoardItems() {
	panel := a.taskBoard.panel
	panel.OnRead = a.heraPage.OnBoardRead
	panel.OnDismiss = a.heraPage.OnBoardDismiss
	panel.OnDefer = a.heraPage.OnBoardDefer
	panel.OnComplete = a.heraPage.OnBoardComplete
	panel.OnCopy = a.heraPage.OnBoardCopy
	panel.OnSendBack = a.heraPage.OnBoardSendBack
	panel.OnReply = a.replyFromTaskBoard
	panel.OnInfo = a.statusbar.SetInfo
}

// replyFromTaskBoard starts a reply in the task's own agent composer.
func (a *App) replyFromTaskBoard(item *db.HeraBoardItem) {
	sess := a.agentPane.Session()
	if sess == nil || !sess.Alive() {
		uxlog.Log("[board] reply skipped role=%d item=%d: no live session", item.RoleID, item.ID)
		a.statusbar.SetInfo("Restart the agent before replying")
		return
	}
	if err := hera.WriteBoardReply(sess, item); err != nil {
		uxlog.Log("[board] reply failed role=%d item=%d: %v", item.RoleID, item.ID, err)
		a.statusbar.SetInfo("Board reply paste failed; check the agent composer")
		return
	}
	a.agentPane.ResetScroll()
	a.leaveTaskBoardFocus(focusTerminal)
	uxlog.Log("[board] reply composed role=%d item=%d", item.RoleID, item.ID)
}

// taskBoardStatusHints replaces the status bar's task-list hints while the
// task board has the keyboard.
func (a *App) taskBoardStatusHints() []widget.ResidentHint {
	if a.mode != modeAgent || a.agentFocus != focusBoard || !a.taskBoard.open {
		return nil
	}
	var hints []widget.ResidentHint
	for _, hint := range a.taskBoard.panel.Hints() {
		key, label, _ := strings.Cut(hint, " ")
		hints = append(hints, widget.ResidentHint{Key: key, Label: label})
	}
	return hints
}

// reapplyTaskBoard shows a freshly published board snapshot without waiting
// for the next tick.
func (a *App) reapplyTaskBoard() {
	id := a.taskBoard.owner.taskID
	if id == "" {
		return
	}
	snapshot, err := a.readTaskBoard(id)
	if err != nil && !snapshot.unavailable {
		uxlog.Log("[board] task snapshot failed task=%s: %v", id, err)
		return
	}
	a.applyTaskBoard(snapshot)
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
	if !a.taskBoard.owner.eligible || a.taskBoard.owner.roleID == 0 {
		return nil
	}
	decide := keymap.ActAgentDecide
	label := ""
	if binding, ok := km.BindingFor(keymap.CtxAgent, decide); ok {
		label = binding.String()
	}
	return []paletteRow{{Label: km.ActionLabel(decide), Key: label, invoke: a.openTaskBoardDecide}}
}

// Keep this predicate in sync with the ordinary task eligibility check in
// readTaskBoard for the task creation path, where the ID may be empty.
func initialTaskBoardID(task *model.Task) string {
	if task.Archived || task.Kind != "" {
		return ""
	}
	return task.ID
}
