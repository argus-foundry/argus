package tui

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/uxlog"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/daemon"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/tui/hera"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/gdamore/tcell/v2"
)

func TestSmoke_TakkBoardOutageAndRecovery(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "board.log")
	testutil.NoError(t, uxlog.Init(logPath))
	t.Cleanup(uxlog.Close)
	d := testDBWithConfig(t, "[board]\nbackend = \"takk\"\n")
	var offline atomic.Bool
	var failedPolls atomic.Int32
	store := boardtest.TakkForTUI(t, d, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if offline.Load() {
				if r.URL.Path == "/api/v1/events" || r.URL.Path == "/api/v1/events/head" {
					failedPolls.Add(1)
				}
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
		_, y, _, _ := app.heraPage.Rail().GetRect()
		rows := strings.Split(text, "\n")
		return m.BoardUnavailable && strings.Contains(rows[y], "board unavailable") &&
			strings.Contains(strings.Join(rows[y+1:], "\n"), "board unavailable") &&
			strings.Contains(text, "recoverable") && !strings.Contains(text, "No open board items")
	})
	readUI(t, app.tapp, func() {
		app.heraPage.Rail().RestoreExcursion()
		app.jumpToNextNeedsInput()
	})
	redrawUI(t, app)
	readUI(t, app.tapp, func() { testutil.Contains(t, frame(), "Board unavailable") })
	readUI(t, app.tapp, func() {
		testutil.ErrorIs(t, app.withBoardStore(func(_ board.Store) error {
			t.Error("board mutation ran against an unavailable store")
			return nil
		}), board.ErrBoardUnavailable)
	})

	readUI(t, app.tapp, app.refreshBoardAfterMutation)
	waitForCond(t, app.tapp, "second failed Takk poll", func() bool { return failedPolls.Load() >= 2 })
	offline.Store(false)
	readUI(t, app.tapp, app.refreshBoardAfterMutation)
	waitForCond(t, app.tapp, "Takk board recovered", func() bool {
		return strings.Contains(frame(), "External arrival") && !strings.Contains(frame(), "board unavailable")
	})
	raw, err := os.ReadFile(logPath)
	testutil.NoError(t, err)
	testutil.Equal(t, strings.Count(string(raw), "TUI feed unavailable"), 1)
	testutil.Equal(t, strings.Count(string(raw), "TUI feed recovered"), 1)
}

func TestHeraForceRecycleUsesTakkBoard(t *testing.T) {
	d := testDBWithConfig(t, "")
	store := boardtest.TakkForTUI(t, d, nil)
	orch := seedHeraOrch(t, d, "recycle")
	role := seedHeraBoundRole(t, d, orch, "coord", db.HeraKindCoordinator, "tc")
	item, err := store.PostHeraBoardItem(role.ID, "fyi", "Pending review", "Board note")
	testutil.NoError(t, err)
	source, err := board.OpenTUI(t.Context(), d, d.Config().Board)
	testutil.NoError(t, err)
	runner := &recordStartRunner{Runner: agent.NewRunner(nil), started: make(chan *model.Task, 1)}
	app := New(d, runner, false)
	app.takkBoard.store.Store(source)

	app.heraDoForceRecycle(&hera.RoleView{RoleID: role.ID})
	select {
	case restarted := <-runner.started:
		testutil.Contains(t, restarted.Prompt, fmt.Sprintf("- #%d [fyi] Pending review", item.ID))
		testutil.False(t, strings.Contains(restarted.Prompt, "Board unavailable"))
	default:
		t.Fatalf("force recycle never restarted: %s", app.statusbar.Error())
	}
}

