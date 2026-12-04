package hera

import (
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// drawnPage builds a worker+coordinator page, draws it once (so the focus
// machine learns the right regions are present and region rects are recorded),
// and returns it.
func drawnPage(t *testing.T) *HeraPage {
	t.Helper()
	d := memDB(t)
	orch := seedOrch(t, d, "orch")
	seedBoundRole(t, d, orch, "coord", db.HeraKindCoordinator, "t-coord")
	seedBoundRole(t, d, orch, "wkr", db.HeraKindWorker, "t-wkr")
	p := NewHeraPage(d)
	p.SetSessionResolver(resolverFor(map[string]*fakeSession{
		"t-coord": {id: "t-coord", alive: true},
		"t-wkr":   {id: "t-wkr", alive: true},
	}))
	p.Refresh()
	sim := tcell.NewSimulationScreen("UTF-8")
	testutil.NoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	sim.SetSize(120, 30)
	p.SetRect(0, 0, 120, 30)
	p.Draw(sim)
	return p
}

func TestPanes_PasteRouting(t *testing.T) {
	// Remote → no-op, no panic.
	NewHeraPage(nil).PasteHandler()("x", noFocus)

	p := drawnPage(t)
	testutil.Equal(t, selectRoleByName(p, "wkr"), true)

	// Focus the coordinator pane and paste → routed to coordPane's live session.
	p.Machine().Advance() // rail → coord
	testutil.Equal(t, p.Machine().State(), FocusCoord)
	p.PasteHandler()("hi-coord", noFocus)

	// Focus the agent pane and paste → routed to agentPane's live session.
	p.Machine().Advance() // coord → agent
	testutil.Equal(t, p.Machine().State(), FocusAgent)
	p.PasteHandler()("hi-agent", noFocus)

	// Coordinator selected → details mode → agent paste is a no-op (no terminal).
	testutil.Equal(t, p.Machine().State(), FocusAgent)
	testutil.Equal(t, selectOrchByName(p, "orch"), true)
	testutil.Equal(t, p.detailsMode, true)
	p.PasteHandler()("ignored", noFocus)
}

func TestPanes_MouseRoutingByRegion(t *testing.T) {
	p := drawnPage(t)
	testutil.Equal(t, selectRoleByName(p, "wkr"), true)
	mh := p.MouseHandler()

	var focused tview.Primitive
	setFocus := func(prim tview.Primitive) { focused = prim }

	// Click in the rail region (x=2): focus → rail, anchored to page.
	mh(tview.MouseLeftClick, tcell.NewEventMouse(2, 10, tcell.Button1, tcell.ModNone), setFocus)
	testutil.Equal(t, p.Machine().State(), FocusRail)
	testutil.Equal(t, focused, tview.Primitive(p))

	// Click in the coordinator region.
	mh(tview.MouseLeftClick, tcell.NewEventMouse(p.coordX+1, 10, tcell.Button1, tcell.ModNone), setFocus)
	testutil.Equal(t, p.Machine().State(), FocusCoord)

	// Click in the agent region.
	mh(tview.MouseLeftClick, tcell.NewEventMouse(p.agentX+1, 10, tcell.Button1, tcell.ModNone), setFocus)
	testutil.Equal(t, p.Machine().State(), FocusAgent)

	// Scroll (non-click) over the agent region: forwarded, focus unchanged.
	mh(tview.MouseScrollUp, tcell.NewEventMouse(p.agentX+1, 10, tcell.Button1, tcell.ModNone), setFocus)
}

func TestPanes_RegionAt(t *testing.T) {
	p := drawnPage(t)
	testutil.Equal(t, p.regionAt(2), FocusRail)
	testutil.Equal(t, p.regionAt(p.coordX+1), FocusCoord)
	testutil.Equal(t, p.regionAt(p.agentX+1), FocusAgent)
}

// drawnPageSelecting builds a worker+coordinator page with live sessions,
// applies the selection, and draws once — so BOTH the region hit-test rects
// (coordX/coordW/agentX/agentW) AND the selected pane's own rect reflect that
// selection (the agent pane only gets a rect when a worker is selected; the
// coord pane is always drawn). Returns the drawn page.
func drawnPageSelecting(t *testing.T, selectFn func(*HeraPage) bool) *HeraPage {
	t.Helper()
	d := memDB(t)
	orch := seedOrch(t, d, "orch")
	seedBoundRole(t, d, orch, "coord", db.HeraKindCoordinator, "t-coord")
	seedBoundRole(t, d, orch, "wkr", db.HeraKindWorker, "t-wkr")
	p := NewHeraPage(d)
	p.SetSessionResolver(resolverFor(map[string]*fakeSession{
		"t-coord": {id: "t-coord", alive: true},
		"t-wkr":   {id: "t-wkr", alive: true},
	}))
	p.Refresh()
	sim := tcell.NewSimulationScreen("UTF-8")
	testutil.NoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	sim.SetSize(120, 30)
	p.SetRect(0, 0, 120, 30)
	testutil.Equal(t, selectFn(p), true)
	p.Draw(sim)
	return p
}

// TestPanes_MouseScrollRoutesToWorkerPane is the BUG-026 regression: a mouse
// wheel-up over the agent region must reach the selected worker's TerminalPane
// and scroll its scrollback — NOT fall through regionAt to the rail (which now
// has its own MouseHandler and would otherwise happily consume a misrouted
// wheel event itself, masking the routing bug rather than surfacing it as a
// silent no-op). This pins regionAt → agent pane routing for a live worker
// selection. (The existing TestPanes_MouseRoutingByRegion scrolls but never
// asserts the scroll landed.)
func TestPanes_MouseScrollRoutesToWorkerPane(t *testing.T) {
	p := drawnPageSelecting(t, func(p *HeraPage) bool { return selectRoleByName(p, "wkr") })
	testutil.Equal(t, p.detailsMode, false)

	before := p.AgentPane().ScrollOffset()
	consumed, _ := p.MouseHandler()(tview.MouseScrollUp,
		tcell.NewEventMouse(p.agentX+1, 12, tcell.Button1, tcell.ModNone), noFocus)
	testutil.Equal(t, consumed, true)
	if got := p.AgentPane().ScrollOffset(); got <= before {
		t.Fatalf("wheel over agent region did not scroll worker pane: before=%d after=%d", before, got)
	}
}

// TestPanes_MouseScrollRoutesToCoordPane is the BUG-026 regression for the
// coordinator case: with the orchestrator header (a coordinator selection)
// selected the right region is the Details/plan stack, so the coordinator's
// live terminal is the MIDDLE pane. A wheel over the coord region must scroll
// the coordinator pane and be consumed.
func TestPanes_MouseScrollRoutesToCoordPane(t *testing.T) {
	p := drawnPageSelecting(t, func(p *HeraPage) bool { return selectOrchByName(p, "orch") })
	testutil.Equal(t, p.detailsMode, true)

	before := p.CoordPane().ScrollOffset()
	consumed, _ := p.MouseHandler()(tview.MouseScrollUp,
		tcell.NewEventMouse(p.coordX+1, 12, tcell.Button1, tcell.ModNone), noFocus)
	testutil.Equal(t, consumed, true)
	if got := p.CoordPane().ScrollOffset(); got <= before {
		t.Fatalf("wheel over coord region did not scroll coordinator pane: before=%d after=%d", before, got)
	}
}

func TestPanes_SyncPanesLocal(t *testing.T) {
	p := drawnPage(t)
	testutil.Equal(t, selectRoleByName(p, "wkr"), true)
	// Draw set pendingResize on the agent pane; SyncPanes applies it (the live
	// fakeSession records the Resize). Just assert it doesn't panic.
	p.SyncPanes()
}

// altScreenPage draws just the pane under test on the alternate screen.
func altScreenPage(t *testing.T, focus Focus) (*HeraPage, tcell.SimulationScreen) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	d := memDB(t)
	orch := seedOrch(t, d, "orch")
	seedBoundRole(t, d, orch, "coord", db.HeraKindCoordinator, "t-coord")
	seedBoundRole(t, d, orch, "wkr", db.HeraKindWorker, "t-wkr")
	p := NewHeraPage(d)
	sessions := map[string]*fakeSession{
		"t-coord": {id: "t-coord", alive: true},
		"t-wkr":   {id: "t-wkr", alive: true},
	}
	id := "t-coord"
	if focus == FocusAgent {
		id = "t-wkr"
	}
	sessions[id].output = []byte("\x1b[?1049hhello")
	p.SetSessionResolver(resolverFor(sessions))
	p.Refresh()
	sim := tcell.NewSimulationScreen("UTF-8")
	testutil.NoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	sim.SetSize(120, 30)
	p.SetRect(0, 0, 120, 30)
	testutil.Equal(t, selectRoleByName(p, "wkr"), true)
	p.Draw(sim)
	return p, sim
}

