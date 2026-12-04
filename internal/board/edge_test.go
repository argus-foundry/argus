package board

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
)

func takkFixture(t *testing.T, wrap ...func(http.Handler) http.Handler) (*takkStore, int64) {
	t.Helper()
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	conn, _ := embeddedClient(t, wrap...)
	s, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	return s, coordinator(t, database, "team")
}

func TestTakkTaskEditsAndArchivedOwners(t *testing.T) {
	s, role := takkFixture(t)
	pending, active := db.HeraBoardTaskPending, db.HeraBoardTaskInProgress
	i, err := s.PostHeraBoardItemWithMetadata(role, db.HeraBoardKindTask, "Track", "",
		db.HeraBoardMetadataPatch{Task: &db.HeraBoardTaskPatch{State: &pending}})
	testutil.NoError(t, err)
	unchanged, err := s.UpdateHeraBoardItem(role, i.ID, i.Kind, i.Subject, i.Body)
	testutil.NoError(t, err)
	testutil.Equal(t, unchanged.UpdatedAt.Equal(i.UpdatedAt), true)
	changed, err := s.UpdateHeraBoardItemWithMetadata(role, i.ID, i.Kind, i.Subject, i.Body,
		db.HeraBoardMetadataPatch{Task: &db.HeraBoardTaskPatch{State: &active}})
	testutil.NoError(t, err)
	testutil.Equal(t, changed.UpdatedAt.After(i.UpdatedAt), true)
	testutil.Equal(t, changed.Task.State, active)
	_, err = s.UpdateHeraBoardItem(role, i.ID, "fyi", i.Subject, i.Body)
	testutil.ErrorIs(t, err, db.ErrHeraBoardInvalid)
	testutil.ErrorIs(t, s.ResolveHeraBoardWorkItem(role, i.ID, "dropped", ""), db.ErrHeraBoardInvalid)
	testutil.NoError(t, s.ResolveHeraBoardWorkItem(role, i.ID, "dropped", "Handed off"))
	testutil.ErrorIs(t, s.ResolveHeraBoardWorkItem(role, i.ID, "dropped", ""), db.ErrHeraBoardInvalid)
	_, err = s.UpdateHeraBoardItem(role, i.ID, i.Kind, i.Subject, i.Body)
	testutil.ErrorIs(t, err, db.ErrHeraBoardResolved)

	testutil.NoError(t, s.database.Add(&model.Task{ID: "solo", Name: "Solo", Status: model.StatusInProgress}))
	solo, err := s.PostHeraTaskBoardItem("solo", db.HeraBoardKindTask, "Track solo", "",
		db.HeraBoardMetadataPatch{Task: &db.HeraBoardTaskPatch{State: &pending}})
	testutil.NoError(t, err)
	testutil.NoError(t, s.database.SetArchived("solo", true))
	tasks, err := s.ListOpenHeraBoardTasks()
	testutil.NoError(t, err)
	testutil.Equal(t, len(tasks), 0)
	_, err = s.FYIHeraBoardItems(solo.RoleID, []db.HeraBoardFYIAction{{
		ActionID: "closed", ItemID: solo.ID, ExpectedUpdatedAt: solo.UpdatedAt, Action: "comment", Note: "Archived",
	}})
	testutil.ErrorIs(t, err, db.ErrHeraBoardNotFound)
}