func TestSmoke_TakkBoardMutationErrors(t *testing.T) {
	d := testDBWithConfig(t, "[board]\nbackend = \"takk\"\n")
	store := boardtest.TakkForTUI(t, d, nil)
	orch := seedHeraOrch(t, d, "mutation-errors")
	coord := seedHeraBoundRole(t, d, orch, "coord", db.HeraKindCoordinator, "tc")
	decision, err := store.PostHeraBoardItem(coord.ID, "decision", "Pick an option", "", &db.HeraBoardStructure{
		Options: []db.HeraBoardOption{{ID: "retry", Label: "Retry"}, {ID: "later", Label: "Later"}},
	})
	testutil.NoError(t, err)
	todo, err := store.PostHeraBoardItem(coord.ID, "todo", "Start this", "")
	testutil.NoError(t, err)
	source, err := board.OpenTUI(t.Context(), d, d.Config().Board)
	testutil.NoError(t, err)
	snapshot, err := source.Refresh(t.Context(), nil)
	testutil.NoError(t, err)
	app := New(d, agent.NewRunner(nil), false)
	sim, stop := wireApp(t, app)
	defer stop()
	sim.SetSize(180, 52)
	readUI(t, app.tapp, func() {
		// The active service is gone before the UI replaces its last frame.
		app.heraPage.SetBoardSnapshot(snapshot)
		app.switchTab(widget.TabHera)
		testutil.True(t, app.heraPage.SelectOrch(orch))
		app.heraPage.Machine().SetRegion(hera.FocusAgent)
	})
	assertKeyError := func(key rune, want string) {
		t.Helper()
		sim.InjectKey(tcell.KeyRune, key, 0)
		waitForCond(t, app.tapp, want, func() bool { return app.statusbar.Error() == want })
	}
	assertKeyError('d', "Board defer failed: board unavailable")
	sim.InjectKey(tcell.KeyRune, 'D', 0) // Visibility is local and leaves the decision selectable.
	syncUI(t, app.tapp)
	assertKeyError('1', fmt.Sprintf("Could not answer #%d: board unavailable", decision.ID))
	assertKeyError('x', "Board update failed: board unavailable")
	readUI(t, app.tapp, func() { app.statusbar.SetError("") })
	go app.completeHeraBoardItem(todo, "start")
	waitForCond(t, app.tapp, "start error", func() bool {
		return app.statusbar.Error() == "Board update failed: board unavailable"
	})
	readUI(t, app.tapp, func() { app.confirmResidentApproval(decision, false) })
	assertKeyError('y', "Approval failed: board unavailable")
}

func TestSmoke_TakkUnavailableOnTaskBoardAndResidentBox(t *testing.T) {
	d := testDBWithConfig(t, "[board]\nbackend = \"takk\"\n")
	testutil.NoError(t, d.SetConfigValue("ui.task_board_display", "all"))
	testutil.NoError(t, d.SetConfigValue("resident.enabled", "true"))
	testutil.NoError(t, d.SetConfigValue("resident.name", "Solo"))
	resident, _, err := d.EnsureResidentTask(t.TempDir())
	testutil.NoError(t, err)
	_, err = d.EnsureResidentOrchestrator(resident.ID)
	testutil.NoError(t, err)
	task := &model.Task{ID: "solo-task", Name: "Solo task", Status: model.StatusComplete}
	testutil.NoError(t, d.Add(task))
	store := boardtest.TakkForTUI(t, d, nil)
	_, err = store.PostHeraTaskBoardItem(task.ID, "decision", "Prior item", "", db.HeraBoardMetadataPatch{})
	testutil.NoError(t, err)
	app := New(d, agent.NewRunner(nil), false)
	app.residentStateFn = func() (daemon.ResidentStateResp, error) { return daemon.ResidentStateResp{}, nil }
	sim, stop := wireApp(t, app)
	defer stop()
	sim.SetSize(180, 52)
	readUI(t, app.tapp, func() {
		app.onTaskSelect(task, false)
		app.residentSt.boardUnread = 3
	})
	go app.onTick()
	waitForCond(t, app.tapp, "task board and resident box show outage", func() bool {
		if !app.taskBoard.open || !app.residentSt.boardUnavailable {
			return false
		}
		_, y, _, _ := app.taskBoard.panel.GetRect()
		rows := strings.Split(screenText(sim, 180, 52), "\n")
		return strings.Contains(rows[y+1], "board unavailable")
	})
	readUI(t, app.tapp, func() {
		testutil.Equal(t, app.residentSt.boardUnread, 0)
		box := drawSim(t)
		box.SetSize(70, 6)
		app.residentBox.SetRect(0, 0, 70, 6)
		app.residentBox.Draw(box)
		box.Show()
		testutil.Contains(t, screenText(box, 70, 6), "Solo · board unavailable")
	})
}

