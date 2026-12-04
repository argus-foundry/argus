package board

import (
	"cmp"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
	"github.com/argus-foundry/takk/embed"
)

func embeddedClient(t *testing.T, wrap ...func(http.Handler) http.Handler) (*client.Client, *httptest.Server) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	listener, token := embeddedService(t, wrap...)
	conn, err := client.New(listener.URL, token, listener.Client())
	testutil.NoError(t, err)
	return conn, listener
}

func embeddedService(t *testing.T, wrap ...func(http.Handler) http.Handler) (*httptest.Server, string) {
	t.Helper()
	server, err := embed.New(t.Context(), embed.Options{DataDir: t.TempDir()})
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, server.Close()) })
	auth, err := server.Bootstrap(t.Context(), embed.BootstrapOptions{
		AdministratorID: administrator, HumanID: humanPrincipal, HumanName: "Aaron",
	})
	testutil.NoError(t, err)
	var handler http.Handler = server
	for _, h := range wrap {
		handler = h(handler)
	}
	listener := httptest.NewServer(handler)
	t.Cleanup(listener.Close)
	return listener, auth.AdministratorToken
}

func coordinator(t *testing.T, database *db.DB, name string) int64 {
	t.Helper()
	orch, err := database.CreateHeraOrchestrator(name, "")
	testutil.NoError(t, err)
	role, err := database.CreateHeraRole(db.CreateHeraRoleInput{
		OrchestratorID: orch.ID, Name: "coord", Kind: db.HeraKindCoordinator,
	})
	testutil.NoError(t, err)
	return role.ID
}

func TestStoreContract(t *testing.T) {
	var sqliteSummaries []db.HeraMessage
	for _, backend := range []string{"sqlite", "takk"} {
		t.Run(backend, func(t *testing.T) {
			database, err := db.OpenInMemory()
			testutil.NoError(t, err)
			t.Cleanup(func() { testutil.NoError(t, database.Close()) })
			var s Store = sqliteStore{database}
			if backend == "takk" {
				conn, _ := embeddedClient(t)
				s, err = NewTakkStore(t.Context(), database, conn, humanPrincipal)
				testutil.NoError(t, err)
			}
			role := coordinator(t, database, "team")
			exerciseAttention(t, s, role)
			exerciseWork(t, s, role)
			exerciseTasks(t, s, role)
			exerciseSoloBoard(t, s, database)
			summaries := exerciseResponses(t, s, database, coordinator(t, database, "feedback"))
			if backend == "sqlite" {
				sqliteSummaries = summaries
			} else if sqliteSummaries != nil {
				testutil.DeepEqual(t, summaries, sqliteSummaries)
			}
			exerciseAuthoredRevisions(t, s, role)
			exerciseValidation(t, s, role)
			exerciseFeedbackOutcomes(t, s, database, coordinator(t, database, "annotated feedback"))
			exerciseHistoryAndClosedMutations(t, s, coordinator(t, database, "history"))
			exerciseInvalidWrites(t, s, coordinator(t, database, "invalid writes"))
			exerciseArchivedTeam(t, s, database, coordinator(t, database, "archived"))
			exerciseBoardEvents(t, s, database, coordinator(t, database, "events"))
		})
	}
}

func exerciseWork(t *testing.T, s Store, role int64) {
	t.Helper()
	trigger := "after release"
	todo, err := s.PostHeraBoardItemWithMetadata(role, "todo", "Document", "", db.HeraBoardMetadataPatch{Trigger: &trigger})
	testutil.NoError(t, err)
	testutil.Equal(t, todo.TriggerPending, true)
	ready := false
	newTodo, err := s.UpdateHeraBoardItemWithMetadata(role, todo.ID, "todo", todo.Subject, todo.Body, db.HeraBoardMetadataPatch{TriggerPending: &ready})
	testutil.NoError(t, err)
	testutil.Equal(t, newTodo.TriggerPending, false)
	testutil.Equal(t, newTodo.UpdatedAt.Equal(todo.UpdatedAt), true)
	testutil.NoError(t, s.ResolveHeraBoardWorkItem(role, todo.ID, "dropped", "Moved to the release plan"))
	testutil.NoError(t, s.ResolveHeraBoardWorkItem(role, todo.ID, "dropped", "Moved to the release plan"))
	testutil.ErrorIs(t, s.ResolveHeraBoardWorkItem(role, todo.ID, "done", ""), db.ErrHeraBoardResolved)
	history, err := s.ListHeraBoardItemsForTUI(role)
	testutil.NoError(t, err)
	last := history[len(history)-1]
	testutil.Equal(t, last.ID, todo.ID)
	testutil.Equal(t, last.ResolvedBy, "agent")
	testutil.Equal(t, last.ResolutionChoice, "dropped")
}

