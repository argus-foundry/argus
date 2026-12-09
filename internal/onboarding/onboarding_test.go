package onboarding

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/prereq"
	"github.com/argus-foundry/argus/internal/testutil"
)

type memStore struct {
	kv  map[string]string
	err error
}

func (m *memStore) SetConfigValue(k, v string) error {
	if m.err != nil {
		return m.err
	}
	if m.kv == nil {
		m.kv = map[string]string{}
	}
	m.kv[k] = v
	return nil
}

func checkSeq(seq ...[]prereq.Result) func(context.Context) []prereq.Result {
	i := 0
	return func(context.Context) []prereq.Result {
		r := seq[min(i, len(seq)-1)]
		i++
		return r
	}
}

var (
	allOK    = []prereq.Result{{ID: "platform.macos", Status: prereq.OK, Detail: "macOS"}}
	warnOnly = []prereq.Result{
		{ID: "platform.macos", Status: prereq.OK, Detail: "macOS"},
		{ID: "gh.installed", Status: prereq.Warn, Detail: "gh not found", Fix: "brew install gh"},
	}
	oneFail = []prereq.Result{{ID: "git.version", Status: prereq.Fail, Detail: "git not found", Fix: "xcode-select --install"}}
)

func TestLegend(t *testing.T) {
	got := Legend([]Binding{Key(ActionNext, "next", "enter"), Key(ActionBack, "back", "esc"), Key(ActionRecheck, "re-check", "r"), Key(ActionQuit, "quit", "q", "ctrl+c")})
	testutil.Equal(t, got, "enter next · esc back · r re-check · q quit")
}

func TestRun_HappyPathWritesOnlyCompletedVersion(t *testing.T) {
	ui := &FakeUI{Script: []Action{ActionNext, ActionNext, ActionNext}}
	st := &memStore{}
	res, err := Run(context.Background(), Steps(), ui, Deps{Check: checkSeq(warnOnly), Store: st})
	testutil.NoError(t, err)
	testutil.Equal(t, res.Completed, true)
	testutil.DeepEqual(t, st.kv, map[string]string{CompletedVersionKey: Version})
	testutil.Equal(t, len(ui.Screens), 3)
	// Progress is stamped by the engine.
	testutil.Equal(t, ui.Screens[1].Progress, Progress{Index: 2, Total: 3})
	// Finish lists the warning with its fix.
	fin := ui.Screens[2]
	testutil.Equal(t, fin.StepID, StepFinish)
	var fix string
	for _, l := range fin.Lines {
		if l.Label == "gh.installed" {
			fix = l.Fix
		}
	}
	testutil.Equal(t, fix, "brew install gh")
}

func TestRun_QuitWritesNothing(t *testing.T) {
	for _, tc := range []struct {
		name   string
		script []Action
	}{
		{"welcome", []Action{ActionQuit}},
		{"prereqs", []Action{ActionNext, ActionQuit}},
		{"finish", []Action{ActionNext, ActionNext, ActionQuit}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &memStore{}
			res, err := Run(context.Background(), Steps(), &FakeUI{Script: tc.script}, Deps{Check: checkSeq(allOK), Store: st})
			testutil.NoError(t, err)
			testutil.Equal(t, res.Completed, false)
			testutil.Equal(t, len(st.kv), 0)
		})
	}
}

func TestPrereqs_RequiredFailureBlocksNextUntilRecheckPasses(t *testing.T) {
	ui := &FakeUI{Script: []Action{ActionNext, ActionRecheck, ActionNext, ActionNext}}
	st := &memStore{}
	res, err := Run(context.Background(), Steps(), ui, Deps{Check: checkSeq(oneFail, allOK), Store: st})
	// welcome next; prereqs shows blocked, recheck; shows ok, next; finish next
	testutil.NoError(t, err)
	testutil.Equal(t, res.Completed, true)
	blocked := ui.Screens[1]
	for _, b := range blocked.Bindings {
		if b.Action == ActionNext {
			t.Fatalf("blocked screen offers next: %s", Legend(blocked.Bindings))
		}
	}
	testutil.Equal(t, blocked.Lines[len(blocked.Lines)-1].Fix, "xcode-select --install")
	testutil.Equal(t, len(ui.Busies), 2) // one per check run
	ok := ui.Screens[2]
	testutil.Equal(t, slices.ContainsFunc(ok.Bindings, func(b Binding) bool { return b.Action == ActionNext }), true)
}

