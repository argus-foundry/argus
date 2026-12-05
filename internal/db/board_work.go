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
	return i.DeferredAt != nil || i.TriggerPending || i.Kind == "todo" || i.Kind == HeraBoardKindTask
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
			return m, ErrHeraBoardInvalid
		}
	}
	if kind != "action" && kind != "todo" {
		m.Trigger, m.TriggerPending = "", false
		if p.Trigger != nil || p.TriggerPending != nil {
			return m, ErrHeraBoardInvalid
		}
	}
	if kind == "action" && (before == nil || before.Kind != "action") && p.Blocking == nil {
		return m, ErrHeraBoardInvalid
	}
	if p.Blocking != nil {
		m.Blocking = *p.Blocking
	}
	if p.Trigger != nil {
		m.Trigger = *p.Trigger
		if before == nil {
			m.TriggerPending = m.Trigger != ""
		}
	}
	if p.TriggerPending != nil {
		m.TriggerPending = *p.TriggerPending
	}
	if p.Command != nil {
		m.Command = *p.Command
	}
	if !utf8.ValidString(m.Trigger) || !utf8.ValidString(m.Command) || len(m.Trigger) > 1024 || len(m.Command) > 16*1024 || (m.Trigger != "" && strings.TrimSpace(m.Trigger) == "") || (m.Command != "" && strings.TrimSpace(m.Command) == "") || (m.TriggerPending && (m.Trigger == "" || m.Blocking)) {
		return m, ErrHeraBoardInvalid
	}
	return m, nil
}

func BoardWorkOutcome(kind, outcome string) bool {
	return kind == "action" && outcome == "done" || kind == "todo" && (outcome == "done" || outcome == "dropped")
}

func BoardHumanWorkAction(kind, action string) bool {
	return BoardWorkOutcome(kind, action) || kind == "todo" && action == "start" || action == "comment"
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
	if outcome == "comment" {
		body += " (still open)"
	}
	if note != "" {
		body += "\n\n" + note
	}
	return body, tldr
}