func exerciseTasks(t *testing.T, s Store, role int64) {
	t.Helper()
	state := db.HeraBoardTaskReadyToRelease
	url := "https://github.com/argus-foundry/argus/pull/1"
	patch := db.HeraBoardMetadataPatch{Task: &db.HeraBoardTaskPatch{State: &state, PRURL: db.HeraBoardTaskField[string]{Set: true, Value: &url}}}
	task, err := s.PostHeraBoardItemWithMetadata(role, db.HeraBoardKindTask, "Release", "", patch)
	testutil.NoError(t, err)
	testutil.Equal(t, task.Task.State, state)
	testutil.Equal(t, task.Task.EffectiveState, db.HeraBoardTaskInProgress)
	testutil.Equal(t, task.Task.Evidence.PRURL, url)
	testutil.Equal(t, task.AttentionUnread(), false)
	tasks, err := s.ListOpenHeraBoardTasks()
	testutil.NoError(t, err)
	testutil.Equal(t, len(tasks), 1)
	testutil.Equal(t, tasks[0].ID, task.ID)
	testutil.Equal(t, CompareHeraBoardTasks(tasks[0], task), 0)
	testutil.ErrorIs(t, s.ResolveHeraBoardWorkItem(role, task.ID, "done", ""), db.ErrHeraBoardInvalid)
	testutil.ErrorIs(t, s.ReadHeraBoardItem(role, task.ID), db.ErrHeraBoardInvalid)
	sample, err := s.ReadHeraBoardTaskWork(role, db.HeraBoardTaskWorkLink{Kind: db.HeraBoardTaskLinkRole, ID: 99999})
	testutil.NoError(t, err)
	testutil.Equal(t, sample.WorkAvailability, "missing")

	sample.PR = &db.HeraBoardTaskPRObservation{
		URL: url, State: "open", HeadSHA: "head", CIState: "passing", Available: true, ObservedAt: time.Now().UTC(),
	}
	edited, err := s.UpdateHeraBoardItem(role, task.ID, task.Kind, "Release after review", task.Body)
	testutil.NoError(t, err)
	changed, err := s.UpdateHeraBoardTaskEvidence(task, sample)
	testutil.NoError(t, err)
	testutil.Equal(t, changed, false)
	tasks, err = s.ListOpenHeraBoardTasks()
	testutil.NoError(t, err)
	testutil.Equal(t, tasks[0].Task.Evidence.PRAvailable, false)
	task = edited
	changed, err = s.UpdateHeraBoardTaskEvidence(task, sample)
	testutil.NoError(t, err)
	testutil.Equal(t, changed, true)
	changed, err = s.UpdateHeraBoardTaskEvidence(task, sample)
	testutil.NoError(t, err)
	testutil.Equal(t, changed, false)
	tasks, err = s.ListOpenHeraBoardTasks()
	testutil.NoError(t, err)
	testutil.Equal(t, tasks[0].UpdatedAt.Equal(task.UpdatedAt), true)
	testutil.Equal(t, tasks[0].Task.EffectiveState, state)
	sample.PR.State, sample.PR.ObservedAt = "merged", sample.PR.ObservedAt.Add(time.Nanosecond)
	changed, err = s.UpdateHeraBoardTaskEvidence(tasks[0], sample)
	testutil.NoError(t, err)
	testutil.Equal(t, changed, true)
	testutil.NoError(t, s.ResolveHeraBoardWorkItem(role, task.ID, "done", "Released"))
	tasks, err = s.ListOpenHeraBoardTasks()
	testutil.NoError(t, err)
	testutil.Equal(t, len(tasks), 0)
	visible, err := s.ListHeraBoardDecideItems(role, true)
	testutil.NoError(t, err)
	finished := visible[len(visible)-1]
	testutil.Equal(t, finished.ID, task.ID)
	testutil.Equal(t, finished.Task.State, db.HeraBoardTaskDone)
	testutil.Equal(t, finished.ResolvedBy, "agent")
}

