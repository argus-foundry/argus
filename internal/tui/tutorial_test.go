package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/argus-foundry/argus/internal/tutorial"
	"github.com/gdamore/tcell/v2"
)

func tutApp(t *testing.T) (*App, tcell.SimulationScreen) {
	t.Helper()
	app := New(testDB(t), agent.NewRunner(nil), false)
	sim, stop := wireApp(t, app)
	t.Cleanup(stop)
	return app, sim
}

func startTut(t *testing.T, app *App) {
	t.Helper()
	readUI(t, app.tapp, func() { app.startTutorial() })
	syncUI(t, app.tapp)
}

func tutStep(t *testing.T, app *App) (step int, hidden bool) {
	t.Helper()
	readUI(t, app.tapp, func() {
		step = app.tut.session.StepIndex()
		hidden = app.tut.hidden
	})
	return
}

func coachRows(t *testing.T, app *App) (y, h int) {
	t.Helper()
	readUI(t, app.tapp, func() { _, y, _, h = app.tut.panel.GetRect() })
	return
}

func TestSmoke_CoachDockedLayoutAndHide(t *testing.T) {
	app, sim := tutApp(t)

	if _, h := coachRows(t, app); h != 0 {
		t.Fatalf("coach height before start = %d, want 0", h)
	}
	startTut(t, app)
	y, h := coachRows(t, app)
	if h != widget.CoachHeight {
		t.Fatalf("shown coach height = %d, want %d", h, widget.CoachHeight)
	}
	// header, pages, coach, status bar. The coach sits directly above the
	// status bar and the pages shrink to fit.
	var statusY, pagesY, pagesH, rootH int
	readUI(t, app.tapp, func() {
		_, statusY, _, _ = app.statusbar.GetRect()
		_, pagesY, _, pagesH = app.pages.GetRect()
		_, _, _, rootH = app.root.GetRect()
	})
	if y+h != statusY {
		t.Errorf("coach occupies rows %d..%d, want it to end directly above the status bar (row %d)", y, y+h-1, statusY)
	}
	if pagesY+pagesH != y || pagesH != rootH-2-widget.CoachHeight {
		t.Errorf("pages rows %d..%d (h=%d), want h=%d ending at the coach", pagesY, pagesY+pagesH-1, pagesH, rootH-2-widget.CoachHeight)
	}
	text := screenText(sim, 80, 24)
	for _, want := range []string{"Tutorial · Getting around · step 1 of 7", "Press 2 to switch to the Projects tab", "ctrl+t hide/show"} {
		if !strings.Contains(text, want) {
			t.Errorf("screen missing %q:\n%s", want, text)
		}
	}

	// ctrl+t hides, ctrl+t shows; the key is consumed only while a tutorial runs.
	sim.InjectKey(tcell.KeyCtrlT, 0, tcell.ModCtrl)
	syncUI(t, app.tapp)
	if _, h := coachRows(t, app); h != 0 {
		t.Errorf("hidden coach height = %d, want 0", h)
	}
	if strings.Contains(screenText(sim, 80, 24), "Tutorial ·") {
		t.Error("hidden coach is still drawn")
	}
	sim.InjectKey(tcell.KeyCtrlT, 0, tcell.ModCtrl)
	syncUI(t, app.tapp)
	if _, h := coachRows(t, app); h != widget.CoachHeight {
		t.Errorf("re-shown coach height = %d", h)
	}
}

func TestSmoke_CoachToggleKeyInertWithoutTutorial(t *testing.T) {
	app, sim := tutApp(t)
	sim.InjectKey(tcell.KeyCtrlT, 0, tcell.ModCtrl)
	syncUI(t, app.tapp)
	if _, h := coachRows(t, app); h != 0 {
		t.Errorf("ctrl+t with no tutorial changed layout: height %d", h)
	}
}

