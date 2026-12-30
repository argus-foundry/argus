package hera

import (
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// DeliverBoardNotices drains the atomic board outbox on the existing notify
// tick. The store filters read, already-enqueued and unbound messages. A crash
// between resolution and this pass leaves the notice available for the next pass.
func DeliverBoardNotices(store interface {
	PendingHeraBoardNotices() ([]*db.HeraMessage, error)
}, svc *Service) {
	msgs, err := store.PendingHeraBoardNotices()
	if err != nil {
		uxlog.Log("[board] notice outbox failed: %v", err)
		slog.Warn("[board] notice outbox failed", "err", err)
		return
	}
	if len(msgs) > 0 {
		uxlog.Log("[board] delivering notices count=%d", len(msgs))
		slog.Info("[board] delivering notices", "count", len(msgs))
	}
	for _, msg := range msgs {
		svc.Deliver(msg)
	}
}

// BoardReader is also used by recovery paths that predate the board.
type BoardReader interface {
	ListHeraBoardItems(int64, bool) ([]*db.HeraBoardItem, error)
}

const boardAnnotationRecovery = "Feedback includes COMMENT and DELETION annotations with quoted text and comments: address every annotation. DELETION is a suggestion, never an applied board edit; comment-only decisions remain open. Recover full shortened feedback at authenticated GET /api/hera/roles/{role_id}/board/fyi-actions/{action_id} through the API proxy (master/device only, never a page session). Keep settled follow-up reflected on the board.\n"

const boardSentBackRecovery = "Aaron can send an action or an unstarted todo back: it is NOT done (a todo was not started) and waits on you. Rewrite it (hera_board_update returns it to him), replace it, or withdraw it with hera_board_resolve outcome=dropped.\n"

const BoardTasksUnavailable = "\nTasks board unavailable. Call hera_board_list(kind=\"task\") to recover open Tasks.\n"

// BoardSummary restores the coordinator's maintenance context without marking read.
func BoardSummary(store any, role *db.HeraRole) string {
	if role.Kind != db.HeraKindCoordinator {
		return ""
	}
	return boardSummary(store, role.ID, false)
}

// TaskBoardSummary recovers the board without importing team orientation or
// marking any board items or replies read.
func TaskBoardSummary(store interface {
	BoardReader
	HeraTaskBoard(string) (*db.HeraBinding, error)
}, taskID string) string {
	binding, err := store.HeraTaskBoard(taskID)
	if err != nil {
		return ""
	}
	return boardSummary(store, binding.RoleID, true)
}

func boardSummary(store any, roleID int64, solo bool) string {
	r, ok := store.(BoardReader)
	if !ok {
		return ""
	}
	items, err := r.ListHeraBoardItems(roleID, false)
	if err != nil {
		uxlog.Log("[board] recovery read failed role=%d: %v", roleID, err)
		if solo {
			return "\nBoard unavailable; call hera_board_list to recover open items.\n" + boardAnnotationRecovery
		}
		return "\nBoard unavailable; call hera_board_list to recover open items.\n" + boardAnnotationRecovery + BoardTasksUnavailable
	}
	var b strings.Builder
	b.WriteString("\nHuman board: put decisions and attention here; keep items current and resolve when settled.\n")
	b.WriteString(boardAnnotationRecovery)
	if solo {
		b.WriteString("Use decision for choices, fyi for information, action for Aaron-only steps (explicit blocking true now or false for later), and board todo for future work. Verify action/todo triggers and update trigger_pending yourself. Pending items and all board todos stay quiet. Action command is copyable data, never executed. Resolve actions as done and board todos as done or dropped.\n")
		b.WriteString(boardSentBackRecovery)
		b.WriteString("Use scope=task with hera_board_list and hera_inbox to select this task's board and read Aaron's replies. Archiving the task closes remaining items.\n")
		b.WriteString("On ‘Aaron said start todo #N’, check the todo and existing work, then carry out the approved work and resolve the item as done or dropped when settled.\n")
	} else {
		b.WriteString("Use decision for a choice Aaron needs to make now, fyi for information, action for an Aaron-only step (blocking true now or false for later), and todo for a story Aaron owns, including a choice he can revisit later. Track team-owned work as Tasks. Action and Todo triggers use trigger_pending. Verify and update readiness yourself. Pending triggers, Todos and Tasks stay quiet. The action command is copyable data. Board Todos are separate from Things 3 todo_* tools. Open Actions, Todos and Tasks prevent normal sub-coordinator archive.\n")
		b.WriteString(boardSentBackRecovery)
		b.WriteString("On ‘Aaron said start todo #N’, check the todo and existing work, dispatch the approved work, then resolve it done or dropped when settled. Started todos remain open until resolved.\n")
	}
	humanItems := 0
	for _, i := range items {
		if i.Kind == db.HeraBoardKindTask {
			continue
		}
		humanItems++
		fmt.Fprintf(&b, "- #%d [%s] %s\n", i.ID, i.Kind, i.Subject)
		if i.SentBack != nil {
			fmt.Fprintf(&b, "  - SENT BACK, NOT done. Reason: %s\n", strconv.QuoteToGraphic(i.SentBack.Reason()))
		}
		if i.StartedAt != nil {
			b.WriteString("  - Started by Aaron\n")
		}
		if i.Kind == "action" || i.Kind == "todo" {
			fmt.Fprintf(&b, "  - Blocking: %v; trigger pending: %v; trigger: %s\n", i.Blocking, i.TriggerPending, i.Trigger)
		}
	}
	if humanItems == 0 {
		b.WriteString("(no open items)\n")
	}
	if !solo {
		b.WriteString(renderBoardTasks(items))
	}
	return b.String()
}

// BoardTasksSummary restores only the work list in recovery paths with their
// own orientation. Read against the current role and cached observations.
func BoardTasksSummary(store BoardReader, roleID int64) string {
	if store == nil {
		return BoardTasksUnavailable
	}
	items, err := store.ListHeraBoardItems(roleID, false)
	if err != nil {
		uxlog.Log("[board] task recovery read failed role=%d: %v", roleID, err)
		slog.Warn("[board] task recovery read failed", "role", roleID, "err", err)
		return BoardTasksUnavailable
	}
	return renderBoardTasks(items)
}

func renderBoardTasks(items []*db.HeraBoardItem) string {
	const limit = 20
	var tasks []*db.HeraBoardItem
	for _, item := range items {
		if item.Task != nil && !item.Resolved {
			tasks = append(tasks, item)
		}
	}
	slices.SortFunc(tasks, db.CompareHeraBoardTasks)
	shown := min(len(tasks), limit)
	var b strings.Builder
	fmt.Fprintf(&b, "\n## Tasks (%d open, %d omitted)\n\n", len(tasks), len(tasks)-shown)
	for _, item := range tasks[:shown] {
		fmt.Fprintf(&b, "- #%d [%s] %s", item.ID, item.Task.EffectiveState, strconv.QuoteToGraphic(item.Subject))
		if item.Task.EffectiveState == db.HeraBoardTaskBlocked && item.Task.Blocker != nil {
			fmt.Fprintf(&b, " (%s) %s", item.Task.Blocker.Kind, strconv.QuoteToGraphic(item.Task.Blocker.Detail))
		}
		b.WriteByte('\n')
	}
	b.WriteString("\nCall hera_board_list(kind=\"task\") for the full list, including Pending and Deferred.\n")
	return b.String()
}
