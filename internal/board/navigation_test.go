package board

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
)

func TestTakkDuplicateBoardsKeepBothOpenHistories(t *testing.T) {
	conn, _ := embeddedClient(t)
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	role := coordinator(t, database, "duplicate")
	for n, solo := range []bool{true, false} {
		b, err := conn.CreateBoard(t.Context(), client.CreateBoardRequest{
			Name: fmt.Sprintf("duplicate-%t", solo), ExternalKey: roleKey(role, solo),
		})
		testutil.NoError(t, err)
		now := time.Now().UTC()
		_, err = conn.ImportItems(t.Context(), []client.ImportItem{{Item: client.Item{
			ID: int64(n + 1), BoardID: b.ID, Kind: "fyi", KindVersion: 2, Subject: "Keep this history",
			State: "open", CreatedAt: now, UpdatedAt: now,
		}}})
		testutil.NoError(t, err)
	}
	_, err = NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	testutil.Contains(t, err.Error(), "has open items on boards")
	list, err := conn.ListBoards(t.Context(), client.BoardListQuery{})
	testutil.NoError(t, err)
	testutil.Equal(t, len(list.Boards), 2)
	for _, b := range list.Boards {
		owner, ok := RoleForExternalKey(b.ExternalKey)
		testutil.Equal(t, ok, true)
		testutil.Equal(t, owner, role)
		testutil.Equal(t, b.Hidden, false)
	}
}

