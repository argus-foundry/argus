package db

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type HeraBoardOption struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Summary  string `json:"summary"`
	Upside   string `json:"upside"`
	Downside string `json:"downside"`
}

type HeraBoardStructure struct {
	Options     []HeraBoardOption `json:"options"`
	Recommended string            `json:"recommended"`
	Reason      string            `json:"reason"`
}

func FirstBoardStructure(s []*HeraBoardStructure) *HeraBoardStructure {
	if len(s) == 0 {
		return nil
	}
	return s[0]
}

var boardOptionID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

func EncodeBoardStructure(kind string, s *HeraBoardStructure) (string, error) {
	if s == nil {
		return "", nil
	}
	if kind != "decision" || len(s.Options) < 2 || len(s.Options) > 4 {
		return "", ErrHeraBoardInvalid
	}
	validText := func(v string, cap int, newline bool) bool {
		return utf8.ValidString(v) && utf8.RuneCountInString(v) <= cap && !strings.ContainsFunc(v, func(r rune) bool { return unicode.IsControl(r) && (!newline || r != '\n') })
	}
	seen := map[string]bool{}
	for _, o := range s.Options {
		if !boardOptionID.MatchString(o.ID) || o.ID == "other" || seen[o.ID] || strings.TrimSpace(o.Label) == "" || !validText(o.Label, 80, false) || !validText(o.Summary, 400, false) || !validText(o.Upside, 400, false) || !validText(o.Downside, 400, false) {
			return "", ErrHeraBoardInvalid
		}
		seen[o.ID] = true
	}
	if (s.Recommended != "" && !seen[s.Recommended]) || !validText(s.Reason, 400, true) {
		return "", ErrHeraBoardInvalid
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	if len(raw) > 16*1024 {
		return "", ErrHeraBoardInvalid
	}
	return string(raw), nil
}

type HeraBoardAnswer struct {
	ActionID          string                `json:"action_id,omitempty"`
	Action            string                `json:"action,omitempty"`
	Annotations       []HeraBoardAnnotation `json:"annotations,omitempty"`
	ItemID            int64                 `json:"item_id"`
	ExpectedUpdatedAt time.Time             `json:"expected_updated_at"`
	Choice            string                `json:"choice"`
	Note              string                `json:"note"`
}

type HeraBoardAnswerResult struct {
	ActionID           string                       `json:"action_id,omitempty"`
	ItemID             int64                        `json:"item_id"`
	Outcome            string                       `json:"outcome"`
	Item               *HeraBoardItem               `json:"item,omitempty"`
	AnnotationOutcomes []HeraBoardAnnotationOutcome `json:"annotation_outcomes,omitempty"`
}

// AnswerHeraBoardItems commits the successful answers and their single notice
// atomically. Invalid/stale answers do not prevent other answers in the round.
