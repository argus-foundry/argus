package db

import (
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestAnnotationEnvelope(t *testing.T) {
	annotation := HeraBoardAnnotation{AnnotationID: "one", Type: "COMMENT", StartPath: "body", EndPath: "body", EndOffset: 4,
		SelectedTextHash: strings.Repeat("0", 64), Comment: "Review this"}
	for _, tc := range []struct {
		name  string
		edit  func(*HeraBoardAnnotation)
		valid bool
	}{
		{"comment", func(*HeraBoardAnnotation) {}, true},
		{"deletion", func(a *HeraBoardAnnotation) { a.Type = "DELETION"; a.Comment = "" }, true},
		{"large comment", func(a *HeraBoardAnnotation) { a.Comment = strings.Repeat("界", 1366) }, false},
		{"large context", func(a *HeraBoardAnnotation) { a.Prefix = strings.Repeat("x", 1025) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := annotation
			tc.edit(&a)
			testutil.Equal(t, ValidBoardAnnotationEnvelope([]HeraBoardAnnotation{a}), tc.valid)
		})
	}
}
