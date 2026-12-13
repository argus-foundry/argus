package tui

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/argus-foundry/argus/internal/tui/keymap"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/argus-foundry/argus/internal/tutorial"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// tutorialProgressKey is the DB config key holding tutorial.Progress as JSON.
const tutorialProgressKey = "tutorial.progress"

// tutorialState is the App-side half of the tutorial: the pure session plus
// the flags only the UI owns. All fields are read and written on the tview
// goroutine. The coach is an OBSERVER: nothing here ever consumes a key.
type tutorialState struct {
	panel   *widget.CoachPanel
	session *tutorial.Session
	active  bool // a tutorial is running (panel shown unless hidden)
	hidden  bool // the user hid the panel with the coach key
	lastTab string
	hinted  bool // hint-shown already logged for this step
}

// progressStore is the optional read side of the local DB (the remote store
// has no config reader, so remote mode simply does not resume).
type progressStore interface {
	GetConfigValue(key string) (string, error)
}

// tutorialTabName names a tab for tutorial.Event.Tab.
func tutorialTabName(t widget.Tab) string {
	switch t {
	case widget.TabHera:
		return "projects"
	case widget.TabSettings:
		return "settings"
	case widget.TabResident:
		return "resident"
	}
	return "tasks"
}

// initTutorial builds the coach panel and restores saved progress. Called once
// from layout construction, before the root flex is assembled.
func (a *App) initTutorial() {
	a.tut = &tutorialState{panel: widget.NewCoachPanel(), lastTab: "tasks"}
	ps, ok := a.db.(progressStore)
	if !ok {
		return
	}
	raw, err := ps.GetConfigValue(tutorialProgressKey)
	if err != nil || raw == "" {
		return
	}
	var p tutorial.Progress
	if json.Unmarshal([]byte(raw), &p) != nil || !p.Active {
		return
	}
	for _, l := range tutorial.Lessons {
		if l.ID == p.Lesson {
			a.tut.session = tutorial.Resume(l, p, time.Now())
			a.tut.active, a.tut.hidden = true, p.Hidden
			uxlog.Log("[tutorial] resumed lesson=%s step=%d hidden=%v", l.ID, p.Step+1, p.Hidden)
		}
	}
}

// tutorialResolver resolves {key:ctx.action} through the LIVE keymap so a
// rebind shows correctly in every instruction.
func (a *App) tutorialResolver() tutorial.Resolver {
	return func(action string) (string, bool) {
		ctx, _, ok := strings.Cut(action, ".")
		if !ok {
			return "", false
		}
		b, found := a.activeKeymap().BindingFor(keymap.Context(ctx), keymap.Action(action))
		if !found {
			return "", false
		}
		return b.String(), true
	}
}

func (a *App) tutorialLegend() []tutorial.Segment {
	return tutorial.Render("{key:global.coach} hide/show · {key:global.palette} → Skip tutorial step / Quit tutorial", a.tutorialResolver())
}

// tutorialShown reports whether the coach is docked right now.
func (a *App) tutorialShown() bool {
	return a.tut != nil && a.tut.active && !a.tut.hidden && a.tut.session != nil
}

// syncTutorial refreshes panel content and docks or undocks it. Cheap; safe to
// call after any change and on every tick.
func (a *App) syncTutorial() {
	if a.tut == nil {
		return
	}
	h := 0
	if a.tutorialShown() {
		now := time.Now()
		v := a.tut.session.View(now, a.tutorialResolver())
		if len(v.Hint) > 0 && !a.tut.hinted {
			a.tut.hinted = true
			uxlog.Log("[tutorial] hint step=%d", v.Step)
		}
		a.tut.panel.SetContent(v, a.tutorialLegend())
		h = widget.CoachHeight
	}
	a.root.ResizeItem(a.tut.panel, h, 0)
}

func (a *App) persistTutorial() {
	if a.tut == nil || a.tut.session == nil {
		return
	}
	data, err := json.Marshal(a.tut.session.Progress(a.tut.active, a.tut.hidden))
	if err == nil {
		err = a.db.SetConfigValue(tutorialProgressKey, string(data))
	}
	if err != nil {
		uxlog.Log("[tutorial] persist failed: %v", err)
	}
}

// tutorialObserve publishes one observed event to the running lesson.
func (a *App) tutorialObserve(ev tutorial.Event) {
	if !a.tutorialRunning() {
		return
	}
	before := a.tut.session.StepIndex()
	if !a.tut.session.Observe(ev, time.Now()) {
		return
	}
	a.tutorialStepChanged("done", before)
}