func TestTakkImportedHistoryAcrossPages(t *testing.T) {
	s, role := takkFixture(t)
	b, err := s.roleBoard(t.Context(), role, true)
	testutil.NoError(t, err)
	kinds, err := s.client.ListKinds(t.Context(), b.ID)
	testutil.NoError(t, err)
	var version int
	for _, k := range kinds.Kinds {
		if k.Key == "fyi" {
			version = k.Version
		}
	}
	at := time.Now().UTC().Add(-time.Hour)
	const firstID = 4000
	var history []client.ImportItem
	for n := 0; n < 55; n++ {
		history = append(history, client.ImportItem{Item: client.Item{
			ID: firstID + int64(n), BoardID: b.ID, Kind: "fyi", KindVersion: version,
			Subject: "Imported history", State: "resolved", Terminal: true, Read: true,
			ResolvedBy: "task_archive", Outcome: "dismiss", Choice: "dismissed", Note: "Task archived",
			CreatedAt: at, UpdatedAt: at.Add(time.Duration(n) * time.Second),
		}})
	}
	_, err = s.client.ImportItems(t.Context(), history)
	testutil.NoError(t, err)
	conflict := history[0]
	conflict.Subject = "Changed during migration"
	_, err = s.client.ImportItems(t.Context(), []client.ImportItem{conflict})
	testutil.Equal(t, apiCode(err, "conflict"), true)
	items, err := s.ListHeraBoardItems(role, true)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), len(history))
	testutil.Equal(t, items[0].ID, int64(firstID))
	testutil.Equal(t, items[54].ID, int64(firstID+54))
	testutil.Equal(t, items[0].ResolvedBy, "task_archive")
	testutil.Equal(t, items[0].Subject, history[0].Subject)
	testutil.Equal(t, items[0].ResolutionChoice, "dismissed")
	testutil.Equal(t, items[0].Read, true)

	newItem, err := s.PostHeraBoardItem(role, "fyi", "New request", "")
	testutil.NoError(t, err)
	testutil.Equal(t, newItem.ID, int64(firstID+55))
}

func TestTakkImportedActionPreservesAuthoredRevision(t *testing.T) {
	s, role := takkFixture(t)
	b, err := s.roleBoard(t.Context(), role, true)
	testutil.NoError(t, err)
	now := time.Now().UTC().Add(-time.Hour)
	const id int64 = 42
	_, err = s.client.ImportItems(t.Context(), []client.ImportItem{{Item: client.Item{
		ID: id, BoardID: b.ID, Kind: "action", KindVersion: 1,
		Subject: "Review release", State: "open", CreatedAt: now, UpdatedAt: now, Read: true,
		Fields: fields{"blocking": jsonValue(false), "trigger": jsonValue("When ready"), "trigger_pending": jsonValue(true)},
	}}})
	testutil.NoError(t, err)
	unchanged, err := s.UpdateHeraBoardItem(role, id, "action", "Review release", "")
	testutil.NoError(t, err)
	testutil.Equal(t, unchanged.UpdatedAt.Equal(now), true)
	testutil.Equal(t, unchanged.Read, true)
	pending := false
	ready, err := s.UpdateHeraBoardItemWithMetadata(role, id, "action", "Review release", "",
		db.HeraBoardMetadataPatch{TriggerPending: &pending})
	testutil.NoError(t, err)
	testutil.Equal(t, ready.UpdatedAt.Equal(now), true)
	testutil.Equal(t, ready.TriggerPending, false)
	testutil.Equal(t, ready.Read, false)
}

func TestTakkRefreshRejectsConcurrentlyRenamedItem(t *testing.T) {
	var s *takkStore
	var role int64
	var editing atomic.Pointer[client.Item]
	s, role = takkFixture(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			i := editing.Load()
			if i != nil && r.Method == http.MethodGet && r.URL.Path == fmt.Sprintf("/api/v1/items/%d", i.ID) && editing.CompareAndSwap(i, nil) {
				title := "Renamed by the coordinator"
				_, err := s.client.UpdateItem(r.Context(), i.ID, client.UpdateItemRequest{
					ExpectedRevision: i.Revision, UpdateInput: client.UpdateInput{Subject: &title},
				})
				if err != nil {
					t.Errorf("concurrent rename: %v", err)
				}
			}
			next.ServeHTTP(w, r)
		})
	})
	i, err := s.PostHeraBoardItem(role, "fyi", "Recurring status", "Original")
	testutil.NoError(t, err)
	wire, err := s.client.GetItem(t.Context(), i.ID)
	testutil.NoError(t, err)
	editing.Store(&wire)
	_, err = s.PostOrRefreshHeraBoardItem(role, i.Kind, i.Subject, "A new status")
	testutil.ErrorIs(t, err, db.ErrHeraBoardConflict)
	current, err := s.client.GetItem(t.Context(), i.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, current.Subject, "Renamed by the coordinator")
	testutil.Equal(t, current.Body, "Original")
}

