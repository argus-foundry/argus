// Package onboarding is the step engine behind `argus init`. A wizard is an
// ordered list of Steps; each step draws screens through the small UI
// interface and declares its own key bindings, so a renderer can generate the
// key legend and dispatch keys from one list and the two can never drift.
//
// The engine knows nothing about tview: later slices (agent choice, repo
// scan, safety, optional configuration) slot in as new Steps without touching
// it. W1 ships welcome, prerequisites and finish (see steps.go).
package onboarding

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/argus-foundry/argus/internal/uxlog"
)

// Action is what a key binding asks the engine to do. Steps may define their
// own actions (the prerequisites step uses ActionRecheck).
type Action string

const (
	ActionNext    Action = "next"
	ActionBack    Action = "back"
	ActionQuit    Action = "quit"
	ActionRecheck Action = "recheck"
	// ActionScroll is handled inside a renderer (it never reaches a step).
	ActionScroll Action = "scroll"
)

// Binding is one key binding a screen declares. Keys are canonical key names
// ("enter", "esc", "q", "r", "ctrl+c", "up"); Display is what the legend
// shows for it (defaults to Keys[0]).
type Binding struct {
	Keys    []string
	Display string
	Label   string
	Action  Action
}

// Key builds a binding whose legend shows its first key.
func Key(action Action, label string, keys ...string) Binding {
	return Binding{Keys: keys, Label: label, Action: action}
}

// Shown is the key text the legend displays.
func (b Binding) Shown() string {
	if b.Display != "" {
		return b.Display
	}
	if len(b.Keys) > 0 {
		return b.Keys[0]
	}
	return ""
}

// Legend renders bindings as `enter next · esc back · q quit`.
func Legend(bs []Binding) string {
	parts := make([]string, 0, len(bs))
	for _, b := range bs {
		parts = append(parts, b.Shown()+" "+b.Label)
	}
	return strings.Join(parts, " · ")
}

// Tone colors a line.
type Tone int

const (
	ToneText Tone = iota
	ToneOK
	ToneWarn
	ToneFail
	ToneMuted
)

// Line is one row of a screen. Label (optional) is padded into a column; Fix
// (optional) renders beneath as the command to run.
type Line struct {
	Tone  Tone
	Label string
	Text  string
	Fix   string
}

// Progress is the engine-supplied position shown in the header.
type Progress struct{ Index, Total int }

// Screen is everything a renderer needs to draw one wizard page.
type Screen struct {
	StepID   string
	Title    string
	Lines    []Line
	Bindings []Binding
	Progress Progress
}

// UI is the renderer contract. Show blocks until the user presses one of the
// screen's bindings and returns its Action. Busy shows a transient message
// (and no keys) until the next Show.
type UI interface {
	Show(ctx context.Context, s Screen) (Action, error)
	Busy(msg string)
}

// Store persists wizard state. W1 writes exactly one key.
type Store interface {
	SetConfigValue(key, value string) error
}

// Nav is where the engine goes after a step.
type Nav int

const (
	NavNext Nav = iota
	NavBack
	NavQuit
)

// Step is one wizard page (or loop of pages).
type Step interface {
	ID() string
	// Applies reports whether the step is relevant on this machine.
	Applies(d Deps) bool
	Run(ctx context.Context, ui UI, d Deps) (Nav, error)
}

// Result is how a wizard run ended.
type Result struct {
	// Completed is true when the user got past the last step.
	Completed bool
}

// Run walks steps in order. Back moves to the previous applicable step (the
// first step stays put), Quit ends without completing, and walking off the end
// completes. Each step outcome is logged as `[onboarding] step <id> <outcome>`.
func Run(ctx context.Context, steps []Step, ui UI, d Deps) (Result, error) {
	idx := make([]int, 0, len(steps))
	for i, s := range steps {
		if s.Applies(d) {
			idx = append(idx, i)
		}
	}
	for pos := 0; pos < len(idx); {
		s := steps[idx[pos]]
		nav, err := s.Run(ctx, progressUI{ui, Progress{Index: pos + 1, Total: len(idx)}}, d)
		if err != nil {
			uxlog.Log("[onboarding] step %s error: %v", s.ID(), err)
			if errors.Is(err, context.Canceled) {
				return Result{}, err
			}
			return Result{}, fmt.Errorf("step %s: %w", s.ID(), err)
		}
		switch nav {
		case NavQuit:
			uxlog.Log("[onboarding] step %s quit", s.ID())
			return Result{}, nil
		case NavBack:
			uxlog.Log("[onboarding] step %s back", s.ID())
			pos = max(pos-1, 0)
		default:
			uxlog.Log("[onboarding] step %s next", s.ID())
			pos++
		}
	}
	return Result{Completed: true}, nil
}

// progressUI stamps the engine's position onto every screen a step shows.
type progressUI struct {
	UI
	p Progress
}

func (u progressUI) Show(ctx context.Context, s Screen) (Action, error) {
	s.Progress = u.p
	return u.UI.Show(ctx, s)
}
