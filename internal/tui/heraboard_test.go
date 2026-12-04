package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/app/agentview"
	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/board/boardtest"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/tui/hera"
	"github.com/argus-foundry/argus/internal/tui/keymap"
	"github.com/gdamore/tcell/v2"
)

// This exercises the actual app event loop and asynchronous DB callbacks; the
// only substitute is the PTY adapter, so no real agent or daemon is involved.
func TestSmoke_CoordinatorBoard(t *testing.T) {
	boardtest.Each(t, smokeCoordinatorBoard)
}

func smokeCoordinatorBoard(t *testing.T, backend string) {
	t.Setenv("HOME", t.TempDir())
	d := testDBWithConfig(t, "[board]\nbackend = \""+backend+"\"\n")
	store := board.SQLite(d)
	if backend == "takk" {
		store = boardtest.TakkForTUI(t, d, nil)
	}
	task := &model.Task{Name: "coord", Worktree: t.TempDir(), Status: model.StatusInProgress}
	testutil.NoError(t, d.Add(task))
	o, err := d.CreateHeraOrchestrator("board", "")
	testutil.NoError(t, err)
	role, _, err := d.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{OrchestratorID: o.ID, Name: "coord", Kind: db.HeraKindCoordinator}, task.ID, task.Worktree)
	testutil.NoError(t, err)
	item, err := store.PostHeraBoardItem(role.ID, "decision", "Choose rollout", "Expanded body visible")
	testutil.NoError(t, err)
	sess := &recordingWriteSession{fakeKickSession: &fakeKickSession{alive: true}}
	runner := &bounceTestRunner{Runner: agent.NewRunner(nil), sessions: map[string]agent.SessionHandle{task.ID: sess}}
	app := New(d, runner, false)
	sim, stop := wireApp(t, app)
	defer stop()
	stopBoard := app.startTakkBoardFeed()
	defer stopBoard()
	sim.SetSize(240, 50)
	sim.InjectKey(tcell.KeyRune, '2', 0)
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() { testutil.Equal(t, app.heraPage.SelectOrch(o.ID), true) })
	coord := func() *hera.RoleView {
		m := app.heraPage.Rail().Model()
		return m.OrchByID(o.ID).CoordRole()
	}
	waitForCond(t, app.tapp, "coordinator board ready", func() bool {
		return coord().BoardUnread == 1
	})
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() {
		w, h := sim.Size()
		testutil.Contains(t, screenText(sim, w, h), "⌘→ open board · p plan")
	})
	sim.InjectKey(tcell.KeyRight, 0, tcell.ModCtrl|tcell.ModAlt)
	syncUI(t, app.tapp)
	sim.InjectKey(tcell.KeyRight, 0, tcell.ModCtrl|tcell.ModAlt)
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() {
		testutil.Equal(t, app.heraPage.Machine().State(), hera.FocusAgent)
		testutil.Equal(t, app.tapp.GetFocus() == app.heraPage, true)
		w, h := sim.Size()
		testutil.Contains(t, screenText(sim, w, h), "Choose rollout")
		testutil.Contains(t, screenText(sim, w, h), "←/→ tabs · j/k move · ⏎ expand · r reply · x clear · c copy · d defer · D deferred")
	})
	sim.InjectKey(tcell.KeyRune, 'd', 0)
	syncUI(t, app.tapp)
	waitForCond(t, app.tapp, "board deferred and hidden", func() bool {
		w, h := sim.Size()
		text := screenText(sim, w, h)
		return strings.Contains(text, "1 deferred") && !strings.Contains(text, "Choose rollout")
	})
	sim.InjectKey(tcell.KeyRune, 'D', 0)
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() { w, h := sim.Size(); testutil.Contains(t, screenText(sim, w, h), "Choose rollout") })
	sim.InjectKey(tcell.KeyRune, 'd', 0)
	syncUI(t, app.tapp)
	waitForCond(t, app.tapp, "board restored", func() bool {
		r := coord()
		return r.BoardUnread == 1 && r.BoardItems[0].DeferredAt == nil
	})
	sim.InjectKey(tcell.KeyRune, 'D', 0)
	syncUI(t, app.tapp)
	var decideRole, decideFocus int64
	readUI(t, app.tapp, func() {
		app.heraPage.OnBoardDecide = func(role, focus int64) { decideRole = role; decideFocus = focus }
	})
	sim.InjectKey(tcell.KeyRune, 'o', 0)
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() {
		testutil.Equal(t, decideRole, role.ID)
		testutil.Equal(t, decideFocus, item.ID)
		testutil.Equal(t, len(sess.writes), 0)
	})
	sim.InjectKey(tcell.KeyCtrlQ, 0, 0)
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() {
		testutil.Equal(t, app.heraPage.Machine().State(), hera.FocusRail)
		w, h := sim.Size()
		testutil.Contains(t, screenText(sim, w, h), "⌘→ open board · p plan")
	})
	keys, warnings := keymap.Build(config.Keybindings{HeraBoard: map[string]string{"reply": "a"}})
	testutil.Equal(t, len(warnings), 0)
	readUI(t, app.tapp, func() { app.heraPage.Keys = func() *keymap.Keymap { return keys } })
	sim.InjectKey(tcell.KeyRight, 0, tcell.ModCtrl|tcell.ModAlt)
	sim.InjectKey(tcell.KeyRight, 0, tcell.ModCtrl|tcell.ModAlt)
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() {
		w, h := sim.Size()
		testutil.Contains(t, screenText(sim, w, h), "←/→ tabs · j/k move · ⏎ expand · a reply · x clear · c copy · d defer · D deferred")
	})
	sim.InjectKey(tcell.KeyEnter, 0, 0)
	syncUI(t, app.tapp)
	waitForCond(t, app.tapp, "board marked read", func() bool {
		r := coord()
		return len(r.BoardItems) == 1 && r.BoardItems[0].Read
	})
	readUI(t, app.tapp, func() { w, h := sim.Size(); testutil.Contains(t, screenText(sim, w, h), "Expanded body visible") })
	sim.InjectKey(tcell.KeyRune, 'a', 0)
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() {
		testutil.Equal(t, app.heraPage.Machine().State(), hera.FocusCoord)
		if len(sess.writes) != 1 {
			t.Fatalf("reply writes = %d, want 1", len(sess.writes))
		}
		testutil.Equal(t, string(sess.writes[0]), fmt.Sprintf("\x1b[200~Re: Choose rollout (#%d)\n\n\x1b[201~", item.ID))
		testutil.Equal(t, sess.origins[0], agentview.OriginUser)
	})
	sim.InjectKey(tcell.KeyRight, 0, tcell.ModCtrl|tcell.ModAlt)
	syncUI(t, app.tapp)
	sim.InjectKey(tcell.KeyRune, 'x', 0)
	syncUI(t, app.tapp)
	waitForCond(t, app.tapp, "board dismissed", func() bool {
		r := coord()
		return len(r.BoardItems) == 1 && r.BoardItems[0].Resolved && r.BoardItems[0].ResolvedBy == "human"
	})
	boardtest.Drain(t, store)
	msgs, err := d.HeraInbox(role.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, len(msgs), 1)
	testutil.Contains(t, msgs[0].Body, "Aaron dropped")
	_, err = store.PostHeraBoardItem(role.ID, "fyi", "First accordion item", "First accordion body")
	testutil.NoError(t, err)
	_, err = store.PostHeraBoardItem(role.ID, "fyi", "Second accordion item", "Second accordion body")
	testutil.NoError(t, err)
	readUI(t, app.tapp, app.refreshBoardAfterMutation)
	waitForCond(t, app.tapp, "both FYIs are visible in the snapshot", func() bool {
		return coord().BoardUnread == 2
	})
	// The remembered Decisions tab stays selected after refresh; switch to FYIs.
	sim.InjectKey(tcell.KeyRight, 0, 0)
	sim.InjectKey(tcell.KeyEnter, 0, 0)
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() {
		w, h := sim.Size()
		testutil.Contains(t, screenText(sim, w, h), "First accordion body")
	})
	sim.InjectKey(tcell.KeyRune, 'j', 0)
	sim.InjectKey(tcell.KeyEnter, 0, 0)
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() { app.heraPage.Refresh() })
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() {
		w, h := sim.Size()
		text := screenText(sim, w, h)
		testutil.Equal(t, strings.Contains(text, "First accordion body"), false)
		testutil.Contains(t, text, "Second accordion body")
	})
	sim.InjectKey(tcell.KeyEnter, 0, 0)
	syncUI(t, app.tapp)
	readUI(t, app.tapp, func() {
		w, h := sim.Size()
		testutil.Equal(t, strings.Contains(screenText(sim, w, h), "Second accordion body"), false)
	})
}

func TestSmoke_CoordinatorBoardMutationError(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d := testDB(t)
	app := New(d, agent.NewRunner(nil), false)
	_, stop := wireApp(t, app)
	defer stop()
	go app.mutateHeraBoard(999, 999, time.Time{}, true)
	waitForCond(t, app.tapp, "board error surfaced", func() bool { return strings.Contains(app.statusbar.Error(), "Board update failed") })
}