func TestTakkCorruptImportedTaskReportsUnavailable(t *testing.T) {
	s, role := takkFixture(t)
	b, err := s.roleBoard(t.Context(), role, true)
	testutil.NoError(t, err)
	now := time.Now()
	const imported = 42
	_, err = s.client.ImportItems(t.Context(), []client.ImportItem{{Item: client.Item{
		ID: imported, BoardID: b.ID, Kind: takkTaskKind, KindVersion: taskKind().Version,
		Subject: "Malformed import", State: "open", CreatedAt: now, UpdatedAt: now,
		Fields: fields{"task_data": jsonValue("An object was expected")},
	}}})
	testutil.NoError(t, err)
	items, err := s.ListHeraBoardItems(role, false)
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	testutil.Nil(t, items)
	tasks, err := s.ListOpenHeraBoardTasks()
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	testutil.Nil(t, tasks)
	_, err = s.UpdateHeraBoardItem(role, imported, db.HeraBoardKindTask, "Revised", "")
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	testutil.ErrorIs(t, s.ResolveHeraBoardWorkItem(role, imported, "done", ""), ErrBoardUnavailable)
}

func TestTakkReconcilesDuplicateRoleBoards(t *testing.T) {
	for _, keepPopulated := range []bool{false, true} {
		t.Run(fmt.Sprintf("populated=%t", keepPopulated), func(t *testing.T) {
			s, role := takkFixture(t)
			_, err := Open(t.Context(), s.database, config.BoardConfig{Backend: "invalid"})
			testutil.Error(t, err)
			team, err := s.client.CreateBoard(t.Context(), client.CreateBoardRequest{Name: "Team", ExternalKey: roleKey(role, false)})
			testutil.NoError(t, err)
			solo, err := s.client.CreateBoard(t.Context(), client.CreateBoardRequest{Name: "Solo", ExternalKey: roleKey(role, true)})
			testutil.NoError(t, err)
			winner, loser := team.ID, solo.ID
			if keepPopulated {
				_, err = s.client.PostItem(t.Context(), solo.ID, client.PostInput{Kind: "fyi", Subject: "Retain this item"})
				testutil.NoError(t, err)
				winner, loser = solo.ID, team.ID
			}
			reopened, err := NewTakkStore(t.Context(), s.database, s.client, humanPrincipal)
			testutil.NoError(t, err)
			active, err := reopened.roleBoard(t.Context(), role, true)
			testutil.NoError(t, err)
			testutil.Equal(t, active.ID, winner)
			testutil.Equal(t, active.ExternalKey, roleKey(role, false))
			archived, err := s.client.GetBoard(t.Context(), loser)
			testutil.NoError(t, err)
			testutil.Equal(t, archived.Hidden, true)
			testutil.Equal(t, archived.ExternalKey, supersededBoardKey(role, loser))
			items, err := reopened.ListHeraBoardItems(role, false)
			testutil.NoError(t, err)
			testutil.Equal(t, len(items) == 1, keepPopulated)
		})
	}
}