func exerciseResponses(t *testing.T, s Store, database *db.DB, role int64) []db.HeraMessage {
	t.Helper()
	decision, err := s.PostHeraBoardItem(role, "decision", "Release?", "")
	testutil.NoError(t, err)
	other, err := s.PostHeraBoardItem(role, "decision", "Another decision", "")
	testutil.NoError(t, err)
	fyi, err := s.PostHeraBoardItem(role, "fyi", "Current status", "")
	testutil.NoError(t, err)
	todo, err := s.PostHeraBoardItem(role, "todo", "Follow up", "")
	testutil.NoError(t, err)
	blocking := false
	action, err := s.PostHeraBoardItemWithMetadata(role, "action", "Send update", "", db.HeraBoardMetadataPatch{Blocking: &blocking})
	testutil.NoError(t, err)

	batch := []db.HeraBoardAnswer{
		{ActionID: "comment-decision", ItemID: other.ID, ExpectedUpdatedAt: other.UpdatedAt, Action: "comment", Note: "Please add detail."},
		{ActionID: "answer-decision", ItemID: decision.ID, ExpectedUpdatedAt: decision.UpdatedAt, Choice: "other", Note: "Ship it."},
	}
	result, err := s.AnswerHeraBoardItems(role, batch)
	testutil.NoError(t, err)
	testutil.Equal(t, result[0].ItemID, decision.ID)
	testutil.Equal(t, result[0].Outcome, "resolved")
	testutil.Equal(t, result[0].Item.ResolvedBy, "human")
	testutil.Equal(t, result[1].Outcome, "commented")
	replay, err := s.AnswerHeraBoardItems(role, batch)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, replay, result)
	if takk, ok := s.(*takkStore); ok {
		testutil.NoError(t, takk.DrainNotices(t.Context()))
	}

	feedback := []db.HeraBoardFYIAction{
		{ActionID: "comment-fyi", ItemID: fyi.ID, ExpectedUpdatedAt: fyi.UpdatedAt, Action: "comment_and_dismiss", Note: "Thanks."},
		{ActionID: "start-todo", ItemID: todo.ID, ExpectedUpdatedAt: todo.UpdatedAt, Action: "start", Note: "Go ahead."},
	}
	fyiResults, err := s.FYIHeraBoardItems(role, feedback)
	testutil.NoError(t, err)
	testutil.Equal(t, fyiResults[0].Outcome, "resolved")
	testutil.Equal(t, fyiResults[1].Outcome, "started")
	testutil.Equal(t, fyiResults[1].Item.StartedAt != nil, true)
	receipt, err := s.HeraBoardFYIReceipt(role, "comment-fyi")
	testutil.NoError(t, err)
	testutil.Equal(t, receipt.ExpectedUpdatedAt.Equal(fyi.UpdatedAt), true)
	testutil.Equal(t, receipt.Note, "Thanks.")
	fyiReplay, err := s.FYIHeraBoardItems(role, feedback)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, fyiReplay, fyiResults)
	feedback[0].Note = "Different payload."
	rejected, err := s.FYIHeraBoardItems(role, feedback[:1])
	testutil.NoError(t, err)
	testutil.Equal(t, rejected[0].Outcome, "invalid")

	// Preserve the open-ID snapshot at each committed response batch.
	if takk, ok := s.(*takkStore); ok {
		testutil.NoError(t, takk.DrainNotices(t.Context()))
	}
	workFeedback, err := s.FYIHeraBoardItems(role, []db.HeraBoardFYIAction{
		{ActionID: "comment-todo", ItemID: todo.ID, ExpectedUpdatedAt: fyiResults[1].Item.UpdatedAt, Action: "comment", Note: "Keep this open."},
		{ActionID: "complete-action", ItemID: action.ID, ExpectedUpdatedAt: action.UpdatedAt, Action: "done", Note: "Sent."},
	})
	testutil.NoError(t, err)
	testutil.Equal(t, workFeedback[0].Outcome, "commented")
	testutil.Equal(t, workFeedback[1].Outcome, "resolved")
	testutil.NoError(t, s.ResolveHeraBoardWorkItem(role, todo.ID, "dropped", "Assigned elsewhere."))
	dismissed, unread, err := s.DismissHeraBoardItem(role, other.ID, other.UpdatedAt, "No longer needed.")
	testutil.NoError(t, err)
	testutil.Equal(t, dismissed.ResolutionChoice, "")
	testutil.Equal(t, dismissed.ResolvedBy, "human")
	testutil.Equal(t, unread, 0)
	_, _, err = s.DismissHeraBoardItem(role, other.ID, other.UpdatedAt, "No longer needed.")
	testutil.NoError(t, err)
	_, _, err = s.DismissHeraBoardItem(role, other.ID, other.UpdatedAt, "Different dismissal.")
	testutil.ErrorIs(t, err, db.ErrHeraBoardResolved)
	if takk, ok := s.(*takkStore); ok {
		testutil.NoError(t, takk.DrainNotices(t.Context()))
	}
	messages, err := database.HeraInbox(role)
	testutil.NoError(t, err)
	testutil.Equal(t, len(messages), 7)
	slices.SortFunc(messages, func(a, b *db.HeraMessage) int { return cmp.Compare(a.ID, b.ID) })
	testutil.Equal(t, messages[0].Tldr, "Aaron answered 1 board decisions; commented on 1 open decisions")
	testutil.Equal(t, messages[1].Tldr, "Aaron said start todo #"+strconv.FormatInt(todo.ID, 10))
	testutil.Equal(t, messages[2].Tldr, "Aaron (board) commented on 1 FYIs")
	testutil.Equal(t, messages[3].Tldr, "Aaron (board) commented on todo #"+strconv.FormatInt(todo.ID, 10))
	testutil.Equal(t, messages[4].Tldr, "Aaron (board) done action #"+strconv.FormatInt(action.ID, 10))
	testutil.Equal(t, messages[5].Tldr, "Coordinator dropped board todo #"+strconv.FormatInt(todo.ID, 10))
	testutil.Equal(t, messages[6].Tldr, "Aaron dropped board decision #"+strconv.FormatInt(other.ID, 10))
	summaries := make([]db.HeraMessage, len(messages))
	for n, m := range messages {
		summaries[n] = db.HeraMessage{Body: m.Body, Tldr: m.Tldr, FromRoleID: m.FromRoleID, ToRoleID: m.ToRoleID}
	}
	return summaries
}

