package db

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardFeedbackSummariesKeepRecoveryLinks(t *testing.T) {
	decision := &HeraBoardItem{ID: 1, Kind: "decision", Subject: "Choose a plan", Structured: decisionFixture()}
	decision.Structured.Recommended = decision.Structured.Options[0].ID
	choice := decision.Structured.Options[0]
	testutil.Equal(t, BoardDecisionChoiceLabel(decision, choice.ID, ""), choice.Label+" (the recommendation)")
	testutil.Equal(t, BoardDecisionChoiceLabel(decision, "other", "Alternative"), "Something else")
	testutil.Equal(t, BoardDecisionChoiceLabel(decision, "invalid", ""), "")
	long := strings.Repeat("界", 26000)
	for _, tc := range []struct {
		name, actionID, pointer string
	}{
		{"legacy note", "", "full note on board item #1"},
		{"durable receipt", "answer-1", "/board/fyi-actions/answer-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, tldr, err := RenderBoardDecisionSummary(8, []BoardDecisionFeedback{{Item: decision, ChoiceLabel: choice.Label, ActionID: tc.actionID, Note: long}}, []string{"#9"}, nil)
			testutil.NoError(t, err)
			testutil.Equal(t, tldr, "Aaron answered 1 board decisions")
			testutil.True(t, utf8.ValidString(out) && len(out) <= 64<<10)
			testutil.Contains(t, out, tc.pointer)
			testutil.Contains(t, out, "Still open: #9")
		})
	}
	comment := BoardDecisionFeedback{Item: decision, Action: "comment", ActionID: "edit", Annotations: []HeraBoardAnnotation{
		{AnnotationID: "replace", Type: "DELETION", Quote: "old prose"}, {AnnotationID: "keep", Type: "COMMENT", Quote: "new prose", Comment: strings.Repeat("界", 20000)},
	}}
	out, _, err := RenderBoardDecisionSummary(8, []BoardDecisionFeedback{comment}, nil, []string{"#4"})
	testutil.NoError(t, err)
	testutil.Contains(t, out, "State: open; comment only")
	testutil.Contains(t, out, "old prose")
	testutil.Contains(t, out, "/board/fyi-actions/edit")
	testutil.True(t, utf8.ValidString(out) && len(out) <= 64<<10)
	_, _, err = RenderBoardDecisionSummary(8, []BoardDecisionFeedback{comment}, []string{long}, nil)
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)

	first := &HeraBoardFYIActionReceipt{HeraBoardFYIAction: HeraBoardFYIAction{ItemID: 4, ActionID: "closed", Action: "comment_and_dismiss", Note: long}, Item: &HeraBoardItem{ID: 4, Kind: "fyi", Subject: "Closed notice"}}
	second := &HeraBoardFYIActionReceipt{HeraBoardFYIAction: HeraBoardFYIAction{ItemID: 5, ActionID: "open", Action: "comment", Annotations: comment.Annotations}, Item: &HeraBoardItem{ID: 5, Kind: "fyi", Subject: "Open notice"}}
	out, tldr, err := RenderBoardFYISummary(8, []*HeraBoardFYIActionReceipt{second, first}, []string{"#9"}, []string{"#5"})
	testutil.NoError(t, err)
	testutil.Contains(t, tldr, "commented on 2 FYIs")
	testutil.True(t, strings.Index(out, "Closed notice") < strings.Index(out, "Open notice"))
	testutil.Contains(t, out, "#4 Closed notice\n  State: already resolved; comment and dismiss")
	testutil.Contains(t, out, "#5 Open notice\n  State: open; comment only")
	testutil.Contains(t, out, "/board/fyi-actions/closed")
	testutil.Contains(t, out, "/board/fyi-actions/open")
	testutil.True(t, utf8.ValidString(out) && len(out) <= 64<<10)
	_, _, err = RenderBoardFYISummary(8, []*HeraBoardFYIActionReceipt{first}, []string{long}, nil)
	testutil.ErrorIs(t, err, ErrHeraBoardInvalid)

	for _, kind := range []string{"decision", "action", "todo", "fyi"} {
		for _, outcome := range []string{"done", "dropped", "start"} {
			t.Run(kind+"/"+outcome, func(t *testing.T) {
				item := &HeraBoardItem{ID: 11, Kind: kind, Subject: "Release"}
				body, _ := RenderBoardWorkNotice(item, outcome, "Approved")
				testutil.Contains(t, body, "Approved")
				testutil.Contains(t, body, "#11")
			})
		}
	}
	body, tldr := RenderBoardDroppedDecision(decision, "Wait for legal")
	testutil.Contains(t, body, "Wait for legal")
	testutil.Contains(t, tldr, "dropped board decision #1")
	testutil.ErrorIs(t, CheckFYIEnvelope(nil), ErrHeraBoardInvalid)
	firstAction := HeraBoardFYIAction{ActionID: "a_1", ItemID: 1, Action: "comment", Note: "Keep it"}
	testutil.NoError(t, CheckFYIEnvelope([]HeraBoardFYIAction{firstAction}))
	for _, bad := range []HeraBoardFYIAction{
		{ActionID: "a_1", ItemID: 2}, {ActionID: "different", ItemID: 1}, {ActionID: "bad id", ItemID: 2},
		{ActionID: "dismiss", ItemID: 3, Action: "dismiss", Note: "new feedback"},
	} {
		testutil.ErrorIs(t, CheckFYIEnvelope([]HeraBoardFYIAction{firstAction, bad}), ErrHeraBoardInvalid)
	}
}
