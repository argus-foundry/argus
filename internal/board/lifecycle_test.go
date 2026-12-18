package board

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
)

func TestPermanentLifecycleJobDoesNotBlockFreshBoardWork(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	conn, _ := embeddedClient(t)
	store, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	role := coordinator(t, database, "lifecycle")
	_, err = store.PostHeraBoardItem(role, "fyi", "Original FYI", "")
	testutil.NoError(t, err)
	testutil.NoError(t, database.WithTx(func(tx *sql.Tx) error {
		for _, job := range []db.BoardJob{
			{Op: "move_fyi", RoleID: role},
			{Op: "post", RoleID: role, Kind: "decision", Subject: "Handoff reopened"},
		} {
			payload, err := json.Marshal(job)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO board_jobs(payload) VALUES(?)`, string(payload)); err != nil {
				return err
			}
		}
		return nil
	}))
	testutil.NoError(t, store.DrainNotices(t.Context()))
	testutil.NoError(t, store.DrainNotices(t.Context()))
	items, err := store.ListHeraBoardItems(role, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 2)
	testutil.Equal(t, items[1].Subject, "Handoff reopened")
	jobs, err := database.PendingBoardJobs()
	testutil.NoError(t, err)
	testutil.Equal(t, len(jobs), 0)
	testutil.NoError(t, database.WithTx(func(tx *sql.Tx) error {
		var failure string
		var attempts int
		err := tx.QueryRow(`SELECT failure,attempts FROM board_jobs WHERE id=1`).Scan(&failure, &attempts)
		testutil.NoError(t, err)
		testutil.Contains(t, failure, "no parent coordinator")
		testutil.Equal(t, attempts, 1)
		return err
	}))
}

func TestPurgedSoloBoardIsHiddenByLifecycleJobWithoutNavigationSync(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	conn, _ := embeddedClient(t)
	store, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	task := &model.Task{Name: "Purge solo task", Status: model.StatusComplete}
	testutil.NoError(t, database.Add(task))
	item, err := store.PostHeraTaskBoardItem(task.ID, "fyi", "Retained history", "", db.HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	wire, err := conn.GetItem(t.Context(), item.ID)
	testutil.NoError(t, err)

	testutil.NoError(t, database.Delete(task.ID))
	visible, err := conn.GetBoard(t.Context(), wire.BoardID)
	testutil.NoError(t, err)
	testutil.False(t, visible.Hidden)
	testutil.NoError(t, store.drainLifecycleJobs(t.Context()))
	hidden, err := conn.GetBoard(t.Context(), wire.BoardID)
	testutil.NoError(t, err)
	testutil.True(t, hidden.Hidden)
	retained, err := conn.GetItem(t.Context(), item.ID)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, retained, wire)
}

func TestTakkHumanFeedbackDoesNotGrantAResidentApproval(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	conn, _ := embeddedClient(t)
	store, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	resident, _, err := database.EnsureResidentTask(t.TempDir())
	testutil.NoError(t, err)
	_, err = database.EnsureResidentOrchestrator(resident.ID)
	testutil.NoError(t, err)
	call := db.ApprovalCall{TaskID: resident.ID, Launch: "launch", Session: "session", Cwd: resident.Worktree,
		Tool: "Read", Input: []byte(`{"file_path":"notes.txt"}`)}
	approval, allow, err := store.RequestResidentApproval(call, time.Now())
	testutil.NoError(t, err)
	testutil.False(t, allow)
	item, err := conn.GetItem(t.Context(), approval.BoardID)
	testutil.NoError(t, err)
	out, err := conn.RespondAsHuman(t.Context(), item.BoardID, humanPrincipal, []client.Response{
		{ItemID: item.ID, ActionID: "raw-approval-answer", Action: "answer", ExpectedRevision: item.Revision, Choice: "other", Note: "maybe"},
	})
	testutil.NoError(t, err)
	testutil.Equal(t, out.Results[0].Outcome, "resolved")
	testutil.NoError(t, store.DrainNotices(t.Context()))
	mail, err := database.HeraInbox(approval.RoleID)
	testutil.NoError(t, err)
	testutil.Equal(t, len(mail), 1)
	testutil.Contains(t, mail[0].Body, "did not grant permission")
	cached, allow, err := store.RequestResidentApproval(call, time.Now())
	testutil.NoError(t, err)
	testutil.False(t, allow)
	testutil.Equal(t, cached.State, db.ApprovalPending)
}

type blockingNoticeStore struct {
	Store
	started chan struct{}
}

func (s blockingNoticeStore) DrainNotices(ctx context.Context) error {
	select {
	case s.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return ctx.Err()
}

func TestBoardNoticeWatcherCancelsABlockedDrain(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	store := blockingNoticeStore{started: make(chan struct{}, 1)}
	done := make(chan struct{})
	go func() {
		defer close(done)
		WatchNotices(ctx, store, time.Nanosecond)
	}()
	<-store.started
	cancel()
	<-done
}

func TestTakkArchiveMoveAndHandoffSettlement(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	var blockFYIResolve atomic.Bool
	var sourceResponses string
	conn, _ := embeddedClient(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if blockFYIResolve.Load() && r.Method == http.MethodPost && r.URL.Path == sourceResponses {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	store, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	parentID := coordinator(t, database, "parent")
	childID := coordinator(t, database, "child")
	parent, err := database.HeraRole(parentID)
	testutil.NoError(t, err)
	child, err := database.HeraRole(childID)
	testutil.NoError(t, err)
	task := &model.Task{ID: "handoff", Name: "Handoff", Status: model.StatusInReview}
	testutil.NoError(t, database.Add(task))
	worker, _, err := database.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{
		OrchestratorID: parent.OrchestratorID, Name: "release", Kind: db.HeraKindWorker,
	}, task.ID, "")
	testutil.NoError(t, err)
	_, err = database.CreateHeraBinding(db.CreateHeraBindingInput{
		RoleID: childID, OrchestratorID: child.OrchestratorID, ArgusTaskID: task.ID,
	})
	testutil.NoError(t, err)
	decision, err := store.PostHeraBoardItem(childID, "decision", "Open decision", "")
	testutil.NoError(t, err)
	decision, _, err = store.SetHeraBoardItemDeferred(childID, decision.ID, true, decision.UpdatedAt)
	testutil.NoError(t, err)
	fyi, err := store.PostHeraBoardItem(childID, "fyi", "Transfer this FYI", "Details")
	testutil.NoError(t, err)
	in := db.ArchiveUnitInput{RoleID: worker.ID, Kind: db.ArchiveKindHandedOff, PRURL: "https://example.com/pull/7", TipSHA: "tip"}
	_, err = store.ArchiveHeraUnit(in)
	testutil.Contains(t, err.Error(), "open decision")
	testutil.NoError(t, store.ResolveHeraBoardItem(childID, decision.ID, "agent", "Settled"))
	wire, err := conn.GetItem(t.Context(), fyi.ID)
	testutil.NoError(t, err)
	sourceResponses = fmt.Sprintf("/api/v1/boards/%d/responses", wire.BoardID)
	testutil.NoError(t, database.ArchiveHeraRole(parentID))
	_, err = store.ArchiveHeraUnit(in)
	testutil.Error(t, err)
	testutil.Contains(t, err.Error(), "no parent coordinator to receive fyi item")
	local, err := database.Get(task.ID)
	testutil.NoError(t, err)
	testutil.False(t, local.Archived)
	testutil.NoError(t, database.UnarchiveHeraRole(parentID))
	blockFYIResolve.Store(true)
	archivedID, err := store.ArchiveHeraUnit(in)
	testutil.NoError(t, err)
	testutil.Equal(t, archivedID, task.ID)
	jobs, err := database.PendingBoardJobs()
	testutil.NoError(t, err)
	testutil.Equal(t, len(jobs), 1)
	stillOpen, err := store.ListHeraBoardItems(childID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(stillOpen), 1)
	blockFYIResolve.Store(false)
	testutil.NoError(t, store.DrainNotices(t.Context()))
	items, err := store.ListHeraBoardItems(parentID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 1)
	testutil.Equal(t, items[0].Subject, "[release] Transfer this FYI")
	history, err := store.ListHeraBoardItems(childID, true)
	testutil.NoError(t, err)
	testutil.Equal(t, len(history), 2)
	testutil.Equal(t, history[1].ID, fyi.ID)
	testutil.True(t, history[1].Resolved)
	settled, err := store.SettleHandoff(task.ID, db.HandoffMerged, in.PRURL)
	testutil.NoError(t, err)
	testutil.True(t, settled)
	items, err = store.ListHeraBoardItems(parentID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 2)
	testutil.Contains(t, items[1].Subject, "PR merged")
	task, err = database.Get(task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, task.Status, model.StatusComplete)
}

func TestServerStoreUnavailableKeepsLocalNoticeOutbox(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	role := coordinator(t, database, "offline")
	store := ForServer(t.Context(), database, config.BoardConfig{}, nil)
	_, err = store.PostHeraBoardItem(role, "fyi", "Do not fall back", "")
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	_, _, err = store.HeraBoardRailUnread(role)
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	_, err = store.ListHeraBoardItems(role, false)
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	notices, err := store.PendingHeraBoardNotices()
	testutil.NoError(t, err)
	testutil.Equal(t, len(notices), 0)

}

func TestNativeAttentionRefreshesOnlyTheChangedBoard(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	var listings atomic.Int32
	conn, listener := embeddedClient(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/items") {
				listings.Add(1)
			}
			next.ServeHTTP(w, r)
		})
	})
	store, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	first, second := coordinator(t, database, "first"), coordinator(t, database, "second")
	item, err := store.PostHeraBoardItem(first, "decision", "Native attention", "")
	testutil.NoError(t, err)
	_, err = store.PostHeraBoardItem(second, "decision", "Other board", "")
	testutil.NoError(t, err)
	testutil.NoError(t, store.DrainNotices(t.Context()))
	wire, err := conn.GetItem(t.Context(), item.ID)
	testutil.NoError(t, err)
	_, err = conn.SetAttention(t.Context(), wire.ID, client.AttentionRequest{
		AsHuman: humanPrincipal, ExpectedRevision: wire.Revision, Read: new(true),
	})
	testutil.NoError(t, err)
	listings.Store(0)
	count, subject, err := store.HeraBoardRailUnread(first)
	testutil.NoError(t, err)
	testutil.Equal(t, count, 1)
	testutil.Equal(t, subject, "Native attention")
	testutil.Equal(t, listings.Load(), int32(0))
	testutil.NoError(t, store.DrainNotices(t.Context()))
	testutil.Equal(t, listings.Load(), int32(1))
	count, subject, err = store.HeraBoardRailUnread(first)
	testutil.NoError(t, err)
	testutil.Equal(t, count, 0)
	testutil.Equal(t, subject, "")
	count, _, err = store.HeraBoardRailUnread(second)
	testutil.NoError(t, err)
	testutil.Equal(t, count, 1)
	listener.Close()
	testutil.ErrorIs(t, store.DrainNotices(t.Context()), ErrBoardUnavailable)
	_, _, err = store.HeraBoardRailUnread(first)
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
}

func TestResidentApprovalStoreLifecycle(t *testing.T) {
	for _, backend := range []string{"takk"} {
		t.Run(backend, func(t *testing.T) {
			database, err := db.OpenInMemory()
			testutil.NoError(t, err)
			t.Cleanup(func() { testutil.NoError(t, database.Close()) })
			store := Unavailable(database, ErrBoardUnavailable)
			var offline atomic.Bool
			if backend == "takk" {
				conn, _ := embeddedClient(t, func(next http.Handler) http.Handler {
					return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						if offline.Load() {
							http.Error(w, "unavailable", http.StatusServiceUnavailable)
							return
						}
						next.ServeHTTP(w, r)
					})
				})
				store, err = NewTakkStore(t.Context(), database, conn, humanPrincipal)
				testutil.NoError(t, err)
			}
			task, _, err := database.EnsureResidentTask(t.TempDir())
			testutil.NoError(t, err)
			_, err = database.EnsureResidentOrchestrator(task.ID)
			testutil.NoError(t, err)
			call := db.ApprovalCall{TaskID: task.ID, Launch: "first", Session: "session", Cwd: task.Worktree,
				Tool: "Read", Input: []byte(`{"file_path":"notes.txt"}`)}
			now := time.Now().UTC()
			a, allow, err := store.RequestResidentApproval(call, now)
			testutil.NoError(t, err)
			testutil.False(t, allow)
			again, _, err := store.RequestResidentApproval(call, now)
			testutil.NoError(t, err)
			testutil.Equal(t, again.BoardID, a.BoardID)
			testutil.True(t, again.Reused)
			items, err := store.ListHeraBoardItems(a.RoleID, false)
			testutil.NoError(t, err)
			testutil.Equal(t, len(items), 1)
			i := items[0]
			testutil.True(t, i.ResidentApproval)
			testutil.Equal(t, i.ApprovalState, db.ApprovalPending)
			_, err = store.UpdateHeraBoardItem(a.RoleID, i.ID, "decision", "Unrelated", "")
			testutil.Error(t, err)
			_, err = store.UpdateHeraBoardItemWithMetadata(a.RoleID, i.ID, "decision", "Unrelated", "", db.HeraBoardMetadataPatch{ReopenAnswered: true})
			testutil.ErrorIs(t, err, db.ErrResidentApproval)
			_, err = store.UpdateHeraBoardItemWithMetadata(a.RoleID, i.ID, "", "", "", db.HeraBoardMetadataPatch{RedactPrevious: true})
			testutil.ErrorIs(t, err, db.ErrResidentApproval)
			_, _, err = store.DismissHeraBoardItem(a.RoleID, i.ID, i.UpdatedAt, "")
			testutil.ErrorIs(t, err, db.ErrResidentApproval)
			res, err := store.AnswerHeraBoardItems(a.RoleID, []db.HeraBoardAnswer{
				{ItemID: i.ID, ExpectedUpdatedAt: i.UpdatedAt, Choice: "other", Note: "yes"},
			})
			testutil.NoError(t, err)
			testutil.Equal(t, res[0].Outcome, "invalid")
			testutil.ErrorIs(t, store.DecideResidentApproval(i.ID, i.UpdatedAt, "wrong", true, now), db.ErrResidentApproval)

			offline.Store(true)
			testutil.NoError(t, RecordResidentApprovalDecision(database, i.ID, i.UpdatedAt, call.Launch, true, now))
			if backend == "takk" {
				jobs, err := database.PendingBoardJobs()
				testutil.NoError(t, err)
				testutil.Equal(t, len(jobs), 1)
				testutil.Equal(t, jobs[0].ItemID, i.ID)
			}
			offline.Store(false)
			consumed, allow, err := store.RequestResidentApproval(call, now.Add(time.Second))
			testutil.NoError(t, err)
			testutil.True(t, allow)
			testutil.Equal(t, consumed.State, db.ApprovalConsumed)
			if takk, ok := store.(*takkStore); ok {
				testutil.NoError(t, takk.DrainNotices(t.Context()))
			}
			items, err = store.ListHeraBoardItems(a.RoleID, true)
			testutil.NoError(t, err)
			testutil.Equal(t, items[0].ApprovalState, db.ApprovalConsumed)
			testutil.Equal(t, items[0].ResolvedBy, "human")
			testutil.Contains(t, items[0].ResolutionNote, "ran")
			testutil.True(t, items[0].Resolved)
			newApproval, allow, err := store.RequestResidentApproval(call, now.Add(2*time.Second))
			testutil.NoError(t, err)
			testutil.False(t, allow)
			testutil.True(t, newApproval.BoardID != a.BoardID)
			n, err := store.SweepResidentApprovals("second", now.Add(3*time.Second))
			testutil.NoError(t, err)
			testutil.Equal(t, n, 1)
			notices, err := store.PendingHeraBoardNotices()
			testutil.NoError(t, err)
			testutil.Equal(t, len(notices), 2)
			testutil.Contains(t, notices[0].Body, "[argus] Aaron approved")
			testutil.Contains(t, notices[1].Body, "lapsed")

			call.Launch = "second"
			withdraw, _, err := store.RequestResidentApproval(call, now.Add(4*time.Second))
			testutil.NoError(t, err)
			testutil.NoError(t, store.ResolveHeraBoardItem(withdraw.RoleID, withdraw.BoardID, "agent", "No longer needed"))
			testutil.ErrorIs(t, store.ResolveHeraBoardItem(withdraw.RoleID, withdraw.BoardID, "agent", ""), db.ErrResidentApproval)
			states, err := database.ResidentApprovalBoardStates(withdraw.RoleID)
			testutil.NoError(t, err)
			testutil.Equal(t, states[withdraw.BoardID].State, db.ApprovalWithdrawn)
			jobs, err := database.PendingBoardJobs()
			testutil.NoError(t, err)
			testutil.Equal(t, len(jobs), 0)
		})
	}
}

func TestTakkSoloArchiveClosesAllKinds(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	conn, _ := embeddedClient(t)
	store, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	task := &model.Task{ID: "solo", Name: "Solo", Status: model.StatusInProgress, Worktree: t.TempDir()}
	testutil.NoError(t, database.Add(task))
	var role int64
	for _, kind := range []string{"decision", "fyi", "action", "todo", db.HeraBoardKindTask} {
		patch := db.HeraBoardMetadataPatch{}
		switch kind {
		case "action":
			patch.Blocking = new(true)
		case db.HeraBoardKindTask:
			patch.Task = &db.HeraBoardTaskPatch{State: new(db.HeraBoardTaskPending)}
		}
		i, err := store.PostHeraTaskBoardItem(task.ID, kind, kind, "Details", patch)
		testutil.NoError(t, err)
		role = i.RoleID
	}
	testutil.NoError(t, database.SetArchived(task.ID, true))
	testutil.NoError(t, store.DrainNotices(t.Context()))
	items, err := store.ListHeraBoardItems(role, false)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 0)
	items, err = store.ListHeraBoardItems(role, true)
	testutil.NoError(t, err)
	testutil.Equal(t, len(items), 5)
	notices, err := database.HeraInbox(role)
	testutil.NoError(t, err)
	testutil.Equal(t, len(notices), 0)
	for _, item := range items {
		testutil.Equal(t, item.ResolvedBy, "task_archive")
		testutil.True(t, item.Read)
		testutil.Equal(t, item.ResolutionNote, "Task archived")
		if item.Kind == "action" {
			testutil.Equal(t, item.ResolutionChoice, "dropped")
			raw, err := conn.GetItem(t.Context(), item.ID)
			testutil.NoError(t, err)
			testutil.Equal(t, raw.Outcome, "done")
		}
	}
}
