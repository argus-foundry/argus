package hera

import (
	"fmt"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/mattn/go-runewidth"
)

func taskStateLabel(state string) string {
	switch state {
	case db.HeraBoardTaskReadyToRelease:
		return "Ready to release"
	case db.HeraBoardTaskInProgress:
		return "In progress"
	case db.HeraBoardTaskBlocked:
		return "Blocked"
	case db.HeraBoardTaskPending:
		return "Pending"
	case db.HeraBoardTaskDeferred:
		return "Deferred"
	case db.HeraBoardTaskDone:
		return "Done"
	default:
		return "Unknown"
	}
}

func taskOutcome(item *db.HeraBoardItem) string {
	if item.ResolutionChoice == "dropped" {
		return "Dropped"
	}
	return "Done"
}

func taskGroup(item *db.HeraBoardItem) string {
	if item.Resolved {
		return "Finished"
	}
	return taskStateLabel(item.Task.EffectiveState)
}

func taskBlockerLabel(kind string) string {
	switch kind {
	case "aaron":
		return "Aaron"
	case "waiting_turn":
		return "Waiting its turn"
	case "external":
		return "External"
	default:
		return "Stuck"
	}
}

func taskPRSignals(e db.HeraBoardTaskEvidence) []string {
	if e.PRURL == "" {
		return nil
	}
	pr := "PR " + e.PRState
	if e.PRDraft {
		pr = "PR draft"
	}
	ci := "CI " + e.CIState
	if e.NoCIOverrideActive {
		ci = "No CI override"
	}
	signals := []string{pr, ci}
	if !e.PRAvailable {
		signals = append(signals, "unavailable")
	} else if !e.Fresh && e.PRState != "merged" {
		signals = append(signals, "stale")
	}
	return signals
}

func taskRowLines(item *db.HeraBoardItem, marker string, width int, selected, expanded bool) []boardLine {
	task := item.Task
	state := taskGroup(item)
	if item.Resolved {
		state = taskOutcome(item)
	}
	label := state
	blocker := task.Blocker
	if !item.Resolved && blocker != nil && task.EffectiveState == db.HeraBoardTaskBlocked {
		label += " / " + taskBlockerLabel(blocker.Kind)
	}
	prefix := fmt.Sprintf("%s [%s] #%d ", marker, label, item.ID)
	subject := boardText(item.Subject)
	if !expanded {
		suffix := ""
		room := max(0, width-runewidth.StringWidth(prefix))
		if signals := taskPRSignals(task.Evidence); len(signals) > 0 && !item.Resolved {
			for _, signal := range []string{strings.Join(signals, " · "), signals[1], signals[0]} {
				candidate := " · " + signal
				if runewidth.StringWidth(candidate)+8 <= room {
					suffix = candidate
					room -= runewidth.StringWidth(suffix)
					break
				}
			}
		}
		main := subject
		if blocker != nil && !item.Resolved {
			main = runewidth.Truncate(subject, room/2, "…") + " · " + boardText(blocker.Detail)
		}
		header := runewidth.Truncate(prefix+main, width-runewidth.StringWidth(suffix), "…") + suffix
		return []boardLine{{text: header, bold: true, selected: selected}}
	}

	var lines []boardLine
	for n, wrapped := range widget.WrapPreservingLines(prefix+subject, width) {
		lines = append(lines, boardLine{text: wrapped, bold: true, selected: selected && n == 0})
	}
	if item.Body != "" {
		lines = append(lines, boardBodyLines(item.Body, width)...)
	}
	for _, detail := range taskDetailLines(item) {
		indent := strings.Repeat(" ", min(2, width-1))
		for _, wrapped := range widget.WrapPreservingLines(boardText(detail), width-len(indent)) {
			lines = append(lines, boardLine{text: indent + wrapped})
		}
	}
	return lines
}

func taskDetailLines(item *db.HeraBoardItem) []string {
	task := item.Task
	var details []string
	if item.Resolved {
		details = append(details, "Outcome · "+taskOutcome(item))
		if item.ResolutionNote != "" {
			details = append(details, "Resolution note · "+item.ResolutionNote)
		}
	}
	if blocker := task.Blocker; blocker != nil {
		details = append(details, "Blocker · "+taskBlockerLabel(blocker.Kind)+" · "+blocker.Detail)
	}
	if task.State != task.EffectiveState {
		line := "Authored · " + taskStateLabel(task.State) + " · Effective · " + taskStateLabel(task.EffectiveState)
		if task.StateDetail != "" {
			line += " · " + task.StateDetail
		}
		details = append(details, line)
	}
	evidence := task.Evidence
	if link := task.WorkLink; link != nil {
		kind := "Role"
		if link.Kind == db.HeraBoardTaskLinkPlanNode {
			kind = "Plan node"
		}
		details = append(details, fmt.Sprintf("%s #%d · %s", kind, link.ID, evidence.WorkAvailability))
		if evidence.NodeStatus != "" {
			details = append(details, "Plan node status · "+evidence.NodeStatus)
		}
		if evidence.RoleStatus != "" {
			details = append(details, "Role status · "+evidence.RoleStatus)
		}
	}
	if evidence.PRURL != "" {
		details = append(details, evidence.PRURL, strings.Join(taskPRSignals(evidence), " · "))
		switch evidence.PRSource {
		case "explicit":
			details = append(details, "PR source · Coordinator link")
		case "work_link":
			details = append(details, "PR source · Linked work")
		}
		if evidence.PRHeadSHA != "" {
			details = append(details, "Head · "+evidence.PRHeadSHA)
		}
		if evidence.ObservedAt != nil {
			details = append(details, "Observed · "+evidence.ObservedAt.Local().Format(time.DateTime))
		}
		if evidence.PRAvailable && evidence.PRState == "merged" {
			details = append(details, "Confirmed merge")
		} else if evidence.Fresh {
			details = append(details, "Fresh PR evidence")
		}
	}
	if task.AllowNoCI && !evidence.NoCIOverrideActive {
		details = append(details, "No CI override inactive · "+evidence.NoCIOverrideDetail)
	}
	return details
}
