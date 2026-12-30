package db

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// HeraBoardMetadataPatch distinguishes omitted fields from explicit clearing.
// These board todos are unrelated to the Things 3 todo backend.
type HeraBoardMetadataPatch struct {
	Task           *HeraBoardTaskPatch `json:"task,omitempty"`
	Blocking       *bool               `json:"blocking,omitempty"`
	Trigger        *string             `json:"trigger,omitempty"`
	TriggerPending *bool               `json:"trigger_pending,omitempty"`
	Command        *string             `json:"command,omitempty"`
	ChangeNote     string              `json:"-"`
	ReopenAnswered bool                `json:"-"`
	RedactPrevious bool                `json:"-"`
}

type BoardWorkMetadata struct {
	Blocking       bool
	Trigger        string
	TriggerPending bool
	Command        string
}

func (i *HeraBoardItem) AttentionUnread() bool {
	return !i.Resolved && !i.Read && !i.QuietForAttention()
}

// QuietForAttention excludes quiet board work from all human-attention paths.
func (i *HeraBoardItem) QuietForAttention() bool {
	return i.SentBack != nil || i.DeferredAt != nil || i.TriggerPending || i.Kind == "todo" || i.Kind == HeraBoardKindTask
}

// IsBlocker is the one blocker rule, matching Takk's Decide page: work is stuck
// on an open blocking item, read or not, until it is dealt with.
func (i *HeraBoardItem) IsBlocker() bool {
	return i.Blocking && !i.Resolved && i.DeferredAt == nil && i.SentBack == nil &&
		!i.KindQuiet && i.Kind != "todo" && i.Kind != HeraBoardKindTask
}

// CountHeraBoardBlockers counts the blockers in items.
func CountHeraBoardBlockers(items []*HeraBoardItem) int {
	n := 0
	for _, i := range items {
		if i.IsBlocker() {
			n++
		}
	}
	return n
}

// MergeBoardWorkMetadata applies Argus's authored metadata rules.
func MergeBoardWorkMetadata(kind string, before *HeraBoardItem, p HeraBoardMetadataPatch) (BoardWorkMetadata, error) {
	var m BoardWorkMetadata
	if before != nil {
		m = BoardWorkMetadata{before.Blocking, before.Trigger, before.TriggerPending, before.Command}
	}
	if kind != "action" {
		m.Blocking, m.Command = false, ""
		if p.Blocking != nil || p.Command != nil {
			return m, fmt.Errorf("%w: blocking and command: only an action takes them, not kind %q", ErrHeraBoardInvalid, kind)
		}
	}
	if kind != "action" && kind != "todo" {
		m.Trigger, m.TriggerPending = "", false
		if p.Trigger != nil || p.TriggerPending != nil {
			return m, fmt.Errorf("%w: trigger and trigger_pending: only an action or todo takes them, not kind %q", ErrHeraBoardInvalid, kind)
		}
	}
	if kind == "action" && (before == nil || before.Kind != "action") && p.Blocking == nil {
		return m, fmt.Errorf("%w: blocking: required on a new action", ErrHeraBoardInvalid)
	}
	if p.Blocking != nil {
		m.Blocking = *p.Blocking
	}
	if p.Trigger != nil {
		m.Trigger = *p.Trigger
		// On a blocking action the work is stuck now, so the trigger only
		// describes it. This matches Takk's own rule.
		if before == nil {
			m.TriggerPending = m.Trigger != "" && !m.Blocking
		}
	}
	if p.TriggerPending != nil {
		m.TriggerPending = *p.TriggerPending
	}
	if p.Command != nil {
		m.Command = *p.Command
	}
	switch {
	case !utf8.ValidString(m.Trigger) || len(m.Trigger) > 1024 || (m.Trigger != "" && strings.TrimSpace(m.Trigger) == ""):
		return m, fmt.Errorf("%w: trigger: at most 1024 bytes of non-blank UTF-8", ErrHeraBoardInvalid)
	case !utf8.ValidString(m.Command) || len(m.Command) > 16*1024 || (m.Command != "" && strings.TrimSpace(m.Command) == ""):
		return m, fmt.Errorf("%w: command: at most 16 KiB of non-blank UTF-8", ErrHeraBoardInvalid)
	case m.TriggerPending && m.Trigger == "":
		return m, fmt.Errorf("%w: trigger_pending: needs a trigger", ErrHeraBoardInvalid)
	case m.TriggerPending && m.Blocking:
		return m, fmt.Errorf("%w: trigger_pending: a blocking action cannot wait on a trigger", ErrHeraBoardInvalid)
	}
	return m, nil
}

func BoardWorkOutcome(kind, outcome string) bool {
	return kind == "action" && outcome == "done" || kind == "todo" && (outcome == "done" || outcome == "dropped")
}

func BoardHumanWorkAction(kind, action string) bool {
	return BoardWorkOutcome(kind, action) || kind == "todo" && action == "start" || (kind == "action" || kind == "todo") && action == "send_back" || action == "comment"
}

func RenderBoardWorkNotice(i *HeraBoardItem, outcome, note string) (string, string) {
	tldr := fmt.Sprintf("Aaron (board) %s %s #%d", outcome, i.Kind, i.ID)
	if i.ResolvedBy == "agent" {
		tldr = fmt.Sprintf("Coordinator %s board %s #%d", outcome, i.Kind, i.ID)
	}
	switch outcome {
	case "start":
		tldr = fmt.Sprintf("Aaron said start todo #%d", i.ID)
	case "comment":
		tldr = fmt.Sprintf("Aaron (board) commented on %s #%d", i.Kind, i.ID)
	}
	body := tldr + ": " + i.Subject
	switch {
	case outcome != "comment":
	case i.SentBack != nil:
		body += " (still sent back, NOT done)"
	default:
		body += " (still open)"
	}
	if note != "" {
		body += "\n\n" + note
	}
	return body, tldr
}