func TestTakkDuplicateReconciliationRetriesAndPreservesHistory(t *testing.T) {
	var failedPath atomic.Pointer[string]
	conn, _ := embeddedClient(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if path := failedPath.Load(); path != nil && r.URL.Path == *path {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	role := coordinator(t, database, "duplicate")
	closed, err := conn.CreateBoard(t.Context(), client.CreateBoardRequest{Name: "closed", ExternalKey: roleKey(role, true)})
	testutil.NoError(t, err)
	open, err := conn.CreateBoard(t.Context(), client.CreateBoardRequest{Name: "open", ExternalKey: roleKey(role, false)})
	testutil.NoError(t, err)
	now := time.Now().UTC()
	_, err = conn.ImportItems(t.Context(), []client.ImportItem{
		{Item: client.Item{ID: 1, BoardID: closed.ID, Kind: "fyi", KindVersion: 2, Subject: "Closed history",
			State: "resolved", Terminal: true, CreatedAt: now, UpdatedAt: now}},
		{Item: client.Item{ID: 2, BoardID: open.ID, Kind: "fyi", KindVersion: 2, Subject: "Unfinished history",
			State: "open", DeferredAt: &now, CreatedAt: now, UpdatedAt: now}},
	})
	testutil.NoError(t, err)
	for _, tc := range []struct{ path, want string }{
		{"/api/v1/boards/counts", "count duplicate boards"},
		{fmt.Sprintf("/api/v1/boards/%d", closed.ID), "hide duplicate board"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			failedPath.Store(&tc.path)
			_, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
			testutil.ErrorIs(t, err, ErrBoardUnavailable)
			testutil.Contains(t, err.Error(), tc.want)
			failedPath.Store(nil)
			got, err := conn.GetBoard(t.Context(), closed.ID)
			testutil.NoError(t, err)
			testutil.Equal(t, got.ExternalKey, closed.ExternalKey)
			testutil.Equal(t, got.Hidden, false)
		})
	}
	_, err = NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	reopened, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	testutil.Equal(t, reopened.cachedBoard(role).ID, open.ID)
	testutil.Equal(t, reopened.aliases[closed.ID].Hidden, true)
	archived, err := conn.GetItem(t.Context(), 1)
	testutil.NoError(t, err)
	testutil.Equal(t, archived.BoardID, closed.ID)
	testutil.Equal(t, archived.Body, "")
	testutil.Equal(t, archived.Subject, "Closed history")
}

func TestTakkPromotionRecoversFailedRekey(t *testing.T) {
	var fail atomic.Bool
	s, _ := takkFixture(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if fail.Load() && r.Method == http.MethodPatch && r.URL.Path == "/api/v1/boards/1" {
				http.Error(w, "Takk unavailable", http.StatusServiceUnavailable)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	testutil.NoError(t, s.database.Add(&model.Task{ID: "solo", Name: "Standalone", Status: model.StatusInProgress}))
	item, err := s.PostHeraTaskBoardItem("solo", "fyi", "Keep this item", "", db.HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	board, err := s.roleBoard(t.Context(), item.RoleID, false)
	testutil.NoError(t, err)
	fail.Store(true)
	orch, role, _, err := s.PromoteHeraTaskBoard("solo", "promoted", "", "coord", "")
	testutil.NoError(t, err)
	unchanged, err := s.client.GetBoard(t.Context(), board.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, unchanged.ExternalKey, roleKey(role.ID, true))
	fail.Store(false)
	testutil.NoError(t, s.SyncNavigation(t.Context(), []heramodel.BoardCoordinator{{RoleID: role.ID, Orchestrator: orch.Name}}))
	repaired, err := s.client.GetBoard(t.Context(), board.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, repaired.ExternalKey, roleKey(role.ID, false))
	testutil.Equal(t, repaired.Title, orch.Name)
	current, err := s.client.GetItem(t.Context(), item.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, current.BoardID, board.ID)
}

func TestTakkSoloReservationNeedsExternalBoard(t *testing.T) {
	var fail atomic.Bool
	s, _ := takkFixture(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if fail.Load() && r.Method == http.MethodPost && r.URL.Path == "/api/v1/boards" {
				http.Error(w, "Takk unavailable", http.StatusServiceUnavailable)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	testutil.NoError(t, s.database.Add(&model.Task{ID: "solo", Name: "Standalone", Status: model.StatusInProgress}))
	fail.Store(true)
	_, err := s.PostHeraTaskBoardItem("solo", "fyi", "Cannot provision", "", db.HeraBoardMetadataPatch{})
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	_, err = s.HeraTaskBoard("solo")
	testutil.ErrorIs(t, err, db.ErrHeraNotFound)

	fail.Store(false)
	item, err := s.PostHeraTaskBoardItem("solo", "fyi", "Provisioned", "", db.HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	binding, err := s.HeraTaskBoard("solo")
	testutil.NoError(t, err)
	testutil.Equal(t, binding.RoleID, item.RoleID)
}

func TestTakkAbsentRolesShareOneMappingRefresh(t *testing.T) {
	var calls atomic.Int32
	var store atomic.Pointer[takkStore]
	s, _ := takkFixture(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.URL.Path == "/api/v1/boards" {
				calls.Add(1)
				if active := store.Load(); active != nil {
					if active.boardsMu.TryLock() {
						active.boardsMu.Unlock()
					} else {
						t.Error("mapping cache is locked across HTTP")
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	})
	store.Store(s)
	expireBoardCache(s)
	for id := range int64(10) {
		items, err := s.ListHeraBoardItems(id+100, false)
		testutil.NoError(t, err)
		testutil.Equal(t, len(items), 0)
	}
	_, err := s.HeraBoardOpenCounts()
	testutil.NoError(t, err)
	_, err = s.ListOpenHeraBoardTasks()
	testutil.NoError(t, err)
	testutil.Equal(t, calls.Load(), int32(2))
}

func TestNavigationSync(t *testing.T) {
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	rootID := coordinator(t, database, "root")
	childID := coordinator(t, database, "child")
	hiddenID := coordinator(t, database, "hidden")
	conn, _ := embeddedClient(t)
	s, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	hidden, err := s.roleBoard(t.Context(), hiddenID, true)
	testutil.NoError(t, err)
	root, err := database.HeraRole(rootID)
	testutil.NoError(t, err)
	child, err := database.HeraRole(childID)
	testutil.NoError(t, err)
	m := heramodel.Model{
		Active: []heramodel.OrchView{
			{ID: root.OrchestratorID, Name: "Root", Roles: []heramodel.RoleView{{RoleID: rootID, OrchID: root.OrchestratorID, Kind: db.HeraKindCoordinator}}},
			{ID: child.OrchestratorID, Name: "Nested", Roles: []heramodel.RoleView{{RoleID: childID, OrchID: child.OrchestratorID, Kind: db.HeraKindCoordinator}}},
		},
		ExplicitLinks: map[int64]db.HeraOrchLink{
			child.OrchestratorID: {ParentOrchestratorID: root.OrchestratorID, ParentRoleID: rootID},
		},
	}
	rows := m.BoardNavigation()
	testutil.Equal(t, len(rows), 2)
	testutil.NoError(t, s.SyncNavigation(t.Context(), rows))
	testutil.NoError(t, s.SyncNavigation(t.Context(), rows))
	rootBoard, err := s.roleBoard(t.Context(), rootID, false)
	testutil.NoError(t, err)
	childBoard, err := s.roleBoard(t.Context(), childID, false)
	testutil.NoError(t, err)
	hidden, err = conn.GetBoard(t.Context(), hidden.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, childBoard.ParentBoardID, rootBoard.ID)
	testutil.Equal(t, childBoard.Title, "Nested")
	testutil.Equal(t, childBoard.SortOrder, 1)
	testutil.Equal(t, hidden.Hidden, true)
	testutil.Equal(t, rootBoard.ExternalKey, roleKey(rootID, false))
	testutil.Equal(t, rootBoard.Hidden, false)

	// Reconstruct from external keys after a restart, including the hidden row.
	restarted, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	fromCache, err := restarted.roleBoard(t.Context(), childID, false)
	testutil.NoError(t, err)
	testutil.Equal(t, fromCache, childBoard)
}
