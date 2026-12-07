package db

import (
	"encoding/json"
	"fmt"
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

// boardOptionID matches Takk's rule: ids are compared exactly, and "other" is
// reserved in any letter case.
var boardOptionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,39}$`)

func EncodeBoardStructure(kind string, s *HeraBoardStructure) (string, error) {
	if s == nil {
		return "", nil
	}
	if kind != "decision" {
		return "", fmt.Errorf("%w: options: only a decision takes options, not kind %q", ErrHeraBoardInvalid, kind)
	}
	if len(s.Options) < 2 || len(s.Options) > 4 {
		return "", fmt.Errorf("%w: options: need 2 to 4, got %d", ErrHeraBoardInvalid, len(s.Options))
	}
	validText := func(v string, limit int, newline bool) bool {
		return utf8.ValidString(v) && utf8.RuneCountInString(v) <= limit && !strings.ContainsFunc(v, func(r rune) bool { return unicode.IsControl(r) && (!newline || r != '\n') })
	}
	seen := map[string]bool{}
	for _, o := range s.Options {
		switch {
		case !boardOptionID.MatchString(o.ID):
			return "", fmt.Errorf("%w: option id %q: must be 1 to 40 ASCII letters, digits or hyphens, starting with a letter or digit", ErrHeraBoardInvalid, o.ID)
		case strings.EqualFold(o.ID, "other"):
			return "", fmt.Errorf("%w: option id %q: \"other\" is reserved in any letter case", ErrHeraBoardInvalid, o.ID)
		case seen[o.ID]:
			return "", fmt.Errorf("%w: option id %q: must be unique", ErrHeraBoardInvalid, o.ID)
		case strings.TrimSpace(o.Label) == "":
			return "", fmt.Errorf("%w: option %q label: required", ErrHeraBoardInvalid, o.ID)
		}
		for _, field := range []struct {
			name, value string
			limit       int
		}{{"label", o.Label, 80}, {"summary", o.Summary, 400}, {"upside", o.Upside, 400}, {"downside", o.Downside, 400}} {
			if !validText(field.value, field.limit, false) {
				return "", fmt.Errorf("%w: option %q %s: at most %d characters on one line, with no control characters", ErrHeraBoardInvalid, o.ID, field.name, field.limit)
			}
		}
		seen[o.ID] = true
	}
	if s.Recommended != "" && !seen[s.Recommended] {
		return "", fmt.Errorf("%w: recommended %q: must be one of the option ids", ErrHeraBoardInvalid, s.Recommended)
	}
	if !validText(s.Reason, 400, true) {
		return "", fmt.Errorf("%w: reason: at most 400 characters, with no control characters except newlines", ErrHeraBoardInvalid)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	if len(raw) > 16*1024 {
		return "", fmt.Errorf("%w: options: at most 16 KiB encoded, got %d bytes", ErrHeraBoardInvalid, len(raw))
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
