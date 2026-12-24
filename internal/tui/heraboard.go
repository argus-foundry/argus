package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/decidelaunch"
	"github.com/argus-foundry/argus/internal/tui/hera"
	"github.com/argus-foundry/argus/internal/uxlog"
)

var decideOpener = func(url string) error { return decidelaunch.Open(url, browserOpener) }

// openBoardDecisions runs entirely off the UI thread; its caller queues only
// the final status. Never pass the credential URL through openURL, which logs it.
func (a *App) openBoardDecisions(roleID, focusItemID int64) string {
	if a.heraPage.IsRemote() {
		return ""
	}
	uxlog.Log("[board] browser open attempt role=%d focus=%d", roleID, focusItemID)
	if roleID == 0 {
		uxlog.Log("[board] browser no coordinator")
		return "No open decisions"
	}
	if !a.db.Config().API.Enabled {
		uxlog.Log("[board] browser API disabled role=%d", roleID)
		return "Turn the API on in Settings to answer decisions in the browser"
	}
	client, err := a.maintenanceClientFactory()
	if err != nil {
		uxlog.Log("[board] browser client unavailable role=%d", roleID)
		return "Turn the API on in Settings to answer decisions in the browser"
	}
	var link struct{ URL string }
	body := fmt.Sprintf(`{"focus_item_id":%d}`, focusItemID)
	err = client.do(context.Background(), "POST", fmt.Sprintf("/api/hera/roles/%d/board/decision-link", roleID), strings.NewReader(body), &link)
	if err != nil {
		var response *maintenanceResponseError
		if errors.As(err, &response) {
			switch response.code {
			case "no_boards":
				uxlog.Log("[board] browser no decisions role=%d", roleID)
				return "No open decisions"
			case "board_disabled":
				uxlog.Log("[board] browser board disabled role=%d", roleID)
				return hera.BoardDisabledText
			case "board_unavailable":
				uxlog.Log("[board] browser board unavailable role=%d", roleID)
				return "Board unavailable"
			case "decide_loopback_required":
				uxlog.Log("[board] browser external Takk is not on loopback role=%d", roleID)
				return "Decide requires a loopback Takk server"
			}
		}
		uxlog.Log("[board] browser mint failed role=%d", roleID)
		return "Could not open decisions; check the API in Settings"
	}
	// Treat the response as a local daemon path, never an arbitrary open scheme.
	path := link.URL
	if !strings.HasPrefix(path, "/decide#ticket=") {
		uxlog.Log("[board] browser invalid link role=%d", roleID)
		return "Could not open decisions"
	}
	if err = decideOpener(client.baseURL + path); err != nil {
		uxlog.Log("[board] browser launch failed role=%d", roleID)
		return "Could not launch the browser"
	}
	uxlog.Log("[board] browser opened role=%d", roleID)
	return "Decisions opened in browser"
}

func (a *App) confirmResidentApproval(item *db.HeraBoardItem, approve bool) {
	action := "Deny"
	message := fmt.Sprintf("Deny the exact call shown on board #%d? Solo will be told to continue other work.", item.ID)
	if approve {
		action = "Approve once"
		message = fmt.Sprintf("Approve the exact call shown on board #%d once? The agent then has %d minutes to run it; a relaunch first voids the approval.", item.ID, int(db.ResidentApprovalWindow/time.Minute))
	}
	a.openHeraConfirm(action, message, func() {
		go func() {
			launch, readErr := agent.ReadResidentApprovalLaunch()
			var err error
			if approve && readErr != nil {
				err = readErr
			} else {
				err = a.withBoardStore(func(store board.Store) error {
					return store.DecideResidentApproval(item.ID, item.UpdatedAt, launch.Generation, approve, time.Now())
				})
			}
			uxlog.Log("[resident-approval] human decision item=%d approve=%t err=%v", item.ID, approve, err)
			a.tapp.QueueUpdateDraw(func() {
				if err != nil {
					// A state error already explains what happened (already
					// approved, lapsed, superseded...); it is not a failure
					// of this click, so it is not prefixed as one.
					var state *db.ApprovalStateError
					if errors.As(err, &state) {
						a.statusbar.SetError("Not applied: " + err.Error())
					} else {
						a.statusbar.SetError("Approval failed: " + err.Error())
					}
					a.refreshBoardAfterMutation()
					return
				}
				a.refreshBoardAfterMutation()
			})
		}()
	})
}

func (a *App) mutateHeraBoard(roleID, itemID int64, updatedAt time.Time, dismiss bool) {
	err := a.withBoardStore(func(store board.Store) error {
		if dismiss {
			return store.ResolveHeraBoardItem(roleID, itemID, "human", "")
		}
		return store.ReadHeraBoardItemAt(roleID, itemID, updatedAt)
	})
	uxlog.Log("[board] human mutation role=%d item=%d dismiss=%v err=%v", roleID, itemID, dismiss, err)
	a.tapp.QueueUpdateDraw(func() {
		a.refreshBoardAfterMutation()
		if err != nil {
			a.statusbar.SetError("Board update failed: " + err.Error())
		}
	})
}