func exerciseValidation(t *testing.T, s Store, role int64) {
	t.Helper()
	const missing = 987654
	items, err := s.ListHeraBoardItems(missing, true)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 0)
	_, err = s.PostHeraBoardItem(missing, "decision", "Missing owner", "")
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	_, err = s.PostHeraBoardItem(role, "action", "Missing blocking flag", "")
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	_, err = s.PostHeraBoardItem(role, "fyi", " ", "")
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	testutil.ErrorIs(t, s.ReadHeraBoardItem(role, missing), db.ErrHeraBoardNotFound)
	testutil.NoError(t, s.ReadHeraBoardItemAt(role, missing, time.Now()))
	_, _, err = s.SetHeraBoardItemRead(role, missing, true, time.Time{})
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	_, _, err = s.SetHeraBoardItemDeferred(role, missing, true, time.Now())
	testutil.ErrorIs(t, err, db.ErrHeraBoardNotFound)
	_, _, err = s.DismissHeraBoardItem(role, missing, time.Time{}, "")
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	_, err = s.HeraBoardFYIReceipt(role, "missing")
	testutil.ErrorIs(t, err, db.ErrHeraBoardNotFound)
	_, err = s.FYIHeraBoardItems(role, nil)
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	_, err = s.AnswerHeraBoardItems(role, nil)
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	_, err = s.UpdateHeraBoardTaskEvidence(nil, db.HeraBoardTaskObservation{})
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
}

