package board

import (
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/db"
	heramodel "github.com/argus-foundry/argus/internal/hera/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestMintDecideTicket(t *testing.T) {
	var failedRoute atomic.Pointer[string]
	conn, _ := embeddedClient(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if route := failedRoute.Load(); route != nil && *route == r.URL.Path {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	role := coordinator(t, database, "Release")
	store, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	item, err := store.PostHeraBoardItem(role, "decision", "Release decision", "Context")
	testutil.NoError(t, err)
	rows := []heramodel.BoardCoordinator{{RoleID: role, Orchestrator: "Release"}}
	for _, tc := range []struct {
		name, failedRoute string
		role, item        int64
		err               error
	}{
		{name: "visible focus", role: role, item: item.ID},
		{name: "invisible role", role: role + 1, err: db.ErrHeraBoardNotFound},
		{name: "missing item", role: role, item: item.ID + 1, err: db.ErrHeraBoardNotFound},
		{name: "item lookup outage", role: role, item: item.ID, failedRoute: fmt.Sprintf("/api/v1/items/%d", item.ID), err: ErrBoardUnavailable},
		{name: "ticket mint outage", role: role, failedRoute: "/api/v1/human-tickets", err: ErrBoardUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			failedRoute.Store(&tc.failedRoute)
			ticket, selected, err := store.MintDecideTicket(t.Context(), rows, tc.role, tc.item)
			testutil.ErrorIs(t, err, tc.err)
			if tc.err == nil {
				testutil.True(t, ticket != "")
				b, err := conn.GetBoard(t.Context(), store.cachedBoard(role).ID)
				testutil.NoError(t, err)
				testutil.Equal(t, b.Title, "Release")
				testutil.Equal(t, selected, b.ID)
			} else {
				testutil.Equal(t, ticket, "")
			}
		})
	}
	rows[0].ParentRoleID = new(role + 1)
	_, _, err = store.MintDecideTicket(t.Context(), rows, role, item.ID)
	testutil.Error(t, err)
	testutil.Contains(t, err.Error(), "no preceding parent")
}

func TestMintDecideTicketOnSlowLargeRail(t *testing.T) {
	if testing.Short() {
		t.Skip("waits through the former four-second provisioning deadline")
	}
	var firstBoard sync.Once
	conn, _ := embeddedClient(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost && r.URL.Path == "/api/v1/boards" {
				firstBoard.Do(func() {
					select {
					case <-time.After(boardRequestTimeout + 200*time.Millisecond):
					case <-r.Context().Done():
					}
				})
			}
			next.ServeHTTP(w, r)
		})
	})
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	store, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	rows := make([]heramodel.BoardCoordinator, 150)
	for i := range rows {
		rows[i] = heramodel.BoardCoordinator{RoleID: int64(i + 1), Orchestrator: fmt.Sprintf("Team %03d", i)}
	}
	ticket, selected, err := store.MintDecideTicket(t.Context(), rows, rows[149].RoleID, 0)
	testutil.NoError(t, err)
	testutil.True(t, ticket != "")
	testutil.True(t, selected > 0)
	testutil.Equal(t, len(store.boards), 150)
}

func TestRefreshDecideNavigationHidesAbsentBoards(t *testing.T) {
	var updates atomic.Int64
	conn, _ := embeddedClient(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPatch {
				updates.Add(1)
			}
			next.ServeHTTP(w, r)
		})
	})
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	store, err := NewTakkStore(t.Context(), database, conn, humanPrincipal)
	testutil.NoError(t, err)
	rows := []heramodel.BoardCoordinator{
		{RoleID: 10, Orchestrator: "Parent"},
		{RoleID: 11, Orchestrator: "Child", ParentRoleID: new(int64(10))},
		{RoleID: 12, OwnerKind: "task", TaskName: "Solo task"},
		{RoleID: 13, Orchestrator: "Sibling"},
	}
	testutil.NoError(t, store.SyncNavigation(t.Context(), rows))
	filtered := []heramodel.BoardCoordinator{
		rows[3], {RoleID: 14, Orchestrator: "Unprovisioned"},
	}
	updates.Store(0)
	testutil.NoError(t, store.RefreshDecideNavigation(t.Context(), filtered))
	testutil.Equal(t, updates.Load(), int64(4))
	updates.Store(0)
	testutil.NoError(t, store.RefreshDecideNavigation(t.Context(), filtered))
	testutil.Equal(t, updates.Load(), int64(0))
	for _, row := range rows {
		t.Run(fmt.Sprint(row.RoleID), func(t *testing.T) {
			b, err := conn.GetBoard(t.Context(), store.cachedBoard(row.RoleID).ID)
			testutil.NoError(t, err)
			testutil.Equal(t, b.Hidden, row.RoleID != 13)
		})
	}
	testutil.Equal(t, store.cachedBoard(14).ID, int64(0))
	testutil.NoError(t, store.RefreshDecideNavigation(t.Context(), rows))
	parent := store.cachedBoard(10).ID
	child, err := conn.GetBoard(t.Context(), store.cachedBoard(11).ID)
	testutil.NoError(t, err)
	testutil.False(t, child.Hidden)
	testutil.Equal(t, child.ParentBoardID, parent)
}