// Every goal advances the step through the REAL keys, and keys keep reaching
// the real UI while the coach is shown (tab switches and overlays happen).
func TestSmoke_CoachLessonAdvancesThroughRealKeys(t *testing.T) {
	app, sim := tutApp(t)
	startTut(t, app)

	steps := []struct {
		name string
		key  func()
		want func() bool
	}{
		{"2 → Projects tab", func() { sim.InjectKey(tcell.KeyRune, '2', 0) },
			func() bool { return app.header.ActiveTab() == widget.TabHera }},
		{"1 → Tasks tab", func() { sim.InjectKey(tcell.KeyRune, '1', 0) },
			func() bool { return app.header.ActiveTab() == widget.TabTasks }},
		{"? → help opens", func() { sim.InjectKey(tcell.KeyRune, '?', 0) },
			func() bool { return app.mode == modeHelp }},
		{"Esc → help closes", func() { sim.InjectKey(tcell.KeyEscape, 0, 0) },
			func() bool { return app.mode == modeTaskList && app.helpModal == nil }},
		{"ctrl+k → palette opens", func() { sim.InjectKey(tcell.KeyCtrlK, 0, tcell.ModCtrl) },
			func() bool { return app.mode == modeCommandPalette }},
		{"Esc → palette closes", func() { sim.InjectKey(tcell.KeyEscape, 0, 0) },
			func() bool { return app.mode == modeTaskList && app.commandPaletteModal == nil }},
	}
	for i, st := range steps {
		st.key()
		syncUI(t, app.tapp)
		var realUI bool
		var step int
		readUI(t, app.tapp, func() { realUI = st.want(); step = app.tut.session.StepIndex() })
		if !realUI {
			t.Fatalf("%s: the real UI did not react (the coach must not eat keys)", st.name)
		}
		if step != i+1 {
			t.Fatalf("%s: step = %d, want %d", st.name, step, i+1)
		}
	}
	var final, completed bool
	readUI(t, app.tapp, func() {
		final = app.tut.session.StepIndex() == len(tutorial.GettingAround.Steps)-1
		completed = app.tut.session.Completed()
	})
	if !final || !completed {
		t.Fatalf("lesson should be on its closing step (final=%v completed=%v)", final, completed)
	}
	if !strings.Contains(screenText(sim, 80, 24), "That's lesson 1") {
		t.Errorf("closing step text not drawn:\n%s", screenText(sim, 80, 24))
	}
}

func TestSmoke_CoachHiddenStillObservesAndKeysPass(t *testing.T) {
	app, sim := tutApp(t)
	startTut(t, app)
	sim.InjectKey(tcell.KeyCtrlT, 0, tcell.ModCtrl)
	sim.InjectKey(tcell.KeyRune, '2', 0)
	syncUI(t, app.tapp)
	step, hidden := tutStep(t, app)
	if !hidden || step != 1 {
		t.Errorf("hidden=%v step=%d, want hidden and advanced to step 1", hidden, step)
	}
}

func TestSmoke_CoachClickDoesNotStealFocus(t *testing.T) {
	app, sim := tutApp(t)
	startTut(t, app)
	y, h := coachRows(t, app)
	sim.InjectMouse(10, y+h/2, tcell.Button1, 0)
	sim.InjectMouse(10, y+h/2, tcell.ButtonNone, 0)
	syncUI(t, app.tapp)
	var focus any
	readUI(t, app.tapp, func() { focus = app.tapp.GetFocus() })
	if focus != any(app.tasklist) {
		t.Errorf("focus moved to %T after clicking the coach; it must stay on the real UI", focus)
	}
	// Keys still reach the real UI afterward.
	sim.InjectKey(tcell.KeyRune, '2', 0)
	syncUI(t, app.tapp)
	var tab widget.Tab
	readUI(t, app.tapp, func() { tab = app.header.ActiveTab() })
	if tab != widget.TabHera {
		t.Errorf("tab = %d after click then '2', want Projects", tab)
	}
}

func TestSmoke_CoachPaletteRows(t *testing.T) {
	app, sim := tutApp(t)
	labels := func() []string {
		var out []string
		readUI(t, app.tapp, func() {
			for _, r := range app.tutorialPaletteRows() {
				out = append(out, r.Label)
			}
		})
		return out
	}
	if got := labels(); len(got) != 1 || got[0] != "Start tutorial" {
		t.Fatalf("idle rows = %v", got)
	}
	// Start through the real palette flow.
	sim.InjectKey(tcell.KeyCtrlK, 0, tcell.ModCtrl)
	syncUI(t, app.tapp)
	for _, r := range "Start tutorial" {
		sim.InjectKey(tcell.KeyRune, r, 0)
	}
	sim.InjectKey(tcell.KeyEnter, 0, 0)
	syncUI(t, app.tapp)
	if step, _ := tutStep(t, app); step != 0 {
		t.Fatalf("started at step %d, want 0 (palette open/close must not count)", step)
	}
	if got := strings.Join(labels(), "|"); got != "Hide tutorial coach|Skip tutorial step|Quit tutorial" {
		t.Fatalf("running rows = %s", got)
	}

	readUI(t, app.tapp, func() { app.skipTutorialStep() })
	if step, _ := tutStep(t, app); step != 1 {
		t.Errorf("skip → step %d, want 1", step)
	}
	readUI(t, app.tapp, func() { app.quitTutorial() })
	syncUI(t, app.tapp)
	if _, h := coachRows(t, app); h != 0 {
		t.Errorf("quit should undock the coach, height %d", h)
	}
	// Quitting keeps progress: Start resumes at the same step.
	readUI(t, app.tapp, func() { app.startTutorial() })
	if step, _ := tutStep(t, app); step != 1 {
		t.Errorf("restart after quit → step %d, want resume at 1", step)
	}
}