func exerciseAuthoredRevisions(t *testing.T, s Store, role int64) {
	t.Helper()
	i, err := s.PostOrRefreshHeraBoardItem(role, "fyi", "Recurring", "Same body")
	testutil.NoError(t, err)
	testutil.NoError(t, s.ReadHeraBoardItem(role, i.ID))
	refreshed, err := s.PostOrRefreshHeraBoardItem(role, "fyi", i.Subject, i.Body)
	testutil.NoError(t, err)
	testutil.Equal(t, refreshed.ID, i.ID)
	testutil.Equal(t, refreshed.UpdatedAt.After(i.UpdatedAt), true)
	testutil.Equal(t, refreshed.Read, false)
	asDecision, err := s.UpdateHeraBoardItem(role, i.ID, "decision", "Now a decision", "")
	testutil.NoError(t, err)
	testutil.Equal(t, asDecision.ID, i.ID)
	testutil.Equal(t, asDecision.Kind, "decision")
	longNote := strings.Repeat("a", 64*1024)
	testutil.NoError(t, s.ResolveHeraBoardItem(role, i.ID, "agent", longNote))
	items, err := s.ListHeraBoardItems(role, true)
	testutil.NoError(t, err)
	found := false
	for _, item := range items {
		if item.ID == i.ID {
			testutil.Equal(t, item.ResolutionNote, longNote)
			found = true
			break
		}
	}
	testutil.Equal(t, found, true)
}