func TestPanes_FullscreenPageKeys(t *testing.T) {
	for _, focus := range []Focus{FocusCoord, FocusAgent} {
		name := "coordinator"
		if focus == FocusAgent {
			name = "worker"
		}
		t.Run(name, func(t *testing.T) {
			p, sim := altScreenPage(t, focus)
			pane, other := p.CoordPane(), p.AgentPane()
			p.Machine().Advance() // rail → coordinator
			if focus == FocusAgent {
				pane, other = other, pane
				p.Machine().Advance() // coordinator → worker
			}
			testutil.Equal(t, p.Machine().State(), focus)
			testutil.Equal(t, pane.InAltScreen(), true)
			testutil.Equal(t, other.InAltScreen(), false)
			sess := pane.Session().(*fakeSession)
			var info string
			p.OnInfo = func(msg string) { info = msg }
			key := func(k tcell.Key, mod tcell.ModMask) {
				p.InputHandler()(tcell.NewEventKey(k, 0, mod), noFocus)
			}

			key(tcell.KeyPgUp, tcell.ModNone)
			testutil.Equal(t, string(sess.wrote), "\x1b[5~")
			key(tcell.KeyPgDn, tcell.ModNone)
			testutil.Equal(t, string(sess.wrote), "\x1b[5~\x1b[6~")
			testutil.Equal(t, pane.ScrollOffset(), 0)
			testutil.Equal(t, info, "")
			testutil.Equal(t, len(other.Session().(*fakeSession).wrote), 0)

			// Modified keys retain the existing alternate-screen guard.
			sess.wrote = nil
			for _, tc := range []struct {
				name string
				mod  tcell.ModMask
			}{
				{"shift", tcell.ModShift},
				{"ctrl", tcell.ModCtrl},
				{"alt", tcell.ModAlt},
			} {
				t.Run(tc.name, func(t *testing.T) {
					info = ""
					key(tcell.KeyPgUp, tc.mod)
					key(tcell.KeyPgDn, tc.mod)
					testutil.Equal(t, len(sess.wrote), 0)
					testutil.Equal(t, pane.ScrollOffset(), 0)
					testutil.Contains(t, info, "scroll within the agent")
				})
			}

			// The same live PTY returns to ordinary terminal scrollback after
			// leaving the alternate screen. Neither key may reach the agent.
			sess.output = append(sess.output, "\x1b[?1049l"...)
			p.Draw(sim)
			testutil.Equal(t, pane.InAltScreen(), false)
			info = ""
			key(tcell.KeyPgUp, tcell.ModNone)
			key(tcell.KeyPgUp, tcell.ModNone)
			testutil.Equal(t, pane.ScrollOffset(), 2*paneScrollStep)
			key(tcell.KeyPgDn, tcell.ModNone)
			testutil.Equal(t, pane.ScrollOffset(), paneScrollStep)
			key(tcell.KeyPgDn, tcell.ModNone)
			testutil.Equal(t, pane.ScrollOffset(), 0)
			testutil.Equal(t, len(sess.wrote), 0)
			testutil.Equal(t, info, "")
		})
	}
}

func TestPanes_ForwardKeyDeadAndDetails(t *testing.T) {
	p := drawnPage(t)
	// Dead session → forwardKey drops the keystroke (no panic).
	dead := &fakeSession{id: "x", alive: false}
	p.AgentPane().SetSession(dead)
	p.forwardKey(p.AgentPane(), tcell.NewEventKey(tcell.KeyRune, 'a', tcell.ModNone))
	// PgDn scroll branch.
	p.forwardKey(p.AgentPane(), tcell.NewEventKey(tcell.KeyPgDn, 0, tcell.ModNone))

	// InputHandler in FocusAgent + details mode ignores keystrokes.
	testutil.Equal(t, selectOrchByName(p, "orch"), true)
	p.Machine().Advance()
	p.Machine().Advance()
	h := p.InputHandler()
	h(tcell.NewEventKey(tcell.KeyRune, 'z', tcell.ModNone), noFocus)
}
