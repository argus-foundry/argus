package db

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// HeraBoardAnnotation anchors feedback in revision-local rendered authored text.
// Quote is output only: clients cannot choose what text is delivered.
type HeraBoardAnnotation struct {
	AnnotationID     string `json:"annotation_id"`
	Type             string `json:"type"`
	StartPath        string `json:"start_path"`
	EndPath          string `json:"end_path"`
	StartOffset      int    `json:"start_offset"`
	EndOffset        int    `json:"end_offset"`
	SelectedTextHash string `json:"selected_text_hash"`
	Prefix           string `json:"prefix"`
	Suffix           string `json:"suffix"`
	Comment          string `json:"comment"`
	Quote            string `json:"quote,omitempty"`
	QuoteTruncated   bool   `json:"quote_truncated,omitempty"`
}

// Reject unsupported annotation operations (including replacement payloads)
// instead of accepting a successful receipt after silently dropping feedback.
func (a *HeraBoardAnnotation) UnmarshalJSON(raw []byte) error {
	type wireAnnotation HeraBoardAnnotation
	var wire wireAnnotation
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return err
	}
	*a = HeraBoardAnnotation(wire)
	return nil
}

type HeraBoardAnnotationOutcome struct {
	AnnotationID string `json:"annotation_id"`
	Outcome      string `json:"outcome"`
	Error        string `json:"error,omitempty"`
}

// ValidBoardAnnotationEnvelope bounds request text before sending it to Takk.
func ValidBoardAnnotationEnvelope(annotations []HeraBoardAnnotation) bool {
	if len(annotations) > 20 {
		return false
	}
	for _, a := range annotations {
		if len(a.Comment) > 4096 || !utf8.ValidString(a.Comment) || utf8.RuneCountInString(a.Prefix) > 64 || utf8.RuneCountInString(a.Suffix) > 64 || !utf8.ValidString(a.Prefix) || !utf8.ValidString(a.Suffix) {
			return false
		}
	}
	return true
}

func boardFeedback(note string, annotations []HeraBoardAnnotation, budget int, roleID int64, actionID string) (string, error) {
	pointer := fmt.Sprintf("Full feedback receipt: authenticated GET /api/hera/roles/%d/board/fyi-actions/%s\n", roleID, actionID)
	marker := "… [full: receipt above]"
	// Reserve one recovery URL per item. Every shortened quote/comment points
	// back to that URL, leaving room to represent all 20 annotations per item.
	per := (budget - len(pointer)) / (1 + len(annotations))
	clip := func(text string, limit int, force bool) string {
		if len(text) <= limit && !force {
			return text
		}
		return boardUTF8Prefix(text, limit-len(marker)) + marker
	}
	if per < 100 {
		return "", fmt.Errorf("%w: summary: no room for %d annotations", ErrHeraBoardInvalid, len(annotations))
	}
	parts := []string{clip(note, per, false)}
	for n, a := range annotations {
		head := fmt.Sprintf("\n  %s #%d\n    Quote: ", a.Type, n+1)
		middle := "\n    Comment: "
		remaining := per - len(head) - len(middle)
		quoteBudget := remaining / 2
		commentBudget := remaining - quoteBudget
		parts = append(parts, head+clip(a.Quote, quoteBudget, a.QuoteTruncated)+middle+clip(a.Comment, commentBudget, false))
	}
	return pointer + strings.Join(parts, ""), nil
}

func boardUTF8Prefix(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	if limit < 0 {
		return ""
	}
	for limit > 0 && !utf8.ValidString(text[:limit]) {
		limit--
	}
	return text[:limit]
}
