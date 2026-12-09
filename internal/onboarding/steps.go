package onboarding

import (
	"context"
	"fmt"

	"github.com/argus-foundry/argus/internal/prereq"
)

// CompletedVersionKey is the one config key W1 writes, and only on Finish.
const CompletedVersionKey = "onboarding.completed_version"

// Version is the wizard version recorded on Finish. Bump it when a later
// release adds steps that existing users should be offered.
const Version = "1"

// Deps are the wizard's side effects, injected so every step runs against
// fakes in tests.
type Deps struct {
	// Check runs the prerequisite checks (internal/prereq).
	Check func(ctx context.Context) []prereq.Result
	// Store persists wizard state.
	Store Store
}

// Step IDs (stable: they appear in uxlog lines).
const (
	StepWelcome = "welcome"
	StepPrereqs = "prereqs"
	StepFinish  = "finish"
)

// Steps returns the W1 step list. Later slices insert theirs before finish.
func Steps() []Step {
	sh := &shared{}
	return []Step{welcomeStep{}, prereqsStep{sh}, finishStep{sh}}
}

// shared carries what the prerequisites step learned to the finish summary.
type shared struct{ results []prereq.Result }

type always struct{}

func (always) Applies(Deps) bool { return true }

// --- welcome -----------------------------------------------------------

type welcomeStep struct{ always }

func (welcomeStep) ID() string { return StepWelcome }

func (welcomeStep) Run(ctx context.Context, ui UI, _ Deps) (Nav, error) {
	a, err := ui.Show(ctx, Screen{
		StepID: StepWelcome,
		Title:  "Welcome to Argus",
		Lines: []Line{
			{Text: "Setup checks that this Mac has what Argus needs: macOS, git, your agent CLIs and the optional extras."},
			{},
			{Text: "It tells you the exact command to fix anything missing, and you can quit and come back at any time."},
			{},
			{Text: "Nothing is installed or changed on your machine; the only thing saved is that setup finished."},
		},
		Bindings: []Binding{
			Key(ActionNext, "next", "enter"),
			Key(ActionQuit, "quit", "q", "ctrl+c"),
		},
	})
	return navOf(a, err)
}

// --- prerequisites -----------------------------------------------------

type prereqsStep struct{ sh *shared }

func (prereqsStep) ID() string        { return StepPrereqs }
func (prereqsStep) Applies(Deps) bool { return true }

func (s prereqsStep) Run(ctx context.Context, ui UI, d Deps) (Nav, error) {
	for {
		ui.Busy("Checking this machine…")
		rs := d.Check(ctx)
		s.sh.results = rs
		blocked := prereq.HasFail(rs)
		a, err := ui.Show(ctx, prereqScreen(rs, blocked))
		if err != nil {
			return NavQuit, err
		}
		if a == ActionRecheck {
			continue
		}
		return navOf(a, nil)
	}
}

func prereqScreen(rs []prereq.Result, blocked bool) Screen {
	lines := resultLines(rs)
	if blocked {
		lines = append([]Line{
			{Tone: ToneFail, Text: "Required checks failed. Run the fix shown under each ✗, then press r."},
			{Tone: ToneMuted, Text: "You can quit now and run `argus init` again later."},
			{},
		}, lines...)
	}
	bs := []Binding{}
	if !blocked {
		bs = append(bs, Key(ActionNext, "next", "enter"))
	}
	bs = append(bs,
		Key(ActionBack, "back", "esc"),
		Key(ActionRecheck, "re-check", "r"),
		Key(ActionQuit, "quit", "q", "ctrl+c"),
	)
	return Screen{StepID: StepPrereqs, Title: "Prerequisites", Lines: lines, Bindings: bs}
}

func resultLines(rs []prereq.Result) []Line {
	out := make([]Line, 0, len(rs))
	for _, r := range rs {
		l := Line{Label: r.ID, Text: r.Detail, Tone: toneOf(r.Status)}
		if r.Status != prereq.OK && r.Status != prereq.Skip {
			l.Fix = r.Fix
		}
		out = append(out, l)
	}
	return out
}

func toneOf(s prereq.Status) Tone {
	switch s {
	case prereq.OK:
		return ToneOK
	case prereq.Warn:
		return ToneWarn
	case prereq.Fail:
		return ToneFail
	default:
		return ToneMuted
	}
}

// --- finish ------------------------------------------------------------

type finishStep struct{ sh *shared }

func (finishStep) ID() string        { return StepFinish }
func (finishStep) Applies(Deps) bool { return true }

func (s finishStep) Run(ctx context.Context, ui UI, d Deps) (Nav, error) {
	if prereq.HasFail(s.sh.results) {
		// Defensive: the prerequisites step never advances past a failure.
		a, err := ui.Show(ctx, Screen{
			StepID: StepFinish, Title: "Not ready yet",
			Lines:    []Line{{Tone: ToneFail, Text: "A required check still fails. Go back and fix it."}},
			Bindings: []Binding{Key(ActionBack, "back", "esc"), Key(ActionQuit, "quit", "q", "ctrl+c")},
		})
		return navOf(a, err)
	}
	a, err := ui.Show(ctx, finishScreen(s.sh.results))
	nav, err := navOf(a, err)
	if err != nil || nav != NavNext {
		return nav, err
	}
	if err := d.Store.SetConfigValue(CompletedVersionKey, Version); err != nil {
		return NavQuit, fmt.Errorf("record setup as complete: %w", err)
	}
	return NavNext, nil
}

func finishScreen(rs []prereq.Result) Screen {
	var warns []prereq.Result
	for _, r := range rs {
		if r.Status == prereq.Warn {
			warns = append(warns, r)
		}
	}
	var lines []Line
	if len(warns) == 0 {
		lines = append(lines, Line{Tone: ToneOK, Text: "Every check passed."})
	} else {
		lines = append(lines, Line{Tone: ToneWarn, Text: fmt.Sprintf("%d warning%s, none of them blocking:", len(warns), plural(len(warns)))})
		lines = append(lines, resultLines(warns)...)
	}
	lines = append(lines, Line{}, Line{Text: "Next: run `argus`."})
	return Screen{
		StepID: StepFinish, Title: "You're set",
		Lines: lines,
		Bindings: []Binding{
			Key(ActionNext, "finish", "enter"),
			Key(ActionBack, "back", "esc"),
			Key(ActionQuit, "quit", "q", "ctrl+c"),
		},
	}
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func navOf(a Action, err error) (Nav, error) {
	if err != nil {
		return NavQuit, err
	}
	switch a {
	case ActionNext:
		return NavNext, nil
	case ActionBack:
		return NavBack, nil
	default:
		return NavQuit, nil
	}
}