func TestTakkInboxAcrossBoards(t *testing.T) {
	s, parent := takkFixture(t)
	child := coordinator(t, s.database, "sub-team")
	// An external endpoint can also host boards outside the Argus namespace.
	foreign, err := s.client.CreateBoard(t.Context(), client.CreateBoardRequest{Name: "External", ExternalKey: "external:team"})
	testutil.NoError(t, err)
	testutil.NoError(t, s.client.SetMembership(t.Context(), foreign.ID, humanPrincipal, true))
	i, err := s.client.PostItem(t.Context(), foreign.ID, client.PostInput{Kind: "fyi", Subject: "External update", Assignee: administrator})
	testutil.NoError(t, err)
	const foreignReplies = 101
	for id := range foreignReplies {
		result, err := s.client.RespondAsHuman(t.Context(), foreign.ID, humanPrincipal, []client.Response{{
			ActionID: fmt.Sprintf("reply-%d", id), ItemID: i.ID, ExpectedRevision: i.Revision, Action: "comment", Note: "External mail.",
		}})
		testutil.NoError(t, err)
		testutil.Equal(t, result.Results[0].Outcome, "commented")
	}
	for _, roleID := range []int64{parent, child} {
		i, err := s.PostHeraBoardItem(roleID, "fyi", "Argus update", "")
		testutil.NoError(t, err)
		r, err := s.FYIHeraBoardItems(roleID, []db.HeraBoardFYIAction{{
			ActionID: "reply", ItemID: i.ID, ExpectedUpdatedAt: i.UpdatedAt, Action: "comment", Note: "Thanks.",
		}})
		testutil.NoError(t, err)
		testutil.Equal(t, r[0].Outcome, "commented")
	}
	before, err := s.client.Inbox(t.Context(), client.InboxQuery{Limit: 100})
	testutil.NoError(t, err)
	testutil.Equal(t, len(before.Notices), 100)

	testutil.NoError(t, s.DrainNotices(t.Context()))
	remaining, err := s.client.Inbox(t.Context(), client.InboxQuery{Limit: 100})
	testutil.NoError(t, err)
	testutil.DeepEqual(t, remaining.Notices, before.Notices)
	for _, roleID := range []int64{parent, child} {
		mail, err := s.database.HeraInbox(roleID)
		testutil.NoError(t, err)
		testutil.Equal(t, len(mail), 1)
		testutil.Equal(t, mail[0].FromRoleID, roleID)
		testutil.Equal(t, mail[0].ToRoleID, roleID)
	}
}

