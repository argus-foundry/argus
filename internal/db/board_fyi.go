package db

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

var boardFYIActionID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type HeraBoardFYIAction struct {
	ActionID          string                `json:"action_id"`
	ItemID            int64                 `json:"item_id"`
	ExpectedUpdatedAt time.Time             `json:"expected_updated_at"`
	Action            string                `json:"action"`
	Note              string                `json:"note"`
	Choice            string                `json:"choice,omitempty"`
	Annotations       []HeraBoardAnnotation `json:"annotations,omitempty"`
}

type HeraBoardFYIResult struct {
	ActionID           string                       `json:"action_id"`
	ItemID             int64                        `json:"item_id"`
	Outcome            string                       `json:"outcome"`
	Item               *HeraBoardItem               `json:"item,omitempty"`
	AnnotationOutcomes []HeraBoardAnnotationOutcome `json:"annotation_outcomes,omitempty"`
}

type HeraBoardFYIActionReceipt struct {
	HeraBoardFYIAction
	RoleID             int64                        `json:"role_id"`
	Fingerprint        string                       `json:"fingerprint"`
	Outcome            string                       `json:"outcome"`
	Item               *HeraBoardItem               `json:"item"`
	CreatedAt          time.Time                    `json:"created_at"`
	AnnotationOutcomes []HeraBoardAnnotationOutcome `json:"annotation_outcomes,omitempty"`
	Attachments        []BoardReplyAttachment       `json:"attachments,omitempty"`
}

type HeraBoardKindCounts struct {
	Tasks        int `json:"tasks"`
	Decisions    int `json:"decisions"`
	FYIs         int `json:"fyis"`
	Actions      int `json:"actions"`
	Todos        int `json:"todos"`
	ReadyActions int `json:"ready_actions"`
	Deferred     int `json:"deferred"`
	// Returned counts sent-back items, which Takk reports outside Open.
	Returned int `json:"returned"`
}

func ValidBoardActionID(id string) bool { return boardFYIActionID.MatchString(id) }

// CheckFYIEnvelope bounds a batch of human FYI actions.
func CheckFYIEnvelope(actions []HeraBoardFYIAction) error {
	if len(actions) == 0 || len(actions) > 16 {
		return fmt.Errorf("%w: actions: need 1 to 16, got %d", ErrHeraBoardInvalid, len(actions))
	}
	ids, items := map[string]bool{}, map[int64]bool{}
	for _, a := range actions {
		switch {
		case !ValidBoardActionID(a.ActionID):
			return fmt.Errorf("%w: action_id %q: not a valid action id", ErrHeraBoardInvalid, a.ActionID)
		case ids[a.ActionID]:
			return fmt.Errorf("%w: action_id %q: repeated in the batch", ErrHeraBoardInvalid, a.ActionID)
		case items[a.ItemID]:
			return fmt.Errorf("%w: item_id %d: repeated in the batch", ErrHeraBoardInvalid, a.ItemID)
		case len(a.Note) > 4096 || !utf8.ValidString(a.Note):
			return fmt.Errorf("%w: note: at most 4096 bytes of UTF-8", ErrHeraBoardInvalid)
		case a.Action == "dismiss" && a.Note != "":
			return fmt.Errorf("%w: note: not allowed with dismiss", ErrHeraBoardInvalid)
		}
		ids[a.ActionID], items[a.ItemID] = true, true
	}
	return nil
}

// RenderBoardFYISummary formats committed FYI feedback.
func RenderBoardFYISummary(roleID int64, comments []*HeraBoardFYIActionReceipt, decisions, fyis []string) (string, string, error) {
	comments = append([]*HeraBoardFYIActionReceipt(nil), comments...)
	sort.SliceStable(comments, func(i, j int) bool { return comments[i].ItemID < comments[j].ItemID })
	var err error
	tldr := fmt.Sprintf("Aaron (board) commented on %d FYIs", len(comments))
	head := tldr + ". Feedback from Aaron (board):\n\n"
	tail := "\n\nStill open decisions: " + strings.Join(decisions, ", ") + "\nStill open FYIs: " + strings.Join(fyis, ", ")
	sections := make([]string, len(comments))
	for n, c := range comments {
		state := "open; comment only"
		if c.Action == "comment_and_dismiss" {
			state = "already resolved; comment and dismiss"
		}
		sections[n] = fmt.Sprintf("#%d %s\n  State: %s\n  Note: ", c.ItemID, c.Item.Subject, state)
	}
	budget := (64*1024 - len(head) - len(tail) - len(strings.Join(sections, "\n\n"))) / len(comments)
	if budget < 0 {
		return "", "", fmt.Errorf("%w: summary: %d comments do not fit in one 64 KiB message", ErrHeraBoardInvalid, len(comments))
	}
	for n, c := range comments {
		note := c.Note
		if len(c.Annotations) > 0 {
			note, err = boardFeedback(c.Note, c.Annotations, budget, roleID, c.ActionID)
			if err != nil {
				return "", "", err
			}
			sections[n] += note
			continue
		}
		if len(note) > budget {
			marker := fmt.Sprintf("… [truncated — full comment: authenticated GET /api/hera/roles/%d/board/fyi-actions/%s; role %d action %s]", roleID, c.ActionID, roleID, c.ActionID)
			limit := budget - len(marker)
			if limit < 0 {
				return "", "", fmt.Errorf("%w: summary: no room for a shortened comment on item %d", ErrHeraBoardInvalid, c.ItemID)
			}
			for limit > 0 && !utf8.ValidString(note[:limit]) {
				limit--
			}
			note = note[:limit] + marker
		}
		sections[n] += note
	}
	return head + strings.Join(sections, "\n\n") + tail, tldr, nil
}