func (a *App) tutorialStepChanged(verb string, before int) {
	l := a.tut.session.Lesson()
	uxlog.Log("[tutorial] step %s lesson=%s step=%d -> %d", verb, l.ID, before+1, a.tut.session.StepIndex()+1)
	if a.tut.session.Completed() {
		uxlog.Log("[tutorial] lesson complete lesson=%s", l.ID)
	}
	a.tut.hinted = false
	a.persistTutorial()
	a.syncTutorial()
}

// tutorialTabChanged is deferred from switchTab: it emits a tab-switched event
// only when the visible tab actually changed.
func (a *App) tutorialTabChanged() {
	if a.tut == nil {
		return
	}
	tab := tutorialTabName(a.header.ActiveTab())
	if tab == a.tut.lastTab {
		return
	}
	a.tut.lastTab = tab
	a.tutorialObserve(tutorial.Event{Kind: tutorial.EventTabSwitched, Tab: tab})
}

// tutorialTick re-evaluates hint/flash timing; called from the periodic tick.
func (a *App) tutorialTick() { a.syncTutorial() }

func (a *App) startTutorial() {
	if a.tut == nil {
		return
	}
	lesson := tutorial.Lessons[0]
	now := time.Now()
	if raw, ok := a.savedTutorialProgress(); ok && raw.Lesson == lesson.ID && !raw.Completed {
		a.tut.session = tutorial.Resume(lesson, raw, now)
	} else {
		a.tut.session = tutorial.New(lesson, now)
	}
	a.tut.active, a.tut.hidden, a.tut.hinted = true, false, false
	uxlog.Log("[tutorial] lesson start lesson=%s step=%d", lesson.ID, a.tut.session.StepIndex()+1)
	a.persistTutorial()
	a.syncTutorial()
}

func (a *App) savedTutorialProgress() (tutorial.Progress, bool) {
	var p tutorial.Progress
	ps, ok := a.db.(progressStore)
	if !ok {
		return p, false
	}
	raw, err := ps.GetConfigValue(tutorialProgressKey)
	if err != nil || raw == "" || json.Unmarshal([]byte(raw), &p) != nil {
		return p, false
	}
	return p, true
}

func (a *App) quitTutorial() {
	if !a.tutorialRunning() {
		return
	}
	uxlog.Log("[tutorial] quit lesson=%s step=%d", a.tut.session.Lesson().ID, a.tut.session.StepIndex()+1)
	a.tut.active = false
	a.persistTutorial()
	a.syncTutorial()
}

func (a *App) skipTutorialStep() {
	if !a.tutorialRunning() {
		return
	}
	before := a.tut.session.StepIndex()
	if a.tut.session.Skip(time.Now()) {
		a.tutorialStepChanged("skip", before)
	}
}

// toggleTutorialCoach hides or shows the panel; it reports whether it acted so
// the global key falls through untouched when no tutorial is running.
func (a *App) toggleTutorialCoach() bool {
	if !a.tutorialRunning() {
		return false
	}
	a.tut.hidden = !a.tut.hidden
	uxlog.Log("[tutorial] coach hidden=%v", a.tut.hidden)
	a.persistTutorial()
	a.syncTutorial()
	return true
}

func (a *App) tutorialRunning() bool { return a.tut != nil && a.tut.active && a.tut.session != nil }

// tutorialPaletteRows are the entry and control rows added to the command
// palette. Controls exist only while a tutorial runs.
func (a *App) tutorialPaletteRows() []paletteRow {
	if a.tut == nil {
		return nil
	}
	if !a.tutorialRunning() {
		label := "Start tutorial"
		if p, ok := a.savedTutorialProgress(); ok && p.Completed {
			label = "Restart tutorial"
		}
		return []paletteRow{{Label: label, invoke: a.startTutorial}}
	}
	coachKey := ""
	if b, ok := a.activeKeymap().BindingFor(keymap.CtxGlobal, keymap.ActGlobalCoach); ok {
		coachKey = b.String()
	}
	toggle := "Hide tutorial coach"
	if a.tut.hidden {
		toggle = "Show tutorial coach"
	}
	return []paletteRow{
		{Label: toggle, Key: coachKey, invoke: func() { a.toggleTutorialCoach() }},
		{Label: "Skip tutorial step", invoke: a.skipTutorialStep},
		{Label: "Quit tutorial", invoke: a.quitTutorial},
	}
}