func TestTakkPartialFailures(t *testing.T) {
	type fault struct {
		method, path, response string
		status                 int
	}
	var injected atomic.Pointer[fault]
	s, role := takkFixture(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			f := injected.Load()
			if f == nil || f.path != r.URL.Path || f.method != r.Method {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(f.status)
			if _, err := fmt.Fprint(w, f.response); err != nil {
				t.Errorf("serve fault: %v", err)
			}
		})
	})
	item, err := s.PostHeraBoardItem(role, "decision", "Review?", "")
	testutil.NoError(t, err)
	b, err := s.roleBoard(t.Context(), role, false)
	testutil.NoError(t, err)
	boardPath := fmt.Sprintf("/api/v1/boards/%d", b.ID)
	itemPath := fmt.Sprintf("/api/v1/items/%d", item.ID)
	answer := db.HeraBoardAnswer{ItemID: item.ID, ExpectedUpdatedAt: item.UpdatedAt, Choice: "other", Note: "Yes"}
	for _, tt := range []struct {
		name, method, path string
		run                func() error
	}{
		{"startup board discovery", http.MethodGet, "/api/v1/boards", func() error {
			_, err := NewTakkStore(t.Context(), s.database, s.client, humanPrincipal)
			return err
		}},
		{"startup kind publication", http.MethodPost, "/api/v1/kinds", func() error {
			_, err := NewTakkStore(t.Context(), s.database, s.client, humanPrincipal)
			return err
		}},
		{"missing role board discovery", http.MethodGet, "/api/v1/boards", func() error {
			_, err := s.ListHeraBoardItems(1234, false)
			return err
		}},
		{"task snapshot discovery", http.MethodGet, "/api/v1/boards", func() error {
			_, err := s.ListOpenHeraBoardTasks()
			return err
		}},
		{"standalone board reservation", http.MethodGet, "/api/v1/boards", func() error {
			_, err := s.PostHeraTaskBoardItem("solo", "fyi", "No board yet", "", db.HeraBoardMetadataPatch{})
			return err
		}},
		{"standalone board promotion", http.MethodGet, "/api/v1/boards", func() error {
			_, _, _, err := s.PromoteHeraTaskBoard("solo", "team", "", "coord", "")
			return err
		}},
		{"cross-board counts", http.MethodPost, "/api/v1/boards/counts", func() error {
			_, err := s.HeraBoardOpenCounts()
			return err
		}},
		{"post after board lookup", http.MethodPost, boardPath + "/items", func() error {
			_, err := s.PostHeraBoardItem(role, "fyi", "Cannot store", "")
			return err
		}},
		{"update after item read", http.MethodPatch, itemPath, func() error {
			_, err := s.UpdateHeraBoardItem(role, item.ID, item.Kind, item.Subject, "Changed")
			return err
		}},
		{"item lookup before response", http.MethodGet, itemPath, func() error {
			_, err := s.AnswerHeraBoardItems(role, []db.HeraBoardAnswer{answer})
			return err
		}},
		{"item lookup before resolve", http.MethodGet, itemPath, func() error {
			return s.ResolveHeraBoardItem(role, item.ID, "agent", "")
		}},
		{"mark read after item read", http.MethodPatch, itemPath + "/attention", func() error {
			return s.ReadHeraBoardItem(role, item.ID)
		}},
		{"answer after item read", http.MethodPost, boardPath + "/responses", func() error {
			_, err := s.AnswerHeraBoardItems(role, []db.HeraBoardAnswer{answer})
			return err
		}},
		{"resolve after item read", http.MethodPost, boardPath + "/responses", func() error {
			return s.ResolveHeraBoardItem(role, item.ID, "agent", "")
		}},
		{"sync after listing", http.MethodPatch, boardPath, func() error {
			return s.SyncNavigation(t.Context(), []heramodel.BoardCoordinator{{RoleID: role, Orchestrator: "Renamed"}})
		}},
		{"refresh before matching", http.MethodGet, boardPath + "/items", func() error {
			_, err := s.PostOrRefreshHeraBoardItem(role, item.Kind, item.Subject, item.Body)
			return err
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			injected.Store(&fault{tt.method, tt.path, `{"code":"offline"}`, http.StatusServiceUnavailable})
			expireBoardCache(s)
			testutil.ErrorIs(t, tt.run(), ErrBoardUnavailable)
			injected.Store(nil)
			expireBoardCache(s)
		})
	}
	injected.Store(nil)
	pending, prURL := db.HeraBoardTaskReadyToRelease, "https://github.com/argus-foundry/argus/pull/1"
	task, err := s.PostHeraBoardItemWithMetadata(role, db.HeraBoardKindTask, "Release", "", db.HeraBoardMetadataPatch{
		Task: &db.HeraBoardTaskPatch{State: &pending, PRURL: db.HeraBoardTaskField[string]{Set: true, Value: &prURL}},
	})
	testutil.NoError(t, err)
	taskPath := fmt.Sprintf("/api/v1/items/%d", task.ID)
	sample := db.HeraBoardTaskObservation{PR: &db.HeraBoardTaskPRObservation{
		URL: prURL, State: "open", CIState: "passing", HeadSHA: "head", Available: true, ObservedAt: time.Now().UTC(),
	}}
	injected.Store(&fault{http.MethodPatch, taskPath, `{"code":"conflict"}`, http.StatusConflict})
	changed, err := s.UpdateHeraBoardTaskEvidence(task, sample)
	testutil.NoError(t, err)
	testutil.Equal(t, changed, false)
	injected.Store(&fault{http.MethodPatch, taskPath, `{"code":"offline"}`, http.StatusServiceUnavailable})
	_, err = s.UpdateHeraBoardTaskEvidence(task, sample)
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	injected.Store(nil)
	changed, err = s.UpdateHeraBoardTaskEvidence(task, sample)
	testutil.NoError(t, err)
	testutil.Equal(t, changed, true)

	// A malformed success is unsafe to interpret as an empty result.
	injected.Store(&fault{http.MethodPost, boardPath + "/responses", `{"results":[]}`, http.StatusOK})
	_, err = s.AnswerHeraBoardItems(role, []db.HeraBoardAnswer{answer})
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	testutil.ErrorIs(t, s.ResolveHeraBoardItem(role, item.ID, "agent", ""), ErrBoardUnavailable)
	wire, err := s.client.GetItem(t.Context(), item.ID)
	testutil.NoError(t, err)
	wire.Terminal = true
	for _, tt := range []struct {
		outcome       string
		item          *client.Item
		answerOutcome string
		resolveError  error
	}{
		{"conflict", &wire, "conflict", db.ErrHeraBoardConflict},
		{"conflict", nil, "invalid", db.ErrHeraBoardConflict},
		{"closed", &wire, "already_resolved", db.ErrHeraBoardResolved},
		{"not_found", nil, "not_found", db.ErrHeraBoardNotFound},
		{"invalid", nil, "invalid", db.ErrHeraBoardInvalid},
	} {
		t.Run("concurrent response "+tt.outcome, func(t *testing.T) {
			body := jsonValue(client.ResponsesResult{Results: []client.ResponseResult{{Outcome: tt.outcome, Item: tt.item}}})
			injected.Store(&fault{http.MethodPost, boardPath + "/responses", string(body), http.StatusOK})
			results, err := s.AnswerHeraBoardItems(role, []db.HeraBoardAnswer{answer})
			testutil.NoError(t, err)
			testutil.Equal(t, results[0].Outcome, tt.answerOutcome)
			testutil.ErrorIs(t, s.ResolveHeraBoardItem(role, item.ID, "agent", ""), tt.resolveError)
		})
	}
	for _, tt := range []struct {
		status int
		body   string
		want   error
	}{
		{http.StatusConflict, `{"code":"conflict"}`, db.ErrHeraBoardConflict},
		{http.StatusConflict, `{"code":"closed"}`, db.ErrHeraBoardResolved},
		{http.StatusBadRequest, `{"code":"invalid"}`, db.ErrHeraBoardInvalid},
	} {
		t.Run(tt.body, func(t *testing.T) {
			injected.Store(&fault{http.MethodPatch, itemPath + "/attention", tt.body, tt.status})
			_, _, err := s.SetHeraBoardItemRead(role, item.ID, true, item.UpdatedAt)
			testutil.ErrorIs(t, err, tt.want)
		})
	}
	injected.Store(nil)
	results, err := s.AnswerHeraBoardItems(role, []db.HeraBoardAnswer{answer})
	testutil.NoError(t, err)
	testutil.Equal(t, results[0].Outcome, "resolved")
	for _, tt := range []fault{
		{http.MethodGet, "/api/v1/inbox", `{"code":"offline"}`, http.StatusServiceUnavailable},
		{http.MethodGet, "/api/v1/boards", `{"code":"offline"}`, http.StatusServiceUnavailable},
		{http.MethodGet, boardPath + "/items", `{"code":"offline"}`, http.StatusServiceUnavailable},
	} {
		injected.Store(&tt)
		expireBoardCache(s)
		testutil.ErrorIs(t, s.DrainNotices(t.Context()), ErrBoardUnavailable)
	}
	expireBoardCache(s)
	injected.Store(&fault{http.MethodPost, "/api/v1/inbox/ack", `{"code":"offline"}`, http.StatusServiceUnavailable})
	testutil.ErrorIs(t, s.DrainNotices(t.Context()), ErrBoardUnavailable)
	messages, err := s.database.HeraInbox(role)
	testutil.NoError(t, err)
	testutil.Equal(t, len(messages), 1)
	testutil.NoError(t, s.database.Add(&model.Task{ID: "bound", Name: "Coordinator", Status: model.StatusInProgress}))
	roleRow, err := s.database.HeraRole(role)
	testutil.NoError(t, err)
	_, err = s.database.CreateHeraBinding(db.CreateHeraBindingInput{
		RoleID: role, OrchestratorID: roleRow.OrchestratorID, ArgusTaskID: "bound",
	})
	testutil.NoError(t, err)
	local, err := s.PendingHeraBoardNotices()
	testutil.NoError(t, err)
	testutil.Equal(t, len(local), 1)
	injected.Store(nil)
	testutil.NoError(t, s.DrainNotices(t.Context()))
	messages, err = s.database.HeraInbox(role)
	testutil.NoError(t, err)
	testutil.Equal(t, len(messages), 1)
}

func expireBoardCache(s *takkStore) {
	s.boardsMu.Lock()
	s.loadedAt = time.Time{}
	s.boardsMu.Unlock()
}