func TestSmoke_TakkBoardStartupKeepsNavigationResponsive(t *testing.T) {
	d := testDBWithConfig(t, "[board]\nbackend = \"takk\"\n")
	var pause atomic.Bool
	requested, release := make(chan struct{}, 1), make(chan struct{})
	boardtest.TakkForTUI(t, d, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if pause.Load() {
				select {
				case requested <- struct{}{}:
				default:
				}
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	})
	app := New(d, agent.NewRunner(nil), false)
	_, stop := wireApp(t, app)
	defer stop()
	defer close(release)
	pause.Store(true)
	stopFeed := app.startTakkBoardFeed()
	defer stopFeed()
	select {
	case <-requested:
	case <-time.After(uiTimeout):
		t.Fatal("Takk snapshot request did not start")
	}

	done := make(chan bool, 1)
	go app.tapp.QueueUpdateDraw(func() {
		unavailableBeforeTabEntry := app.heraPage.Rail().Model().BoardUnavailable
		app.switchTab(widget.TabHera)
		app.openJumpSwitcher()
		done <- unavailableBeforeTabEntry && app.mode == modeJumpSwitcher && app.heraPage.Rail().Model().BoardUnavailable
	})
	select {
	case usable := <-done:
		testutil.True(t, usable)
	case <-time.After(uiTimeout):
		t.Fatal("TUI navigation waited for the blocked Takk service")
	}
}

func primeTakkBoard(t *testing.T, app *App, d *db.DB) {
	t.Helper()
	source, err := board.OpenTUI(t.Context(), d, d.Config().Board)
	testutil.NoError(t, err)
	snapshot, err := source.Refresh(t.Context(), nil)
	testutil.NoError(t, err)
	app.takkBoard.store.Store(source)
	app.takkBoard.snapshot.Store(snapshot)
	app.heraPage.SetBoardSnapshot(snapshot)
	app.heraPage.Refresh()
}

func primeTakkPage(t *testing.T, page *hera.HeraPage, d *db.DB) {
	t.Helper()
	source, err := board.OpenTUI(t.Context(), d, d.Config().Board)
	testutil.NoError(t, err)
	snapshot, err := source.Refresh(t.Context(), nil)
	testutil.NoError(t, err)
	page.UseBoardSnapshots()
	page.SetBoardSnapshot(snapshot)
}

// [board] enabled = false: the App wires no feed, reports the disabled state on
// every read/write path, raises no unavailable marker, and the Hera page says so.
func TestApp_BoardDisabled(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	d, err := db.Open(filepath.Join(dir, "data.sql"))
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	testutil.NoError(t, os.WriteFile(filepath.Join(dir, config.FileName), []byte("[board]\nenabled = false\n"), 0o600))
	app := New(d, agent.NewRunner(nil), false)
	testutil.True(t, app.boardDisabled)
	testutil.True(t, app.takkBoard == nil) // no feed goroutine to poll or log
	_, err = app.readBoardItems(1)
	testutil.ErrorIs(t, err, board.ErrBoardDisabled)
	err = app.withBoardStore(func(board.Store) error { t.Fatal("must not run"); return nil })
	testutil.ErrorIs(t, err, board.ErrBoardDisabled)
	unread, err := app.readResidentBoardUnread()
	testutil.NoError(t, err) // not an outage marker
	testutil.Equal(t, unread, 0)
	testutil.Equal(t, app.heraPage.Rail().Model().BoardUnavailable, false)
}
