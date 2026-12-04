package board

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
)

func TestOpenTUIReadsReplacedEndpointAndCredential(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx := t.Context()
	d, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, d.Close()) })
	dir := takkconn.DataDir()
	cfg := config.BoardConfig{Backend: "takk"}
	_, err = OpenTUI(ctx, d, cfg)
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	target := takkconn.MigrationTarget(cfg, dir)
	testutil.NoError(t, d.SetBoardMigrationStatus(ctx, target, db.BoardMigrationMarker{Done: true}))
	_, err = OpenTUI(ctx, d, cfg)
	testutil.ErrorIs(t, err, ErrBoardUnavailable)
	testutil.NoError(t, os.MkdirAll(dir, 0o700))
	publish := func(url, token string) {
		t.Helper()
		raw, err := json.Marshal(takkconn.Endpoint{URL: url, HumanID: humanPrincipal})
		testutil.NoError(t, err)
		testutil.NoError(t, os.WriteFile(filepath.Join(dir, takkconn.EndpointFileName), raw, 0o600))
		testutil.NoError(t, os.WriteFile(filepath.Join(dir, takkconn.TokenFileName), []byte(token), 0o600))
	}

	initial, oldToken := embeddedService(t)
	publish(initial.URL, oldToken)
	old, err := OpenTUI(ctx, d, cfg)
	testutil.NoError(t, err)
	snapshot, err := old.Refresh(ctx, nil)
	testutil.NoError(t, err)
	testutil.Equal(t, snapshot.Revision(), 1)
	initial.Close()
	_, err = old.Refresh(ctx, snapshot)
	testutil.ErrorIs(t, err, ErrBoardUnavailable)

	replacement, newToken := embeddedService(t)
	testutil.True(t, oldToken != newToken)
	publish(replacement.URL, newToken)
	reopened, err := OpenTUI(ctx, d, cfg)
	testutil.NoError(t, err)
	snapshot, err = reopened.Refresh(ctx, nil)
	testutil.NoError(t, err)
	testutil.Equal(t, snapshot.Revision(), 1)
}

func TestTUISnapshotDoesNotReplayEventsOrLongHumanHistory(t *testing.T) {
	var heads, events, active, recent, finished atomic.Int32
	var closeOnHistory atomic.Pointer[db.HeraBoardItem]
	var writer *takkStore
	store, role := takkFixture(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/events/head"):
				heads.Add(1)
			case strings.HasSuffix(r.URL.Path, "/events"):
				events.Add(1)
			case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/items"):
				q := r.URL.Query()
				switch {
				case q.Get("order") == client.OrderRecentTerminal && q.Get("exclude_kind") == takkTaskKind && q.Get("limit") == "8":
					recent.Add(1)
					if item := closeOnHistory.Swap(nil); item != nil {
						testutil.NoError(t, writer.ResolveHeraBoardItem(item.RoleID, item.ID, "human", ""))
					}
				case q.Get("order") == client.OrderRecentTerminal && q.Get("kind") == takkTaskKind:
					finished.Add(1)
				case q.Get("include_closed") == "false":
					active.Add(1)
				default:
					t.Errorf("unexpected list query %s", r.URL.RawQuery)
				}
			}
			next.ServeHTTP(w, r)
		})
	})
	writer = store
	var tasks []int64
	for i := range 52 {
		task, err := store.PostHeraBoardItemWithMetadata(role, db.HeraBoardKindTask, fmt.Sprintf("Older finished Task %02d", i), "",
			db.HeraBoardMetadataPatch{Task: &db.HeraBoardTaskPatch{State: new(db.HeraBoardTaskPending)}})
		testutil.NoError(t, err)
		testutil.NoError(t, store.ResolveHeraBoardWorkItem(role, task.ID, "dropped", "Deferred to a later release"))
		tasks = append(tasks, task.ID)
	}
	var latest []int64
	for i := range 115 {
		item, err := store.PostHeraBoardItem(role, "fyi", fmt.Sprintf("History %03d", i), "")
		testutil.NoError(t, err)
		testutil.NoError(t, store.ResolveHeraBoardItem(role, item.ID, "human", ""))
		latest = append(latest, item.ID)
	}
	open, err := store.PostHeraBoardItem(role, "fyi", "Current item", "")
	testutil.NoError(t, err)
	active.Store(0)
	events.Store(0)

	ctx := t.Context()
	source := &TUIStore{Store: store, takk: store}
	snapshot, err := source.Refresh(ctx, nil)
	testutil.NoError(t, err)
	testutil.Equal(t, heads.Load(), 1)
	testutil.Equal(t, events.Load(), 0)
	testutil.Equal(t, active.Load(), 1)
	testutil.Equal(t, recent.Load(), 1)
	testutil.Equal(t, finished.Load(), 2)
	assertContents := func(snapshot *TUISnapshot, read bool) {
		t.Helper()
		items, err := snapshot.Items(role)
		testutil.NoError(t, err)
		testutil.Equal(t, len(items), 9+len(tasks))
		if len(items) != 9+len(tasks) {
			t.FailNow()
		}
		testutil.Equal(t, items[0].ID, open.ID)
		testutil.Equal(t, items[0].Read, read)
		for i, id := range latest[len(latest)-8:] {
			testutil.Equal(t, items[i+1].ID, id)
		}
		for i, id := range tasks {
			testutil.Equal(t, items[i+9].ID, id)
			testutil.True(t, items[i+9].Resolved)
		}
	}
	assertContents(snapshot, false)

	testutil.NoError(t, store.ReadHeraBoardItem(role, open.ID))
	active.Store(0)
	changed, err := source.Refresh(ctx, snapshot)
	testutil.NoError(t, err)
	testutil.Equal(t, heads.Load(), 1)
	testutil.Equal(t, events.Load(), 1)
	testutil.Equal(t, active.Load(), 1)
	testutil.Equal(t, recent.Load(), 2)
	testutil.Equal(t, finished.Load(), 4)
	assertContents(changed, true)

	// A response arrives after the open list but before the history page.
	// Show the finished projection once, and consume its event on the next
	// poll without publishing another revision for the same response.
	closeOnHistory.Store(open)
	concurrent, err := source.Refresh(ctx, nil)
	testutil.NoError(t, err)
	items, err := concurrent.Items(role)
	testutil.NoError(t, err)
	matches := 0
	for _, item := range items {
		if item.ID == open.ID {
			matches++
			testutil.True(t, item.Resolved)
		}
	}
	testutil.Equal(t, matches, 1)
	next, err := source.Refresh(ctx, concurrent)
	testutil.NoError(t, err)
	testutil.Equal(t, next.Revision(), concurrent.Revision())
}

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
