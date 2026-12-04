package board

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func exerciseFeedbackOutcomes(t *testing.T, s Store, database *db.DB, role int64) {
	t.Helper()
	const subject = "Ship the patch?"
	decision, err := s.PostHeraBoardItem(role, "decision", subject, "")
	testutil.NoError(t, err)
	fyi, err := s.PostHeraBoardItem(role, "fyi", "Review this", "Details")
	testutil.NoError(t, err)
	secondRole := coordinator(t, database, "second")
	_, err = s.PostHeraBoardItem(secondRole, "fyi", "Owned separately", "")
	testutil.NoError(t, err)
	_, _, err = s.SetHeraBoardItemRead(secondRole, fyi.ID, true, fyi.UpdatedAt)
	testutil.ErrorIs(t, err, db.ErrHeraBoardNotFound)

	for _, tt := range []struct {
		name, actionID, action, choice, note, outcome string
		id                                            int64
		revision                                      time.Time
	}{
		{name: "missing", id: 1000, revision: decision.UpdatedAt, outcome: "not_found"},
		{name: "wrong kind", id: fyi.ID, revision: fyi.UpdatedAt, outcome: "not_found"},
		{name: "invalid ID", id: decision.ID, actionID: "invalid id", revision: decision.UpdatedAt, outcome: "invalid"},
		{name: "no revision", id: decision.ID, choice: "other", note: "Yes", outcome: "invalid"},
		{name: "stale", id: decision.ID, revision: decision.UpdatedAt.Add(-time.Second), choice: "other", note: "Yes", outcome: "conflict"},
		{name: "bad choice", id: decision.ID, revision: decision.UpdatedAt, choice: "unknown", outcome: "invalid"},
		{name: "legacy answer", id: decision.ID, revision: decision.UpdatedAt, choice: "other", note: "Yes", outcome: "resolved"},
		{name: "legacy replay", id: decision.ID, revision: decision.UpdatedAt, choice: "other", note: "Yes", outcome: "already_resolved"},
		{name: "closed comment", id: decision.ID, actionID: "closed", action: "comment", revision: decision.UpdatedAt, note: "Another thing", outcome: "invalid"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result, err := s.AnswerHeraBoardItems(role, []db.HeraBoardAnswer{{
				ActionID: tt.actionID, Action: tt.action, Choice: tt.choice, Note: tt.note,
				ItemID: tt.id, ExpectedUpdatedAt: tt.revision,
			}})
			testutil.NoError(t, err)
			testutil.Equal(t, result[0].Outcome, tt.outcome)
		})
	}

	quoted := fmt.Sprintf("%x", sha256.Sum256([]byte("Details")))
	annotation := db.HeraBoardAnnotation{
		AnnotationID: "review-1", Type: "COMMENT", StartPath: "body", EndPath: "body",
		StartOffset: 0, EndOffset: 7, SelectedTextHash: quoted, Comment: "Please clarify.",
	}
	feedback, err := s.FYIHeraBoardItems(role, []db.HeraBoardFYIAction{{
		ActionID: "annotate", Action: "comment", ItemID: fyi.ID, ExpectedUpdatedAt: fyi.UpdatedAt,
		Annotations: []db.HeraBoardAnnotation{annotation},
	}})
	testutil.NoError(t, err)
	if len(feedback) != 1 || len(feedback[0].AnnotationOutcomes) != 1 {
		t.Fatalf("missing annotated response: %+v", feedback)
	}
	testutil.Equal(t, feedback[0].Outcome, "commented")
	testutil.Equal(t, feedback[0].AnnotationOutcomes[0].Outcome, "accepted")
	r, err := s.HeraBoardFYIReceipt(role, "annotate")
	if err != nil {
		t.Fatal(err)
	}
	testutil.Equal(t, r.Annotations[0].Quote, "Details")
	if takk, ok := s.(*takkStore); ok {
		testutil.NoError(t, takk.DrainNotices(t.Context()))
	}
	messages, err := database.HeraInbox(role)
	testutil.NoError(t, err)
	testutil.Equal(t, len(messages), 2)
	matches := 0
	for _, m := range messages {
		if strings.Contains(m.Body, "Please clarify.") {
			matches++
		}
	}
	testutil.Equal(t, matches, 1)
}

func exerciseHistoryAndClosedMutations(t *testing.T, s Store, role int64) {
	t.Helper()
	var oldest *db.HeraBoardItem
	for n := 0; n < 10; n++ {
		i, err := s.PostHeraBoardItem(role, "fyi", fmt.Sprintf("History %d", n), "")
		testutil.NoError(t, err)
		if oldest == nil {
			oldest = i
		}
		testutil.NoError(t, s.ResolveHeraBoardItem(role, i.ID, "agent", "Filed"))
	}
	testutil.ErrorIs(t, s.ReadHeraBoardItem(role, oldest.ID), db.ErrHeraBoardNotFound)
	_, _, err := s.DismissHeraBoardItem(role, oldest.ID, oldest.UpdatedAt, "Try again")
	testutil.ErrorIs(t, err, db.ErrHeraBoardResolved)
	_, err = s.UpdateHeraBoardItem(role, oldest.ID, "fyi", "Different", "")
	testutil.ErrorIs(t, err, db.ErrHeraBoardNotFound)

	history, err := s.ListHeraBoardItemsForTUI(role)
	testutil.NoError(t, err)
	testutil.Equal(t, len(history), 8)
	testutil.Equal(t, history[0].ID, oldest.ID+2)
	decide, err := s.ListHeraBoardDecideItems(role, true)
	testutil.NoError(t, err)
	testutil.Equal(t, len(decide), 0)
}

func exerciseInvalidWrites(t *testing.T, s Store, role int64) {
	t.Helper()
	i, err := s.PostHeraBoardItem(role, "decision", "Keep this open", "")
	testutil.NoError(t, err)
	_, err = s.UpdateHeraBoardItem(role, 0, "fyi", i.Subject, "")
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	_, err = s.UpdateHeraBoardItem(role, i.ID, db.HeraBoardKindTask, i.Subject, "")
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	_, _, err = s.DismissHeraBoardItem(role, i.ID, i.UpdatedAt.Add(-time.Second), "")
	testutil.ErrorIs(t, err, db.ErrHeraBoardConflict)
	testutil.ErrorIs(t, s.ResolveHeraBoardItem(role, i.ID, "worker", ""), db.ErrHeraBoardInvalid)
	testutil.ErrorIs(t, s.ResolveHeraBoardWorkItem(role, i.ID, "done", ""), db.ErrHeraBoardInvalid)
	testutil.ErrorIs(t, s.ResolveHeraBoardWorkItem(role, i.ID, "", ""), db.ErrHeraBoardInvalid)
	_, err = s.PostHeraTaskBoardItem("absent", "fyi", "", "", db.HeraBoardMetadataPatch{})
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	_, err = s.PostHeraTaskBoardItem("absent", "action", "Missing blocking flag", "", db.HeraBoardMetadataPatch{})
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	_, err = s.PostHeraTaskBoardItem("absent", "fyi", "No owner", "", db.HeraBoardMetadataPatch{})
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	_, _, _, err = s.PromoteHeraTaskBoard("absent", "unused", "", "coord", "")
	testutil.ErrorIs(t, err, db.ErrHeraNotFound)
	_, err = s.HeraBoardFYIReceipt(1234, "missing")
	testutil.ErrorIs(t, err, db.ErrHeraBoardNotFound)
	items, err := s.ListHeraBoardItems(role, false)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, items, []*db.HeraBoardItem{i})
}