func exerciseSoloBoard(t *testing.T, s Store, database *db.DB) {
	t.Helper()
	testutil.NoError(t, database.Add(&model.Task{ID: "solo", Name: "Standalone", Status: model.StatusInProgress}))
	i, err := s.PostHeraTaskBoardItem("solo", "fyi", "Solo note", "", db.HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	binding, err := s.HeraTaskBoard("solo")
	testutil.NoError(t, err)
	testutil.Equal(t, binding.RoleID, i.RoleID)
	owners, err := s.ListHeraTaskBoardOwners()
	testutil.NoError(t, err)
	testutil.Equal(t, len(owners), 1)
	testutil.Equal(t, owners[0].RoleID, binding.RoleID)
	solo, err := s.IsHeraTaskBoardTarget(binding.OrchestratorID, true)
	testutil.NoError(t, err)
	testutil.Equal(t, solo, true)
	var boardID int64
	if takk, ok := s.(*takkStore); ok {
		board, err := takk.roleBoard(t.Context(), binding.RoleID, false)
		testutil.NoError(t, err)
		testutil.Equal(t, board.ExternalKey, roleKey(binding.RoleID, true))
		boardID = board.ID
	}
	_, role, _, err := s.PromoteHeraTaskBoard("solo", "new-team", "", "coord", "")
	testutil.NoError(t, err)
	testutil.Equal(t, role.ID, binding.RoleID)
	if takk, ok := s.(*takkStore); ok {
		board, err := takk.client.GetBoard(t.Context(), boardID)
		testutil.NoError(t, err)
		testutil.Equal(t, board.ExternalKey, roleKey(role.ID, false))
	}
	items, err := s.ListHeraBoardDecideItems(role.ID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 1)
	testutil.Equal(t, items[0].ID, i.ID)
	inbox, err := s.HeraTaskBoardInbox("solo")
	testutil.NoError(t, err)
	testutil.Equal(t, inbox.RoleID, binding.RoleID)
}

func exerciseArchivedTeam(t *testing.T, s Store, database *db.DB, roleID int64) {
	t.Helper()
	pending := db.HeraBoardTaskPending
	item, err := s.PostHeraBoardItemWithMetadata(roleID, db.HeraBoardKindTask, "Open team Task", "",
		db.HeraBoardMetadataPatch{Task: &db.HeraBoardTaskPatch{State: &pending}})
	testutil.NoError(t, err)
	role, err := database.HeraRole(roleID)
	testutil.NoError(t, err)
	testutil.NoError(t, database.ArchiveHeraOrchestrator(role.OrchestratorID))
	tasks, err := s.ListOpenHeraBoardTasks()
	testutil.NoError(t, err)
	for _, task := range tasks {
		testutil.Equal(t, task.ID != item.ID, true)
	}
	testutil.NoError(t, database.ArchiveHeraRole(roleID))
	_, err = s.PostHeraBoardItem(roleID, "fyi", "Archived owner", "")
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
}

func TestTakkUnavailable(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	role := coordinator(t, database, "team")
	conn, listener := embeddedClient(t)
	s, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	i, err := s.PostHeraBoardItem(role, "fyi", "Known board", "")
	testutil.NoError(t, err)
	listener.Close()
	_, err = s.ListHeraBoardItems(role, false)
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	counts, err := s.HeraBoardOpenCounts()
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	testutil.Nil(t, counts)
	_, _, err = s.SetHeraBoardItemRead(role, i.ID, true, time.Now())
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	_, err = Open(t.Context(), database, config.BoardConfig{Backend: "takk"})
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	store, err := Open(t.Context(), database, config.BoardConfig{})
	testutil.NoError(t, err)
	_, ok := store.(sqliteStore)
	testutil.Equal(t, ok, true)
}

func exerciseAttention(t *testing.T, s Store, role int64) {
	t.Helper()
	fyi, err := s.PostHeraBoardItem(role, "fyi", "Status", "Details")
	testutil.NoError(t, err)
	testutil.Equal(t, fyi.ID, int64(1))
	blocking := true
	action, err := s.PostHeraBoardItemWithMetadata(role, "action", "Unblock", "", db.HeraBoardMetadataPatch{Blocking: &blocking})
	testutil.NoError(t, err)
	testutil.Equal(t, action.ID, int64(2))
	items, err := s.ListHeraBoardItems(role, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 2)
	testutil.Equal(t, items[0].ID, action.ID)

	unread, subject, err := s.HeraBoardUnread(role)
	testutil.NoError(t, err)
	testutil.Equal(t, unread, 2)
	testutil.Equal(t, subject, action.Subject)
	updated, unread, err := s.SetHeraBoardItemDeferred(role, action.ID, true, action.UpdatedAt)
	testutil.NoError(t, err)
	testutil.Equal(t, unread, 1)
	testutil.Equal(t, updated.UpdatedAt.Equal(action.UpdatedAt), true)
	testutil.Equal(t, updated.Read, false)
	counts, err := s.HeraBoardOpenCounts()
	testutil.NoError(t, err)
	testutil.Equal(t, counts[role], db.HeraBoardKindCounts{FYIs: 1, Deferred: 1})
	testutil.NoError(t, s.ReadHeraBoardItemAt(role, fyi.ID, fyi.UpdatedAt))
	newFYI, err := s.UpdateHeraBoardItem(role, fyi.ID, "fyi", fyi.Subject, "Updated")
	testutil.NoError(t, err)
	testutil.NoError(t, s.ReadHeraBoardItemAt(role, fyi.ID, fyi.UpdatedAt))
	unread, subject, err = s.HeraBoardUnread(role)
	testutil.NoError(t, err)
	testutil.Equal(t, unread, 1)
	testutil.Equal(t, subject, fyi.Subject)
	_, _, err = s.SetHeraBoardItemRead(role, fyi.ID, true, fyi.UpdatedAt)
	testutil.ErrorIs(t, err, db.ErrHeraBoardConflict)
	_, unread, err = s.SetHeraBoardItemRead(role, fyi.ID, true, newFYI.UpdatedAt)
	testutil.NoError(t, err)
	testutil.Equal(t, unread, 0)
	trigger, blocking := "Needs evidence", false
	later, err := s.PostHeraBoardItemWithMetadata(role, "action", "Review evidence", "", db.HeraBoardMetadataPatch{Blocking: &blocking, Trigger: &trigger})
	testutil.NoError(t, err)
	counts, err = s.HeraBoardOpenCounts()
	testutil.NoError(t, err)
	testutil.Equal(t, counts[role], db.HeraBoardKindCounts{Actions: 1, FYIs: 1, Deferred: 1})
	_, err = s.UpdateHeraBoardItemWithMetadata(role, later.ID, later.Kind, later.Subject, later.Body, db.HeraBoardMetadataPatch{TriggerPending: &blocking})
	testutil.NoError(t, err)
	counts, err = s.HeraBoardOpenCounts()
	testutil.NoError(t, err)
	testutil.Equal(t, counts[role], db.HeraBoardKindCounts{Actions: 1, ReadyActions: 1, FYIs: 1, Deferred: 1})
}
