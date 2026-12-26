package board

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func sendBack(t *testing.T, s *takkStore, role int64, i *db.HeraBoardItem, actionID, note string, annotations ...db.HeraBoardAnnotation) db.HeraBoardFYIResult {
	t.Helper()
	results, err := s.FYIHeraBoardItems(role, []db.HeraBoardFYIAction{{
		ActionID: actionID, Action: "send_back", ItemID: i.ID, ExpectedUpdatedAt: i.UpdatedAt,
		Note: note, Annotations: annotations,
	}})
	testutil.NoError(t, err)
	testutil.Equal(t, len(results), 1)
	return results[0]
}

func postAction(t *testing.T, s *takkStore, role int64, subject string) *db.HeraBoardItem {
	t.Helper()
	blocking := true
	i, err := s.PostHeraBoardItemWithMetadata(role, "action", subject, "Run the deploy",
		db.HeraBoardMetadataPatch{Blocking: &blocking})
	testutil.NoError(t, err)
	return i
}

func inbox(t *testing.T, s *takkStore, role int64) []*db.HeraMessage {
	t.Helper()
	testutil.NoError(t, s.DrainNotices(t.Context()))
	messages, err := s.database.HeraInbox(role)
	testutil.NoError(t, err)
	ids := make([]int64, len(messages))
	for n, m := range messages {
		ids[n] = m.ID
	}
	_, err = s.database.MarkHeraMessagesRead(role, ids)
	testutil.NoError(t, err)
	return messages
}

func TestSendBackIsNeverDone(t *testing.T) {
	s, role := takkFixture(t)
	i := postAction(t, s, role, "Deploy")

	t.Run("a reason is required", func(t *testing.T) {
		testutil.Equal(t, sendBack(t, s, role, i, "empty", "  ").Outcome, "invalid")
	})

	quoted := fmt.Sprintf("%x", sha256.Sum256([]byte("Run")))
	result := sendBack(t, s, role, i, "back-1", "", db.HeraBoardAnnotation{
		AnnotationID: "a1", Type: "COMMENT", StartPath: "body", EndPath: "body",
		EndOffset: 3, SelectedTextHash: quoted, Comment: "I have no access.",
	})
	testutil.Equal(t, result.Outcome, "sent_back")

	items, err := s.ListHeraBoardItems(role, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 1)
	got := items[0]
	testutil.Equal(t, got.Resolved, false)
	testutil.Equal(t, got.SentBack != nil, true)
	testutil.Equal(t, got.SentBack.Reason(), "I have no access.")
	testutil.Equal(t, got.QuietForAttention(), true)
	testutil.Equal(t, got.AttentionUnread(), false)

	t.Run("counts keep the board", func(t *testing.T) {
		counts, err := s.HeraBoardOpenCounts()
		testutil.NoError(t, err)
		_, ok := counts[role]
		testutil.Equal(t, ok, true)
		testutil.Equal(t, counts[role].Returned, 1)
		testutil.Equal(t, counts[role].Actions, 0)
		snapshot, err := s.ArchiveBoardSnapshot()
		testutil.NoError(t, err)
		testutil.Contains(t, snapshot.Blocks[role], "action")
	})

	t.Run("notice carries an annotation-only reason", func(t *testing.T) {
		messages := inbox(t, s, role)
		testutil.Equal(t, len(messages), 1)
		body := messages[0].Body
		testutil.Contains(t, messages[0].Tldr, "NOT done")
		for _, want := range []string{"NOT done", "Run", "I have no access.", "outcome=\"dropped\"", "hera_board_update"} {
			testutil.Contains(t, body, want)
		}
	})

	t.Run("later comment is not still open", func(t *testing.T) {
		results, err := s.FYIHeraBoardItems(role, []db.HeraBoardFYIAction{{
			ActionID: "comment-1", Action: "comment", ItemID: got.ID, ExpectedUpdatedAt: got.UpdatedAt, Note: "Ask ops.",
		}})
		testutil.NoError(t, err)
		testutil.Equal(t, results[0].Outcome, "commented")
		messages := inbox(t, s, role)
		testutil.Equal(t, len(messages), 1)
		testutil.Contains(t, messages[0].Body, "still sent back, NOT done")
		testutil.Equal(t, strings.Contains(messages[0].Body, "(still open)"), false)
	})

	t.Run("defer is refused", func(t *testing.T) {
		current, err := s.ListHeraBoardItems(role, false)
		testutil.NoError(t, err)
		_, _, err = s.SetHeraBoardItemDeferred(role, i.ID, true, current[0].UpdatedAt)
		testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	})

	t.Run("resolve without outcome is refused", func(t *testing.T) {
		err := s.ResolveHeraBoardItem(role, i.ID, "agent", "")
		testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
		testutil.Contains(t, err.Error(), "dropped")
	})

	t.Run("an agent edit reopens it", func(t *testing.T) {
		updated, err := s.UpdateHeraBoardItem(role, i.ID, "action", "Deploy", "Ask ops to run the deploy")
		testutil.NoError(t, err)
		testutil.Nil(t, updated.SentBack)
		testutil.ErrorIs(t, s.ResolveHeraBoardWorkItem(role, i.ID, "dropped", ""), db.ErrHeraBoardInvalid)
	})

	t.Run("dropped withdraws it", func(t *testing.T) {
		current, err := s.ListHeraBoardItems(role, false)
		testutil.NoError(t, err)
		testutil.Equal(t, sendBack(t, s, role, current[0], "back-2", "Still no").Outcome, "sent_back")
		testutil.NoError(t, s.ResolveHeraBoardWorkItem(role, i.ID, "dropped", "Withdrawn"))
		testutil.NoError(t, s.ResolveHeraBoardWorkItem(role, i.ID, "dropped", "Withdrawn"))
		all, err := s.ListHeraBoardItems(role, true)
		testutil.NoError(t, err)
		testutil.Equal(t, all[0].Resolved, true)
		testutil.Equal(t, all[0].ResolutionChoice, "dropped")
	})
}

func TestArchiveDismissesSentBackAction(t *testing.T) {
	s, role := takkFixture(t)
	i := postAction(t, s, role, "Grant access")
	testutil.Equal(t, sendBack(t, s, role, i, "back", "No").Outcome, "sent_back")
	items, err := s.listRoleInContext(t.Context(), role, false)
	testutil.NoError(t, err)
	testutil.NoError(t, s.archiveItem(t.Context(), items[0]))
	wire, err := s.client.GetItem(t.Context(), i.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, wire.Outcome, "dismiss")
	all, err := s.ListHeraBoardItems(role, true)
	testutil.NoError(t, err)
	testutil.Equal(t, all[0].ResolutionChoice, "dropped")
}

func TestLifecycleNeverMarksASentBackActionDone(t *testing.T) {
	s, role := takkFixture(t)
	i := postAction(t, s, role, "Deploy")
	testutil.Equal(t, sendBack(t, s, role, i, "back", "no access").Outcome, "sent_back")
	// The caller listed the item before the send back and still asks for done.
	testutil.NoError(t, s.resolveLifecycleItem(t.Context(), role, i.ID, "done", "Task archived"))
	items, err := s.ListHeraBoardItems(role, true)
	testutil.NoError(t, err)
	testutil.Equal(t, items[0].Resolved, true)
	testutil.Equal(t, items[0].ResolutionChoice, "dropped")
}
