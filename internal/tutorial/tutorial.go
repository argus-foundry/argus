// Package tutorial is the pure lesson engine behind the TUI's docked coach
// panel. It knows nothing about tview or the App: the App publishes Events
// it already observes, the engine decides whether the current step's goal
// was met, and the coach panel renders the View it returns. Nothing here
// ever consumes a key.
package tutorial

import (
	"regexp"
	"strings"
	"time"
)

// HintAfter is how long a step may sit without progress before its hint shows.
const HintAfter = 45 * time.Second

// FlashFor is how long the "step done" confirmation stays visible.
const FlashFor = 1500 * time.Millisecond

// EventKind is a closed enum of things the App can observe for this lesson set.
type EventKind int

const (
	EventTabSwitched EventKind = iota + 1
	EventHelpOpened
	EventHelpClosed
	EventPaletteOpened
	EventPaletteClosed
)

// Event is one observation published by the App. Tab is set for
// EventTabSwitched ("tasks", "projects", "settings", "resident").
type Event struct {
	Kind EventKind
	Tab  string
}

// GoalKind is a closed enum: lesson content cannot ask for a goal the engine
// cannot detect.
type GoalKind string

const (
	// GoalNone marks an informational step; it only ends via Skip or quit.
	GoalNone          GoalKind = "none"
	GoalTabSwitched   GoalKind = "tab_switched"
	GoalHelpOpened    GoalKind = "help_opened"
	GoalHelpClosed    GoalKind = "help_closed"
	GoalPaletteOpened GoalKind = "palette_opened"
	GoalPaletteClosed GoalKind = "palette_closed"
)

// Valid reports whether k is one of the known goal kinds.
func (k GoalKind) Valid() bool {
	switch k {
	case GoalNone, GoalTabSwitched, GoalHelpOpened, GoalHelpClosed, GoalPaletteOpened, GoalPaletteClosed:
		return true
	}
	return false
}

// Goal is a predicate over a single Event.
type Goal struct {
	Kind GoalKind
	Tab  string // GoalTabSwitched only
}

// Met reports whether ev satisfies the goal.
func (g Goal) Met(ev Event) bool {
	switch g.Kind {
	case GoalTabSwitched:
		return ev.Kind == EventTabSwitched && ev.Tab == g.Tab
	case GoalHelpOpened:
		return ev.Kind == EventHelpOpened
	case GoalHelpClosed:
		return ev.Kind == EventHelpClosed
	case GoalPaletteOpened:
		return ev.Kind == EventPaletteOpened
	case GoalPaletteClosed:
		return ev.Kind == EventPaletteClosed
	}
	return false
}

// Step is one instruction with a goal. Instruction and Hint may reference live
// bindings as {key:global.palette} and literal keys as {lit:Esc}.
type Step struct {
	ID          string
	Title       string // short past-tense-able label used in the "done" flash
	Instruction string
	Hint        string
	Goal        Goal
}

// Lesson is an ordered list of steps. The last step is the closing step.
type Lesson struct {
	ID    string
	Title string
	Steps []Step
}

// Segment is a run of instruction text; Key segments are rendered highlighted.
type Segment struct {
	Text string
	Key  bool
}

var refRe = regexp.MustCompile(`\{(key|lit):([^}]*)\}`)

// Resolver maps a keymap action id ("global.palette") to its bound key.
type Resolver func(action string) (string, bool)

// Render splits text into plain and highlighted-key segments, resolving
// {key:action} through resolve so a rebind shows correctly. An unbound or
// unknown action renders as "(unbound)".
func Render(text string, resolve Resolver) []Segment {
	var segs []Segment
	last := 0
	for _, m := range refRe.FindAllStringSubmatchIndex(text, -1) {
		if m[0] > last {
			segs = append(segs, Segment{Text: text[last:m[0]]})
		}
		kind, arg := text[m[2]:m[3]], text[m[4]:m[5]]
		key := arg
		if kind == "key" {
			key = "(unbound)"
			if resolve != nil {
				if k, ok := resolve(arg); ok && k != "" {
					key = k
				}
			}
		}
		segs = append(segs, Segment{Text: key, Key: true})
		last = m[1]
	}
	if last < len(text) {
		segs = append(segs, Segment{Text: text[last:]})
	}
	return segs
}

