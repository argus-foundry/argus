package tui

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/tui/widget"
)

func TestSmoke_TakkBoardOutageAndRecovery(t *testing.T) {
	d := testDBWithConfig(t, "[board]\nbackend = \"takk\"\n")
	var offline atomic.Bool
	store := boardtest.TakkForTUI(t, d, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if offline.Load() {
				http.Error(w, "temporarily offline", http.StatusServiceUnavailable)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	orch := seedHeraOrch(t, d, "recoverable")
	coord := seedHeraBoundRole(t, d, orch, "coord", db.HeraKindCoordinator, "tc")
	_, err := store.PostHeraBoardItem(coord.ID, "fyi", "Board comes back", "Body")
	testutil.NoError(t, err)
	app := New(d, agent.NewRunner(nil), false)
	sim, stop := wireApp(t, app)
	defer stop()
	sim.SetSize(180, 52)
	readUI(t, app.tapp, func() {
		app.enableAsyncHeraRefresh()
		app.switchTab(widget.TabHera)
		testutil.True(t, app.heraPage.SelectOrch(orch))
	})
	stopFeed := app.startTakkBoardFeed()
	defer stopFeed()
	frame := func() string { return screenText(sim, 180, 52) }
	waitForCond(t, app.tapp, "initial Takk board", func() bool { return strings.Contains(frame(), "Board comes back") })
	var published int
	readUI(t, app.tapp, func() { _, published = app.heraPage.AsyncStats() })

	// The write comes from a different Store. No local SQLite invalidation or
	// TUI mutation callback should be needed to rebuild the rail.
	_, err = store.PostHeraBoardItem(coord.ID, "fyi", "External arrival", "Body")
	testutil.NoError(t, err)
	waitForCond(t, app.tapp, "external event shows on TUI", func() bool {
		_, now := app.heraPage.AsyncStats()
		return now == published+1 && strings.Contains(frame(), "External arrival")
	})

	offline.Store(true)
	readUI(t, app.tapp, app.refreshBoardAfterMutation)
	waitForCond(t, app.tapp, "unavailable Takk board", func() bool {
		m := app.heraPage.Rail().Model()
		text := frame()
		return m.BoardUnavailable && strings.Contains(text, "board unavailable") &&
			strings.Contains(text, "recoverable") && !strings.Contains(text, "No open board items")
	})
	readUI(t, app.tapp, func() {
		testutil.ErrorIs(t, app.withBoardStore(func(_ board.Store) error {
			t.Error("board mutation ran against an unavailable store")
			return nil
		}), board.ErrBoardUnavailable)
	})

	offline.Store(false)
	readUI(t, app.tapp, app.refreshBoardAfterMutation)
	waitForCond(t, app.tapp, "Takk board recovered", func() bool {
		return strings.Contains(frame(), "External arrival") && !strings.Contains(frame(), "board unavailable")
	})
}
