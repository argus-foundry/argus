package onboarding

import (
	"context"
	"fmt"
)

// FakeUI is a scripted UI for tests: each Show pops the next scripted action
// and records the screen. A scripted action that is not one of the screen's
// bindings is an error, so a step can never be tested through a key its real
// legend does not offer.
type FakeUI struct {
	Script  []Action
	Screens []Screen
	Busies  []string
}

func (f *FakeUI) Show(_ context.Context, s Screen) (Action, error) {
	f.Screens = append(f.Screens, s)
	if len(f.Script) == 0 {
		return "", fmt.Errorf("FakeUI: no scripted action left for screen %q", s.StepID)
	}
	a := f.Script[0]
	f.Script = f.Script[1:]
	for _, b := range s.Bindings {
		if b.Action == a {
			return a, nil
		}
	}
	return "", fmt.Errorf("FakeUI: action %q is not a binding on screen %q (legend: %s)", a, s.StepID, Legend(s.Bindings))
}

func (f *FakeUI) Busy(msg string) { f.Busies = append(f.Busies, msg) }
