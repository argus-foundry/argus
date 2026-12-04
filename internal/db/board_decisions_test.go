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
	}{
		{"one", func(s *HeraBoardStructure) { s.Options = s.Options[:1] }},
		{"duplicate", func(s *HeraBoardStructure) { s.Options[1].ID = "retry" }},
		{"reserved", func(s *HeraBoardStructure) { s.Options[1].ID = "other" }},
		{"id", func(s *HeraBoardStructure) { s.Options[1].ID = "UPPER" }},
		{"label", func(s *HeraBoardStructure) { s.Options[1].Label = " " }},
		{"long", func(s *HeraBoardStructure) { s.Options[1].Summary = strings.Repeat("x", 401) }},
		{"control", func(s *HeraBoardStructure) { s.Reason = "bad\x1b" }},
		{"recommendation", func(s *HeraBoardStructure) { s.Recommended = "missing" }},
		{"too many", func(s *HeraBoardStructure) {
			s.Options = append(s.Options, HeraBoardOption{ID: "c", Label: "C"}, HeraBoardOption{ID: "d", Label: "D"}, HeraBoardOption{ID: "e", Label: "E"})
		}},
		{"label cap", func(s *HeraBoardStructure) { s.Options[0].Label = strings.Repeat("a", 81) }},
		{"reason cap", func(s *HeraBoardStructure) { s.Reason = strings.Repeat("a", 401) }},
		{"serialized cap", func(s *HeraBoardStructure) {
			for _, id := range []string{"c", "d"} {
				s.Options = append(s.Options, HeraBoardOption{ID: id, Label: id})
			}
			for n := range s.Options {
				s.Options[n].Summary = strings.Repeat("😀", 400)
				s.Options[n].Upside = strings.Repeat("😀", 400)
				s.Options[n].Downside = strings.Repeat("😀", 400)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := decisionFixture()
			tc.change(s)
			_, err := EncodeBoardStructure("decision", s)
			testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
		})
	}
	_, err := EncodeBoardStructure("fyi", decisionFixture())
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)
}
