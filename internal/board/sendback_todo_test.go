package board

import (
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func postTodo(t *testing.T, s *takkStore, role int64, subject string) *db.HeraBoardItem {
	t.Helper()
	i, err := s.PostHeraBoardItem(role, "todo", subject, "Write it up")
	testutil.NoError(t, err)
	return i
}

// sentBackTodo returns a fresh todo the human has sent back.
func sentBackTodo(t *testing.T, s *takkStore, role int64, subject string) *db.HeraBoardItem {
	t.Helper()
	i := postTodo(t, s, role, subject)
	result := sendBack(t, s, role, i, "back-"+subject, "Not this week")
	testutil.Equal(t, result.Outcome, "sent_back")
	return result.Item
}

func boardItem(t *testing.T, s *takkStore, role, id int64) *db.HeraBoardItem {
	t.Helper()
	items, err := s.ListHeraBoardItems(role, true)
	testutil.NoError(t, err)
	for _, i := range items {
		if i.ID == id {
			return i
		}
	}
	t.Fatalf("item %d not listed", id)
	return nil
}

func TestSentBackTodoIsNeverDone(t *testing.T) {
	s, role := takkFixture(t)
	i := sentBackTodo(t, s, role, "story")
	testutil.Equal(t, i.Resolved, false)
	testutil.Nil(t, i.StartedAt)
	testutil.Equal(t, i.SentBack.Reason(), "Not this week")

	t.Run("notice", func(t *testing.T) {
		messages := inbox(t, s, role)
		testutil.Equal(t, len(messages), 1)
		testutil.Contains(t, messages[0].Tldr, "SENT BACK todo")
		for _, want := range []string{"not started", "NOT done", "Not this week", "outcome=\"dropped\"", "hera_board_update"} {
			testutil.Contains(t, messages[0].Body, want)
		}
	})

	t.Run("counted as returned, and the board stays", func(t *testing.T) {
		counts, err := s.HeraBoardOpenCounts()
		testutil.NoError(t, err)
		testutil.Equal(t, counts[role].Returned, 1)
		testutil.Equal(t, counts[role].Todos, 0)
		snapshot, err := s.ArchiveBoardSnapshot()
		testutil.NoError(t, err)
		testutil.Contains(t, snapshot.Blocks[role], "todo")
	})

	t.Run("resolve without outcome is refused", func(t *testing.T) {
		err := s.ResolveHeraBoardItem(role, i.ID, "agent", "")
		testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
		testutil.Contains(t, err.Error(), "dropped")
		testutil.Equal(t, boardItem(t, s, role, i.ID).Resolved, false)
	})

	t.Run("defer is refused", func(t *testing.T) {
		_, _, err := s.SetHeraBoardItemDeferred(role, i.ID, true, boardItem(t, s, role, i.ID).UpdatedAt)
		testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	})

	t.Run("dropped withdraws it", func(t *testing.T) {
		testutil.NoError(t, s.ResolveHeraBoardWorkItem(role, i.ID, "dropped", "Withdrawn"))
		testutil.NoError(t, s.ResolveHeraBoardWorkItem(role, i.ID, "dropped", "Withdrawn"))
		got := boardItem(t, s, role, i.ID)
		testutil.Equal(t, got.Resolved, true)
		testutil.Equal(t, got.ResolutionChoice, "dropped")
	})
}

func TestSentBackTodoCanStillBeWorked(t *testing.T) {
	s, role := takkFixture(t)

	t.Run("an agent edit reopens it", func(t *testing.T) {
		i := sentBackTodo(t, s, role, "rewrite")
		updated, err := s.UpdateHeraBoardItem(role, i.ID, "todo", "rewrite", "A smaller story")
		testutil.NoError(t, err)
		testutil.Nil(t, updated.SentBack)
	})

	t.Run("done with an explicit outcome", func(t *testing.T) {
		i := sentBackTodo(t, s, role, "did-it-anyway")
		testutil.NoError(t, s.ResolveHeraBoardWorkItem(role, i.ID, "done", ""))
		testutil.Equal(t, boardItem(t, s, role, i.ID).ResolutionChoice, "done")
	})

	for _, action := range []string{"start", "done", "dropped"} {
		t.Run("human "+action, func(t *testing.T) {
			i := sentBackTodo(t, s, role, "human-"+action)
			results, err := s.FYIHeraBoardItems(role, []db.HeraBoardFYIAction{{
				ActionID: "human-" + action, Action: action, ItemID: i.ID, ExpectedUpdatedAt: i.UpdatedAt,
			}})
			testutil.NoError(t, err)
			got := boardItem(t, s, role, i.ID)
			testutil.Nil(t, got.SentBack)
			if action == "start" {
				testutil.Equal(t, results[0].Outcome, "started")
				testutil.Equal(t, got.StartedAt != nil, true)
				return
			}
			testutil.Equal(t, got.ResolutionChoice, action)
		})
	}

	t.Run("a started todo cannot be sent back", func(t *testing.T) {
		i := postTodo(t, s, role, "running")
		results, err := s.FYIHeraBoardItems(role, []db.HeraBoardFYIAction{{
			ActionID: "go", Action: "start", ItemID: i.ID, ExpectedUpdatedAt: i.UpdatedAt,
		}})
		testutil.NoError(t, err)
		testutil.Equal(t, sendBack(t, s, role, results[0].Item, "late", "no").Outcome, "invalid")
	})

	t.Run("task archive never records it done", func(t *testing.T) {
		i := sentBackTodo(t, s, role, "archived")
		testutil.NoError(t, s.archiveItem(t.Context(), i))
		testutil.Equal(t, boardItem(t, s, role, i.ID).ResolutionChoice, "dropped")
	})

	t.Run("a dismissed todo reads as dropped", func(t *testing.T) {
		i := sentBackTodo(t, s, role, "dismissed")
		testutil.NoError(t, s.resolveLifecycleItem(t.Context(), role, i.ID, "dismiss", "Replaced"))
		testutil.Equal(t, boardItem(t, s, role, i.ID).ResolutionChoice, "dropped")
	})
}