// answerHeraBoardDecision uses the same revision-checked transaction as Decide.
func (a *App) answerHeraBoardDecision(item *db.HeraBoardItem, option db.HeraBoardOption) {
	outcome := ""
	err := a.withBoardStore(func(store board.Store) error {
		results, err := store.AnswerHeraBoardItems(item.RoleID, []db.HeraBoardAnswer{{
			ItemID: item.ID, ExpectedUpdatedAt: item.UpdatedAt, Choice: option.ID,
		}})
		if err == nil && len(results) == 1 {
			outcome = results[0].Outcome
		}
		return err
	})
	uxlog.Log("[board] pick role=%d item=%d outcome=%q err=%v", item.RoleID, item.ID, outcome, err)
	a.tapp.QueueUpdateDraw(func() {
		switch {
		case err != nil:
			a.statusbar.SetError(fmt.Sprintf("Could not answer #%d: %v", item.ID, err))
		case outcome == "resolved":
			a.statusbar.SetInfo(fmt.Sprintf("Answered #%d: %s", item.ID, option.Label))
		case outcome == "conflict":
			a.statusbar.SetError(fmt.Sprintf("#%d changed; review it and try again", item.ID))
		case outcome == "already_resolved":
			a.statusbar.SetInfo(fmt.Sprintf("#%d is already resolved", item.ID))
		default:
			a.statusbar.SetError(fmt.Sprintf("Could not answer #%d", item.ID))
		}
		a.refreshBoardAfterMutation()
	})
}

// completeHeraBoardItem starts a todo or resolves a work item
// through the shared batch path at the revision the operator saw. It runs off
// the UI thread; command text is never logged.
func (a *App) completeHeraBoardItem(item *db.HeraBoardItem, outcome string) {
	a.applyBoardAction(item, outcome, "")
}

// openBoardSendBack asks for the required reason, then returns the action to
// its agent. It restores whichever page hosted the board.
func (a *App) openBoardSendBack(item *db.HeraBoardItem) {
	page, _ := a.pages.GetFrontPage()
	mode, focus := a.mode, a.tapp.GetFocus()
	a.openHeraInput(fmt.Sprintf("Send back #%d: why not done?", item.ID), "", func(reason string) {
		go a.applyBoardAction(item, "send_back", reason)
	})
	a.heraInputReturn = func() {
		a.mode = mode
		a.pages.SwitchToPage(page)
		a.tapp.SetFocus(focus)
		if mode == modeAgent {
			// Opening the modal stopped the PTY sync loop.
			a.resumeAgentViewAfterSwitcher()
		}
	}
}

// applyBoardAction is the revision-checked human work action. The note is
// never logged.
func (a *App) applyBoardAction(item *db.HeraBoardItem, outcome, note string) {
	actionID := fmt.Sprintf("tui-%d-%d", item.ID, time.Now().UnixNano())
	result := ""
	err := a.withBoardStore(func(store board.Store) error {
		results, err := store.FYIHeraBoardItems(item.RoleID, []db.HeraBoardFYIAction{{
			ActionID: actionID, ItemID: item.ID, ExpectedUpdatedAt: item.UpdatedAt, Action: outcome, Note: note,
		}})
		if err == nil && len(results) == 1 {
			result = results[0].Outcome
		}
		return err
	})
	uxlog.Log("[board] complete role=%d item=%d kind=%s outcome=%s result=%q err=%v", item.RoleID, item.ID, item.Kind, outcome, result, err)
	a.tapp.QueueUpdateDraw(func() {
		a.refreshBoardAfterMutation()
		switch {
		case err != nil:
			a.statusbar.SetError("Board update failed: " + err.Error())
		case result == "resolved":
			a.statusbar.SetInfo(fmt.Sprintf("#%d marked %s", item.ID, outcome))
		case result == "sent_back":
			a.statusbar.SetInfo(fmt.Sprintf("#%d sent back · agent notified", item.ID))
		case result == "started":
			a.statusbar.SetInfo(fmt.Sprintf("#%d started · agent notified", item.ID))
		case result == "conflict":
			a.statusbar.SetError(fmt.Sprintf("#%d changed; review it and try again", item.ID))
		case result == "already_resolved":
			a.statusbar.SetInfo(fmt.Sprintf("#%d is already resolved", item.ID))
		default:
			a.statusbar.SetError(fmt.Sprintf("#%d not applied (%s)", item.ID, result))
		}
	})
}

// copyBoardCommand puts the exact stored step on the clipboard; nothing runs.
func (a *App) copyBoardCommand(item *db.HeraBoardItem) {
	uxlog.Log("[board] copy item=%d bytes=%d", item.ID, len(item.Command))
	a.copyToClipboard(item.Command, "Copied step", nil)
}

// deferHeraBoardItem uses the adapter's revision-checked human mutation.
func (a *App) deferHeraBoardItem(item *db.HeraBoardItem, deferred bool) {
	err := a.withBoardStore(func(store board.Store) error {
		_, _, err := store.SetHeraBoardItemDeferred(item.RoleID, item.ID, deferred, item.UpdatedAt)
		return err
	})
	uxlog.Log("[board] human defer role=%d item=%d deferred=%v err=%v", item.RoleID, item.ID, deferred, err)
	a.tapp.QueueUpdateDraw(func() {
		if err != nil {
			a.statusbar.SetError("Board defer failed: " + err.Error())
		}
		a.refreshBoardAfterMutation()
	})
}
