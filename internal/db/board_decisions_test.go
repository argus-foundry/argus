package db

import (
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func decisionFixture() *HeraBoardStructure {
	return &HeraBoardStructure{Options: []HeraBoardOption{{ID: "retry", Label: "Retry"}, {ID: "wait", Label: "Wait"}}, Recommended: "retry", Reason: "Recover sooner"}
}

func TestBoardStructuredValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*HeraBoardStructure)
		want   string
	}{
		{"one", func(s *HeraBoardStructure) { s.Options = s.Options[:1] }, `options: need 2 to 4, got 1`},
		{"duplicate", func(s *HeraBoardStructure) { s.Options[1].ID = "retry" }, `option id "retry": must be unique`},
		{"reserved", func(s *HeraBoardStructure) { s.Options[1].ID = "other" }, `option id "other": "other" is reserved`},
		{"reserved capitalised", func(s *HeraBoardStructure) { s.Options[1].ID = "Other" }, `option id "Other": "other" is reserved`},
		{"reserved uppercase", func(s *HeraBoardStructure) { s.Options[1].ID = "OTHER" }, `"other" is reserved`},
		{"id space", func(s *HeraBoardStructure) { s.Options[1].ID = "not ok" }, `option id "not ok": must be 1 to 40`},
		{"id underscore", func(s *HeraBoardStructure) { s.Options[1].ID = "a_b" }, `option id "a_b"`},
		{"id leading hyphen", func(s *HeraBoardStructure) { s.Options[1].ID = "-a" }, `option id "-a"`},
		{"id non-ascii", func(s *HeraBoardStructure) { s.Options[1].ID = "é" }, `option id "é"`},
		{"id too long", func(s *HeraBoardStructure) { s.Options[1].ID = strings.Repeat("A", 41) }, `must be 1 to 40`},
		{"label", func(s *HeraBoardStructure) { s.Options[1].Label = " " }, `option "wait" label: required`},
		{"long", func(s *HeraBoardStructure) { s.Options[1].Summary = strings.Repeat("x", 401) }, `option "wait" summary: at most 400`},
		{"control", func(s *HeraBoardStructure) { s.Reason = "bad\x1b" }, `reason: at most 400`},
		{"recommendation", func(s *HeraBoardStructure) { s.Recommended = "missing" }, `recommended "missing": must be one of the option ids`},
		{"too many", func(s *HeraBoardStructure) {
			s.Options = append(s.Options, HeraBoardOption{ID: "c", Label: "C"}, HeraBoardOption{ID: "d", Label: "D"}, HeraBoardOption{ID: "e", Label: "E"})
		}, `options: need 2 to 4, got 5`},
		{"label cap", func(s *HeraBoardStructure) { s.Options[0].Label = strings.Repeat("a", 81) }, `option "retry" label: at most 80`},
		{"reason cap", func(s *HeraBoardStructure) { s.Reason = strings.Repeat("a", 401) }, `reason: at most 400`},
		{"serialized cap", func(s *HeraBoardStructure) {
			for _, id := range []string{"c", "d"} {
				s.Options = append(s.Options, HeraBoardOption{ID: id, Label: id})
			}
			for n := range s.Options {
				s.Options[n].Summary = strings.Repeat("😀", 400)
				s.Options[n].Upside = strings.Repeat("😀", 400)
				s.Options[n].Downside = strings.Repeat("😀", 400)
			}
		}, `options: at most 16 KiB`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := decisionFixture()
			tc.change(s)
			_, err := EncodeBoardStructure("decision", s)
			testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
			testutil.Contains(t, err.Error(), tc.want)
		})
	}
	_, err := EncodeBoardStructure("fyi", decisionFixture())
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
	testutil.Contains(t, err.Error(), `options: only a decision`)
}

func TestBoardOptionIDsMatchExactly(t *testing.T) {
	for _, ids := range [][2]string{{"A", "B"}, {"a", "A"}, {"Ship-It", "9"}, {strings.Repeat("Z", 40), "others"}} {
		t.Run(ids[0]+"/"+ids[1], func(t *testing.T) {
			s := &HeraBoardStructure{Options: []HeraBoardOption{{ID: ids[0], Label: "One"}, {ID: ids[1], Label: "Two"}}, Recommended: ids[0]}
			raw, err := EncodeBoardStructure("decision", s)
			testutil.NoError(t, err)
			testutil.Contains(t, raw, `"id":"`+ids[0]+`"`)
			testutil.Contains(t, raw, `"recommended":"`+ids[0]+`"`)
		})
	}
	_, err := EncodeBoardStructure("decision", &HeraBoardStructure{Options: []HeraBoardOption{{ID: "A", Label: "One"}, {ID: "B", Label: "Two"}}, Recommended: "a"})
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
}
