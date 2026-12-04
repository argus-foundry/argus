package board

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestTUISnapshotReadsOnlyChangedBoards(t *testing.T) {
	d, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, d.Close()) })
	var counts, lists, polls atomic.Int32
	conn, _ := embeddedClient(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/boards/counts"):
				counts.Add(1)
			case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/items"):
				lists.Add(1)
			case strings.HasSuffix(r.URL.Path, "/events"):
				polls.Add(1)
			}
			next.ServeHTTP(w, r)
		})
	})
	store, err := NewTakkStore(t.Context(), d, conn, humanPrincipal)
	testutil.NoError(t, err)
	post := func(name string) *db.HeraBoardItem {
		role := coordinator(t, d, name)
		item, err := store.PostHeraBoardItem(role, "fyi", name, "")
		testutil.NoError(t, err)
		return item
	}
	first, history := post("active"), post("closed")
	_, _, err = store.DismissHeraBoardItem(history.RoleID, history.ID, history.UpdatedAt, "")
	testutil.NoError(t, err)
	reset := func() { counts.Store(0); lists.Store(0); polls.Store(0) }
	reset()
	ctx := t.Context()
	source := &TUIStore{Store: store, takk: store}
	before, err := source.Refresh(ctx, nil)
	testutil.NoError(t, err)
	testutil.Equal(t, counts.Load(), 1)
	testutil.Equal(t, lists.Load(), 2)
	closed, err := before.Items(history.RoleID)
	testutil.NoError(t, err)
	testutil.Equal(t, len(closed), 1)
	testutil.True(t, closed[0].Resolved)

	reset()
	idle, err := source.Refresh(ctx, before)
	testutil.NoError(t, err)
	testutil.True(t, before == idle)
	testutil.Equal(t, polls.Load(), 1)
	testutil.Equal(t, counts.Load(), 0)
	testutil.Equal(t, lists.Load(), 0)

	testutil.NoError(t, store.ReadHeraBoardItem(first.RoleID, first.ID))
	newBoard := post("new")
	reset()
	after, err := source.Refresh(ctx, idle)
	testutil.NoError(t, err)
	testutil.Equal(t, after.Revision(), before.Revision()+1)
	testutil.Equal(t, counts.Load(), 1)
	testutil.Equal(t, lists.Load(), 2)
	items, err := after.Items(first.RoleID)
	testutil.NoError(t, err)
	testutil.True(t, items[0].Read)
	items, err = before.Items(first.RoleID)
	testutil.NoError(t, err)
	testutil.False(t, items[0].Read)
	items, err = after.Items(newBoard.RoleID)
	testutil.NoError(t, err)
	testutil.Equal(t, items[0].ID, newBoard.ID)
}
