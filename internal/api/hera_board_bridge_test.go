package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/bridge"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/notify"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBoardDismissalNotifyTick(t *testing.T) {
	boardtest.Each(t, func(t *testing.T, backend string) {
		for _, live := range []bool{true, false} {
			t.Run(fmt.Sprintf("bridge=%t", live), func(t *testing.T) {
				s, _, task := bridgeAuthorityServer(t)
				s.SetBoardStore(boardtest.Open(t, s.db, backend))
				orch, err := s.db.CreateHeraOrchestrator("board", "")
				testutil.NoError(t, err)
				role, _, err := s.db.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{OrchestratorID: orch.ID, Name: "coord", Kind: db.HeraKindCoordinator}, task.ID, task.Worktree)
				testutil.NoError(t, err)
				item, err := s.board.PostHeraBoardItem(role.ID, "decision", "Choose a release", "body")
				testutil.NoError(t, err)
				// Commit before notifier creation: the outbox must survive this gap.
				testutil.NoError(t, s.board.ResolveHeraBoardItem(role.ID, item.ID, "human", ""))
				testutil.NoError(t, s.board.ResolveHeraBoardItem(role.ID, item.ID, "human", ""))
				sess := &notifyIdleSession{}
				s.SetNotifier(notify.New(notify.AdaptRunner(func(string) notify.SessionHandleIface { return sess }), notifyNoFocus{}))
				if live {
					s.bridgeHub.Ingest(task.ID, []bridge.Event{{Type: bridge.TypeTurnComplete, Generation: "launch", SessionID: "session", Boot: "b", Seq: 1}}, time.Now())
				}
				boardtest.Drain(t, s.board)
				s.idleWatcherTick(newIdleWatcherState())
				mail, err := s.db.HeraInbox(role.ID)
				testutil.NoError(t, err)
				testutil.Equal(t, len(mail), 1)
				testutil.Equal(t, mail[0].DeliveryMode, db.HeraDeliveryIdleSubmit)
				if live {
					claim := s.notifier.ClaimBridge(task.ID, "launch", "b", time.Now())
					testutil.NotNil(t, claim)
					testutil.Contains(t, claim.Text, "[hera from Aaron (board)]")
					testutil.Contains(t, claim.Text, fmt.Sprintf("board decision #%d", item.ID))
					testutil.Equal(t, len(sess.writes), 0)
				} else {
					testutil.Equal(t, len(sess.writes), 3)
					testutil.Contains(t, string(sess.writes[1]), "[hera from Aaron (board)]")
				}
				w := httptest.NewRecorder()
				s.routes().ServeHTTP(w, authedReq("GET", "/api/tasks/"+task.ID+"/bridge/ui", ""))
				testutil.Equal(t, w.Code, 200)
				var got bridgeUISnapshot
				testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
				testutil.Equal(t, got.Messages[0].Sender, "Aaron (board)")
				testutil.Equal(t, got.Unread, 1)
				testutil.Equal(t, got.Bindings[0].BoardUnread, 0)
			})
		}
	})
}

