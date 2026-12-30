package hera

import (
	"errors"
	"fmt"
	"time"

	"github.com/argus-foundry/argus/internal/app/agentview"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/tui/keymap"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/gdamore/tcell/v2"
)

// boardOps are a board host's item mutations. The coordinator page and the
// task view share itemKey so neither can drift from the other. A nil hook
// leaves its key inert.
type boardOps struct {
	read     func(roleID, itemID int64, updatedAt time.Time)
	dismiss  func(roleID, itemID int64)
	deferred func(*db.HeraBoardItem, bool)
	complete func(*db.HeraBoardItem, string)
	sendBack func(*db.HeraBoardItem)
	copy     func(*db.HeraBoardItem)
	reply    func(*db.HeraBoardItem)
	approve  func(*db.HeraBoardItem, bool)
	info     func(string)
}

func (o boardOps) notify(msg string) {
	if o.info != nil {
		o.info(msg)
	}
}

// itemKey applies an item action to the selected row. Callers have already
// rejected actions the current tab does not offer.
func (b *boardView) itemKey(act keymap.Action, key tcell.Key, i *db.HeraBoardItem, ops boardOps) {
	switch {
	case key == tcell.KeyEnter:
		b.followCursor = true
		if b.expandedID == i.ID {
			b.expandedID = 0
		} else {
			b.expandedID = i.ID
			if i.Kind != db.HeraBoardKindTask && ops.read != nil {
				ops.read(i.RoleID, i.ID, i.UpdatedAt)
			}
		}
		uxlog.Log("[board] expansion role=%d item=%d expanded=%v", i.RoleID, i.ID, b.expandedID == i.ID)
	case act == keymap.ActBoardDefer:
		if i.SentBack != nil {
			ops.notify("Sent back: it is waiting on the agent and cannot be deferred")
		} else if i.Kind != db.HeraBoardKindTask && !i.Resolved && ops.deferred != nil {
			ops.deferred(i, i.DeferredAt == nil)
		}
	case act == keymap.ActBoardReply:
		if i.ResidentApproval {
			b.decideApproval(i, true, ops)
		} else if ops.reply != nil {
			ops.reply(i)
		}
	case act == keymap.ActBoardSendBack:
		switch {
		case !canSendBack(i):
			ops.notify("Send back applies to open actions and unstarted todos")
		case ops.sendBack != nil:
			uxlog.Log("[board] send back prompt role=%d item=%d", i.RoleID, i.ID)
			ops.sendBack(i)
		}
	case act == keymap.ActBoardStart:
		completeBoardItem(i, "start", ops)
	case act == keymap.ActBoardDismiss:
		switch {
		case i.Kind == db.HeraBoardKindTask:
			uxlog.Log("[board] clear skipped task item=%d", i.ID)
		case i.ResidentApproval:
			b.decideApproval(i, false, ops)
		case i.Kind == "todo" || i.Kind == "action":
			completeBoardItem(i, "done", ops)
		case ops.dismiss != nil:
			uxlog.Log("[board] clear role=%d item=%d kind=%s outcome=dismiss", i.RoleID, i.ID, i.Kind)
			ops.dismiss(i.RoleID, i.ID)
		default:
			uxlog.Log("[board] clear skipped item=%d kind=%s: no dismiss handler", i.ID, i.Kind)
		}
	case act == keymap.ActBoardCopy:
		copyBoardStep(i, ops)
	}
}

func (b *boardView) decideApproval(i *db.HeraBoardItem, approve bool, ops boardOps) {
	// A decided or lapsed item never reopens the approve/deny dialog; say
	// what already happened instead.
	if i.ApprovalState != "" && i.ApprovalState != db.ApprovalPending {
		ops.notify(approvalStatusLine(i))
		return
	}
	if b.expandedID != i.ID {
		b.expandedID = i.ID
		if ops.read != nil {
			ops.read(i.RoleID, i.ID, i.UpdatedAt)
		}
		ops.notify("Review the exact call, then reply to approve once or dismiss to deny")
		return
	}
	if ops.approve != nil {
		uxlog.Log("[board] approval requested role=%d item=%d approve=%v", i.RoleID, i.ID, approve)
		ops.approve(i, approve)
	}
}

// canSendBack reports whether an item can be returned to its agent: an open
// action or unstarted todo that is not already sent back and is not a resident
// approval.
func canSendBack(i *db.HeraBoardItem) bool {
	return i != nil && (i.Kind == "action" || todoCanStart(i)) && !i.Resolved && i.SentBack == nil && !i.ResidentApproval
}

// completeBoardItem requests a work action for the selected item at its
// visible revision. Pending items stay completable: Aaron
// may finish deferred work early.
func completeBoardItem(i *db.HeraBoardItem, outcome string, ops boardOps) {
	if outcome == "start" && (i.Kind != "todo" || i.Resolved) {
		uxlog.Log("[board] start skipped item=%d kind=%s: not an open todo", i.ID, i.Kind)
		ops.notify("Start it applies to open todos")
		return
	}
	if i.StartedAt != nil {
		uxlog.Log("[board] work action skipped item=%d outcome=%s: todo already started", i.ID, outcome)
		ops.notify("Todo already started. The coordinator will close it.")
		return
	}
	if (i.Kind != "action" && i.Kind != "todo") || i.Resolved {
		uxlog.Log("[board] complete skipped item=%d kind=%s: not an open action/todo", i.ID, i.Kind)
		ops.notify("Done applies to open actions and todos")
		return
	}
	if ops.complete == nil {
		uxlog.Log("[board] complete skipped item=%d: no handler (remote)", i.ID)
		return
	}
	uxlog.Log("[board] clear role=%d item=%d kind=%s outcome=%s", i.RoleID, i.ID, i.Kind, outcome)
	ops.complete(i, outcome)
}

func copyBoardStep(i *db.HeraBoardItem, ops boardOps) {
	if i.Kind != "action" || i.Command == "" {
		uxlog.Log("[board] copy skipped item=%d kind=%s: no step", i.ID, i.Kind)
		ops.notify("Nothing to copy: this item has no command or step")
		return
	}
	if ops.copy != nil {
		ops.copy(i)
	}
}

// WriteBoardReply pastes the reply prefix into a live agent's composer without
// submitting it.
func WriteBoardReply(sess agentview.TerminalAdapter, i *db.HeraBoardItem) error {
	data := []byte(fmt.Sprintf("\x1b[200~Re: %s (#%d)\n\n\x1b[201~", i.Subject, i.ID))
	n, err := sess.WriteInput(data, agentview.OriginUser)
	if err == nil && n != len(data) {
		err = errors.New("short write")
	}
	return err
}