func TestSmoke_CoachProgressResumesAfterRestart(t *testing.T) {
	d := testDB(t)
	app := New(d, agent.NewRunner(nil), false)
	sim, stop := wireApp(t, app)
	readUI(t, app.tapp, func() { app.startTutorial() })
	sim.InjectKey(tcell.KeyRune, '2', 0)
	sim.InjectKey(tcell.KeyRune, '1', 0)
	sim.InjectKey(tcell.KeyCtrlT, 0, tcell.ModCtrl)
	syncUI(t, app.tapp)
	stop()

	app2 := New(d, agent.NewRunner(nil), false)
	_, stop2 := wireApp(t, app2)
	defer stop2()
	step, hidden := tutStep(t, app2)
	if step != 2 || !hidden {
		t.Errorf("after restart step=%d hidden=%v, want step 2 hidden", step, hidden)
	}
}

func TestTutorialResolverFollowsKeymap(t *testing.T) {
	app := New(testDB(t), agent.NewRunner(nil), false)
	r := app.tutorialResolver()
	if k, ok := r("global.palette"); !ok || k != "ctrl+k" {
		t.Errorf("palette = %q %v", k, ok)
	}
	if _, ok := r("garbage"); ok {
		t.Error("malformed action should not resolve")
	}
	if _, ok := r("global.nonexistent"); ok {
		t.Error("unknown action should not resolve")
	}
}

func coachHidden(t *testing.T, app *App) bool {
	t.Helper()
	var hidden bool
	readUI(t, app.tapp, func() { hidden = app.tut.hidden })
	return hidden
}

// Typing safety: the coach key must never fire while text is being entered.
func TestSmoke_CoachKeyNeverFiresWhileTyping(t *testing.T) {
	d := testDB(t)
	_ = d.SetProject("test", config.Project{Path: t.TempDir()})
	app := New(d, agent.NewRunner(nil), false)
	sim, stop := wireApp(t, app)
	defer stop()
	startTut(t, app)

	// New-task form: typed capital T and ctrl+t go to the form, not the coach.
	sim.InjectKey(tcell.KeyRune, 'n', 0)
	syncUI(t, app.tapp)
	var formOpen bool
	readUI(t, app.tapp, func() { formOpen = app.newTaskForm != nil })
	if !formOpen {
		t.Fatal("new task form should be open")
	}
	sim.InjectKey(tcell.KeyRune, 'T', 0)
	sim.InjectKey(tcell.KeyCtrlT, 0, tcell.ModCtrl)
	syncUI(t, app.tapp)
	if coachHidden(t, app) {
		t.Error("coach toggled while the new-task form was open")
	}
	sim.InjectKey(tcell.KeyEscape, 0, 0)
	syncUI(t, app.tapp)

	// Task-list filter: typed T is filter text; ctrl+t is not the coach either.
	sim.InjectKey(tcell.KeyRune, '/', 0)
	sim.InjectKey(tcell.KeyRune, 'T', 0)
	sim.InjectKey(tcell.KeyCtrlT, 0, tcell.ModCtrl)
	syncUI(t, app.tapp)
	var filtering bool
	readUI(t, app.tapp, func() { filtering = app.tasklist.Filtering() })
	if !filtering || coachHidden(t, app) {
		t.Errorf("filter typing: filtering=%v hidden=%v, want filtering and coach untouched", filtering, coachHidden(t, app))
	}
	sim.InjectKey(tcell.KeyEscape, 0, 0)
	syncUI(t, app.tapp)

	// Command palette search field and help modal swallow it.
	sim.InjectKey(tcell.KeyCtrlK, 0, tcell.ModCtrl)
	sim.InjectKey(tcell.KeyRune, 'T', 0)
	sim.InjectKey(tcell.KeyCtrlT, 0, tcell.ModCtrl)
	syncUI(t, app.tapp)
	if coachHidden(t, app) {
		t.Error("coach toggled from inside the palette")
	}
	sim.InjectKey(tcell.KeyEscape, 0, 0)
	sim.InjectKey(tcell.KeyRune, '?', 0)
	sim.InjectKey(tcell.KeyCtrlT, 0, tcell.ModCtrl)
	syncUI(t, app.tapp)
	if coachHidden(t, app) {
		t.Error("coach toggled from inside the help modal")
	}
	sim.InjectKey(tcell.KeyEscape, 0, 0)
	syncUI(t, app.tapp)
}

func TestSmoke_CoachKeyNeverFiresInAgentView(t *testing.T) {
	d := testDB(t)
	app := New(d, agent.NewRunner(nil), false)
	if err := d.Add(&model.Task{ID: "tut-1", Name: "t", Status: model.StatusPending, Project: "p", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	app.refreshTasks()
	sim, stop := wireApp(t, app)
	defer stop()
	startTut(t, app)

	sim.InjectKey(tcell.KeyEnter, 0, 0)
	syncUI(t, app.tapp)
	var mode viewMode
	readUI(t, app.tapp, func() { mode = app.mode })
	if mode != modeAgent {
		t.Fatalf("mode = %v, want agent view", mode)
	}
	sim.InjectKey(tcell.KeyRune, 'T', 0)
	sim.InjectKey(tcell.KeyCtrlT, 0, tcell.ModCtrl)
	syncUI(t, app.tapp)
	if coachHidden(t, app) {
		t.Error("coach toggled in the agent view; keys there belong to the terminal")
	}
}