func TestBridgeUIBoardSeparateFromMail(t *testing.T) {
	boardtest.Each(t, func(t *testing.T, backend string) {
		s, _, task := bridgeAuthorityServer(t)
		s.SetBoardStore(boardtest.Open(t, s.db, backend))
		orch, err := s.db.CreateHeraOrchestrator("board", "")
		testutil.NoError(t, err)
		role, _, err := s.db.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{OrchestratorID: orch.ID, Name: "coord", Kind: db.HeraKindCoordinator}, task.ID, task.Worktree)
		testutil.NoError(t, err)
		first, err := s.board.PostHeraBoardItem(role.ID, "decision", "Older", "body")
		testutil.NoError(t, err)
		_, err = s.board.PostHeraBoardItem(role.ID, "fyi", "Newer", "body")
		testutil.NoError(t, err)
		_, err = s.board.UpdateHeraBoardItem(role.ID, first.ID, "decision", "Newest edit", "updated")
		testutil.NoError(t, err)
		read, err := s.board.PostHeraBoardItem(role.ID, "fyi", "Read item", "body")
		testutil.NoError(t, err)
		testutil.NoError(t, s.board.ReadHeraBoardItem(role.ID, read.ID))
		resolved, err := s.board.PostHeraBoardItem(role.ID, "fyi", "Resolved item", "body")
		testutil.NoError(t, err)
		testutil.NoError(t, s.board.ResolveHeraBoardItem(role.ID, resolved.ID, "agent", ""))
		for i := 0; i < 2; i++ {
			w := httptest.NewRecorder()
			s.routes().ServeHTTP(w, authedReq("GET", "/api/tasks/"+task.ID+"/bridge/ui", ""))
			testutil.Equal(t, w.Code, 200)
			var got bridgeUISnapshot
			testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
			testutil.Equal(t, got.Unread, 0)
			testutil.Equal(t, got.Bindings[0].BoardUnread, 2)
			testutil.Equal(t, got.Bindings[0].BoardSubject, "Newest edit")
		}
		if backend != "sqlite" {
			return
		}
		testutil.NoError(t, s.db.WithTx(func(tx *sql.Tx) error { _, err := tx.Exec(`DROP TABLE hera_board_items`); return err }))
		w := httptest.NewRecorder()
		s.routes().ServeHTTP(w, authedReq("GET", "/api/tasks/"+task.ID+"/bridge/ui", ""))
		testutil.Equal(t, w.Code, 200)
		var got bridgeUISnapshot
		testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		testutil.Equal(t, got.Bindings[0].BoardUnread, 0)
		testutil.Equal(t, got.Bindings[0].BoardSubject, "")
	})
}

func TestBridgeUIKeepsMailAndContextDuringBoardOutage(t *testing.T) {
	s, _, task := bridgeAuthorityServer(t)
	orch, err := s.db.CreateHeraOrchestrator("board", "")
	testutil.NoError(t, err)
	role, _, err := s.db.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{
		OrchestratorID: orch.ID, Name: "coord", Kind: db.HeraKindCoordinator,
	}, task.ID, task.Worktree)
	testutil.NoError(t, err)
	worker, err := s.db.CreateHeraRole(db.CreateHeraRoleInput{OrchestratorID: orch.ID, Name: "worker", Kind: db.HeraKindWorker})
	testutil.NoError(t, err)
	_, err = s.db.SendHeraMessage(worker.ID, role.ID, "Still visible", "Worker handoff", nil)
	testutil.NoError(t, err)
	store, listener := boardtest.Takk(t, s.db)
	s.SetBoardStore(store)
	_, err = store.PostHeraBoardItem(role.ID, "decision", "Unavailable choice", "")
	testutil.NoError(t, err)
	listener.Close()
	bridgeStore := store.(interface{ DrainNotices(context.Context) error })
	testutil.Error(t, bridgeStore.DrainNotices(t.Context()))
	s.bridgeHub.Ingest(task.ID, []bridge.Event{{Type: bridge.TypeMeasure, Generation: "launch", SessionID: "session",
		Boot: "b", Seq: 1, Context: &bridge.Context{Tokens: new(int64(21)), Window: 100},
	}}, time.Now())
	w := httptest.NewRecorder()
	s.routes().ServeHTTP(w, authedReq("GET", "/api/tasks/"+task.ID+"/bridge/ui", ""))
	testutil.Equal(t, w.Code, 200)
	var got bridgeUISnapshot
	testutil.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	testutil.Equal(t, got.Settings.Band, s.db.Config().Bridge.Band)
	testutil.NotNil(t, got.Context)
	testutil.Equal(t, *got.Context.Tokens, int64(21))
	testutil.Equal(t, got.Unread, 1)
	testutil.Equal(t, got.Messages[0].Tldr, "Worker handoff")
	testutil.True(t, got.Bindings[0].BoardUnavailable)
	testutil.Equal(t, got.Bindings[0].BoardSubject, "")
	testutil.NotNil(t, got.Bindings[0].Workers)
}
