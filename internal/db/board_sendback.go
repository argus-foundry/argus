package db

import (
	"fmt"
	"strings"
	"time"
)

// HeraBoardSentBack is why the human returned an action or todo without doing it.
type HeraBoardSentBack struct {
	By          string                `json:"by,omitempty"`
	Note        string                `json:"note,omitempty"`
	Annotations []HeraBoardAnnotation `json:"annotations,omitempty"`
	Images      int                   `json:"images,omitempty"`
	At          time.Time             `json:"at"`
}

// Reason is a one-line-able explanation that is never empty: the note, else
// the first annotation comment or quote, else the attached images.
func (s *HeraBoardSentBack) Reason() string {
	if note := strings.TrimSpace(s.Note); note != "" {
		return note
	}
	for _, a := range s.Annotations {
		if comment := strings.TrimSpace(a.Comment); comment != "" {
			return comment
		}
	}
	for _, a := range s.Annotations {
		if quote := strings.TrimSpace(a.Quote); quote != "" {
			return a.Type + ": " + quote
		}
	}
	if s.Images > 0 {
		return fmt.Sprintf("see %d attached image(s)", s.Images)
	}
	return "no reason recorded"
}

const sendBackQuoteLimit = 2000

// RenderBoardSendBackNotice tells the agent the action or todo was returned,
// not done.
func RenderBoardSendBackNotice(i *HeraBoardItem, note string, annotations []HeraBoardAnnotation, images int) (string, string) {
	state := "NOT done"
	if i.Kind == "todo" {
		state = "not started, NOT done"
	}
	tldr := fmt.Sprintf("Aaron (board) SENT BACK %s #%d: %s", i.Kind, i.ID, state)
	var body strings.Builder
	body.WriteString(tldr + ": " + i.Subject)
	if note != "" {
		body.WriteString("\n\nReason: " + note)
	}
	if len(annotations) > 0 {
		body.WriteString("\n\nAnnotations:")
		for _, a := range annotations {
			fmt.Fprintf(&body, "\n- %s on %q: %s", a.Type,
				boardUTF8Prefix(a.Quote, sendBackQuoteLimit), boardUTF8Prefix(a.Comment, sendBackQuoteLimit))
		}
	}
	if images > 0 {
		fmt.Fprintf(&body, "\n\nImages: %d attached to this message.", images)
	}
	fmt.Fprintf(&body, "\n\nThe %s is waiting on you. Rewrite it (hera_board_update returns it to Aaron), "+
		"replace it, or withdraw it (hera_board_resolve id=%d outcome=\"dropped\"). Never report it as done.", i.Kind, i.ID)
	return body.String(), tldr
}
