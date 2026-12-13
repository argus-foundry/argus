package tutorial

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func resolver(m map[string]string) Resolver {
	return func(a string) (string, bool) { k, ok := m[a]; return k, ok }
}

func TestRenderResolvesLiveKeys(t *testing.T) {
	r := resolver(map[string]string{"global.palette": "ctrl+k"})
	segs := Render("Press {key:global.palette} then {lit:Esc} or {key:nope.x}.", r)
	want := []Segment{
		{"Press ", false}, {"ctrl+k", true}, {" then ", false}, {"Esc", true}, {" or ", false}, {"(unbound)", true}, {".", false},
	}
	if len(segs) != len(want) {
		t.Fatalf("segments = %#v", segs)
	}
	for i := range want {
		if segs[i] != want[i] {
			t.Errorf("seg %d = %#v, want %#v", i, segs[i], want[i])
		}
	}
	// A rebind changes the rendered key.
	if got := PlainText(Render("{key:global.palette}", resolver(map[string]string{"global.palette": "ctrl+e"}))); got != "ctrl+e" {
		t.Errorf("rebound = %q", got)
	}
}

func TestGoalMet(t *testing.T) {
	tests := []struct {
		name string
		g    Goal
		ev   Event
		want bool
	}{
		{"tab match", Goal{GoalTabSwitched, "projects"}, Event{EventTabSwitched, "projects"}, true},
		{"tab mismatch", Goal{GoalTabSwitched, "projects"}, Event{EventTabSwitched, "tasks"}, false},
		{"help open", Goal{Kind: GoalHelpOpened}, Event{Kind: EventHelpOpened}, true},
		{"help open vs close", Goal{Kind: GoalHelpOpened}, Event{Kind: EventHelpClosed}, false},
		{"palette close", Goal{Kind: GoalPaletteClosed}, Event{Kind: EventPaletteClosed}, true},
		{"none never", Goal{Kind: GoalNone}, Event{Kind: EventHelpOpened}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.g.Met(tc.ev); got != tc.want {
				t.Errorf("Met = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSessionWalksLesson(t *testing.T) {
	s := New(GettingAround, t0)
	evs := []Event{
		{EventTabSwitched, "projects"}, {EventTabSwitched, "tasks"},
		{Kind: EventHelpOpened}, {Kind: EventHelpClosed},
		{Kind: EventPaletteOpened}, {Kind: EventPaletteClosed},
	}
	for i, ev := range evs {
		// An unrelated event never advances.
		if s.Observe(Event{Kind: EventPaletteClosed + 9}, t0) {
			t.Fatalf("step %d advanced on unrelated event", i)
		}
		if !s.Observe(ev, t0.Add(time.Duration(i)*time.Second)) {
			t.Fatalf("step %d did not advance on %#v", i, ev)
		}
	}
	if !s.Completed() || !s.View(t0, nil).Final {
		t.Fatal("lesson should be on its closing step")
	}
	if s.Observe(Event{Kind: EventHelpOpened}, t0) || s.Skip(t0) {
		t.Error("closing step must not advance")
	}
}

func TestSkipAdvancesAndFlashes(t *testing.T) {
	s := New(GettingAround, t0)
	if !s.Skip(t0) {
		t.Fatal("skip failed")
	}
	if got := s.View(t0, nil); got.Step != 2 || got.Flash != "Switched to Projects" {
		t.Errorf("view = %+v", got)
	}
	if got := s.View(t0.Add(FlashFor), nil); got.Flash != "" {
		t.Errorf("flash should expire, got %q", got.Flash)
	}
}

func TestHintAfterStall(t *testing.T) {
	s := New(GettingAround, t0)
	if len(s.View(t0.Add(HintAfter-time.Second), nil).Hint) != 0 {
		t.Error("hint too early")
	}
	if len(s.View(t0.Add(HintAfter), nil).Hint) == 0 {
		t.Error("hint should show after 45s")
	}
	// Progress resets the stall clock.
	s.Observe(Event{EventTabSwitched, "projects"}, t0.Add(HintAfter))
	if len(s.View(t0.Add(HintAfter+time.Second), nil).Hint) != 0 {
		t.Error("hint should reset after progress")
	}
}

func TestProgressResume(t *testing.T) {
	s := New(GettingAround, t0)
	s.Observe(Event{EventTabSwitched, "projects"}, t0)
	s.Observe(Event{EventTabSwitched, "tasks"}, t0)
	p := s.Progress(true, true)
	if p.Step != 2 || !p.Active || !p.Hidden {
		t.Fatalf("progress = %+v", p)
	}
	r := Resume(GettingAround, p, t0)
	if r.StepIndex() != 2 {
		t.Errorf("resumed at %d", r.StepIndex())
	}
	for _, bad := range []Progress{{Lesson: "other", Step: 3}, {Lesson: GettingAround.ID, Step: 99}, {Lesson: GettingAround.ID, Step: -1}} {
		if Resume(GettingAround, bad, t0).StepIndex() != 0 {
			t.Errorf("progress %+v should restart", bad)
		}
	}
	done := Resume(GettingAround, Progress{Lesson: GettingAround.ID, Step: len(GettingAround.Steps) - 1}, t0)
	if !done.Completed() {
		t.Error("closing step resume should be completed")
	}
}