func TestPrereqs_FakeUIRejectsNextWhileBlocked(t *testing.T) {
	ui := &FakeUI{Script: []Action{ActionNext, ActionNext}}
	_, err := Run(context.Background(), Steps(), ui, Deps{Check: checkSeq(oneFail), Store: &memStore{}})
	if err == nil || !strings.Contains(err.Error(), "not a binding") {
		t.Fatalf("want not-a-binding error, got %v", err)
	}
}

func TestRun_BackNavigation(t *testing.T) {
	// welcome next, prereqs back (to welcome), welcome next, prereqs next, finish back (to prereqs), next, next.
	ui := &FakeUI{Script: []Action{ActionNext, ActionBack, ActionNext, ActionNext, ActionBack, ActionNext, ActionNext}}
	st := &memStore{}
	res, err := Run(context.Background(), Steps(), ui, Deps{Check: checkSeq(allOK), Store: st})
	testutil.NoError(t, err)
	testutil.Equal(t, res.Completed, true)
	testutil.Equal(t, len(ui.Screens), 7)
}

func TestFinish_StoreErrorSurfaces(t *testing.T) {
	boom := errors.New("disk full")
	_, err := Run(context.Background(), Steps(), &FakeUI{Script: []Action{ActionNext, ActionNext, ActionNext}}, Deps{Check: checkSeq(allOK), Store: &memStore{err: boom}})
	testutil.ErrorIs(t, err, boom)
}

func TestFinish_NoWarnings(t *testing.T) {
	s := finishScreen(allOK)
	testutil.Equal(t, s.Lines[0].Text, "Every check passed.")
	testutil.Equal(t, s.Lines[len(s.Lines)-1].Text, "Next: run `argus`.")
}

func TestFinish_RefusesWhenFailureReachedItAnyway(t *testing.T) {
	sh := &shared{results: oneFail}
	ui := &FakeUI{Script: []Action{ActionBack}}
	st := &memStore{}
	nav, err := finishStep{sh}.Run(context.Background(), ui, Deps{Store: st})
	testutil.NoError(t, err)
	testutil.Equal(t, nav, NavBack)
	testutil.Equal(t, len(st.kv), 0)
}

func TestRun_ContextCancelNotWrapped(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ui := cancelUI{}
	_, err := Run(ctx, Steps(), ui, Deps{Check: checkSeq(allOK), Store: &memStore{}})
	testutil.ErrorIs(t, err, context.Canceled)
}

type cancelUI struct{}

func (cancelUI) Show(ctx context.Context, _ Screen) (Action, error) { return "", ctx.Err() }
func (cancelUI) Busy(string)                                        {}

// Every step's bindings are internally consistent: unique keys, nonempty
// labels, and the quit binding present.
func TestStepBindingsWellFormed(t *testing.T) {
	screens := []Screen{
		prereqScreen(allOK, false), prereqScreen(oneFail, true), finishScreen(warnOnly), finishScreen(allOK),
	}
	ui := &FakeUI{Script: []Action{ActionQuit}}
	_, _ = Run(context.Background(), Steps(), ui, Deps{Check: checkSeq(allOK), Store: &memStore{}})
	screens = append(screens, ui.Screens...)
	for _, s := range screens {
		seen := map[string]bool{}
		hasQuit := false
		for _, b := range s.Bindings {
			testutil.Equal(t, b.Label != "", true)
			hasQuit = hasQuit || b.Action == ActionQuit
			for _, k := range b.Keys {
				if seen[k] {
					t.Errorf("%s: key %q bound twice", s.StepID, k)
				}
				seen[k] = true
			}
		}
		if !hasQuit {
			t.Errorf("%s: no quit binding", s.StepID)
		}
	}
}