// KeyRefs returns every action id referenced as {key:...} in text.
func KeyRefs(text string) []string {
	var refs []string
	for _, m := range refRe.FindAllStringSubmatch(text, -1) {
		if m[1] == "key" {
			refs = append(refs, m[2])
		}
	}
	return refs
}

// Progress is the persisted tutorial state.
type Progress struct {
	Lesson    string `json:"lesson"`
	Step      int    `json:"step"`
	Completed bool   `json:"completed"`
	Active    bool   `json:"active"`
	Hidden    bool   `json:"hidden"`
}

// View is what the coach panel draws.
type View struct {
	Lesson    string
	Step      int // 1-based
	Total     int
	Title     string
	Segments  []Segment
	Hint      []Segment // empty until HintAfter has passed
	Flash     string    // "" unless a step just completed
	Final     bool
	Completed bool
}

// Session runs one lesson. It is not safe for concurrent use; the App owns it
// on the tview goroutine.
type Session struct {
	lesson     Lesson
	step       int
	completed  bool
	stepStart  time.Time
	flash      string
	flashUntil time.Time
}

// New starts a lesson at its first step.
func New(l Lesson, now time.Time) *Session {
	return &Session{lesson: l, stepStart: now}
}

// Resume restores a session from saved progress. A saved step outside the
// lesson (content changed) restarts from the top.
func Resume(l Lesson, p Progress, now time.Time) *Session {
	s := New(l, now)
	if p.Lesson == l.ID && p.Step > 0 && p.Step < len(l.Steps) {
		s.step = p.Step
		s.completed = p.Completed
	}
	s.completed = s.completed || s.step == len(l.Steps)-1
	return s
}

// Lesson returns the running lesson.
func (s *Session) Lesson() Lesson { return s.lesson }

// StepIndex is the zero-based current step.
func (s *Session) StepIndex() int { return s.step }

// Completed reports whether the closing step has been reached.
func (s *Session) Completed() bool { return s.completed }

func (s *Session) cur() Step { return s.lesson.Steps[s.step] }

func (s *Session) advance(now time.Time) {
	s.flash = s.cur().Title
	s.flashUntil = now.Add(FlashFor)
	s.step++
	s.stepStart = now
	if s.step >= len(s.lesson.Steps)-1 {
		s.step = len(s.lesson.Steps) - 1
		s.completed = true
	}
}

// Observe feeds one event; it reports whether the step advanced. The closing
// step has no goal and never advances.
func (s *Session) Observe(ev Event, now time.Time) bool {
	if s.step >= len(s.lesson.Steps)-1 || !s.cur().Goal.Met(ev) {
		return false
	}
	s.advance(now)
	return true
}

// Skip moves past the current step without its goal; false on the closing step.
func (s *Session) Skip(now time.Time) bool {
	if s.step >= len(s.lesson.Steps)-1 {
		return false
	}
	s.advance(now)
	return true
}

// View renders the current step. resolve is the live keymap resolver.
func (s *Session) View(now time.Time, resolve Resolver) View {
	st := s.cur()
	v := View{
		Lesson:    s.lesson.Title,
		Step:      s.step + 1,
		Total:     len(s.lesson.Steps),
		Title:     st.Title,
		Segments:  Render(st.Instruction, resolve),
		Final:     s.step == len(s.lesson.Steps)-1,
		Completed: s.completed,
	}
	if st.Hint != "" && !v.Final && now.Sub(s.stepStart) >= HintAfter {
		v.Hint = Render(st.Hint, resolve)
	}
	if s.flash != "" && now.Before(s.flashUntil) {
		v.Flash = s.flash
	}
	return v
}

// HintDue reports whether the hint is visible at now (for [tutorial] logging).
func (s *Session) HintDue(now time.Time) bool {
	return s.cur().Hint != "" && s.step < len(s.lesson.Steps)-1 && now.Sub(s.stepStart) >= HintAfter
}

// Progress snapshots persisted state; active and hidden are owned by the App.
func (s *Session) Progress(active, hidden bool) Progress {
	return Progress{Lesson: s.lesson.ID, Step: s.step, Completed: s.completed, Active: active, Hidden: hidden}
}

// PlainText flattens segments for tests and logs.
func PlainText(segs []Segment) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(s.Text)
	}
	return b.String()
}
