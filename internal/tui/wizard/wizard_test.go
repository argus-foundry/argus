package wizard

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/argus-foundry/argus/internal/onboarding"
	"github.com/argus-foundry/argus/internal/prereq"
	"github.com/argus-foundry/argus/internal/testutil"
)

// probeKeys is every key name a user could plausibly press; the legend test
// asserts the handled subset equals the legend's keys exactly.
var probeKeys = []string{
	"enter", "esc", "space", "up", "down", "pgup", "pgdn", "ctrl+c",
	"q", "r", "j", "k", "n", "y", "x", "1", "?", "/", "h", "l", "b", "a",
}

func okRes() []prereq.Result {
	return []prereq.Result{{ID: "platform.macos", Status: prereq.OK, Detail: "macOS"}}
}

func failRes() []prereq.Result {
	return []prereq.Result{{ID: "git.version", Status: prereq.Fail, Detail: "git not found", Fix: "xcode-select --install"}}
}

func manyLines(n int) []onboarding.Line {
	var ls []onboarding.Line
	for i := range n {
		ls = append(ls, onboarding.Line{Tone: onboarding.ToneOK, Label: "check." + itoa(i), Text: "fine"})
	}
	return ls
}

// captureScreens runs the real step list and records every screen shown.
func captureScreens(t *testing.T) map[string]onboarding.Screen {
	t.Helper()
	out := map[string]onboarding.Screen{}
	for name, tc := range map[string]struct {
		rs     []prereq.Result
		script []onboarding.Action
		pick   int
	}{
		"welcome":         {okRes(), []onboarding.Action{onboarding.ActionQuit}, 0},
		"prereqs-ok":      {okRes(), []onboarding.Action{onboarding.ActionNext, onboarding.ActionQuit}, 1},
		"prereqs-blocked": {failRes(), []onboarding.Action{onboarding.ActionNext, onboarding.ActionQuit}, 1},
		"finish":          {okRes(), []onboarding.Action{onboarding.ActionNext, onboarding.ActionNext, onboarding.ActionQuit}, 2},
	} {
		f := &onboarding.FakeUI{Script: tc.script}
		rs := tc.rs
		_, err := onboarding.Run(context.Background(), onboarding.Steps(), f, onboarding.Deps{Check: func(context.Context) []prereq.Result { return rs }})
		testutil.NoError(t, err)
		out[name] = f.Screens[tc.pick]
	}
	out["overflow"] = onboarding.Screen{StepID: "x", Title: "Long", Lines: manyLines(60),
		Bindings: []onboarding.Binding{onboarding.Key(onboarding.ActionNext, "next", "enter"), onboarding.Key(onboarding.ActionQuit, "quit", "q", "ctrl+c")}}
	return out
}

// Every legend key is handled and every handled key is listed.
func TestLegendMatchesHandledKeys(t *testing.T) {
	for name, s := range captureScreens(t) {
		t.Run(name, func(t *testing.T) {
			listed := map[string]bool{}
			v := newView()
			v.lastH = 24
			v.setScreen(s, func(onboarding.Action) {})
			for _, b := range v.bindings() {
				testutil.Equal(t, b.Label != "", true)
				for _, k := range b.Keys {
					listed[k] = true
				}
			}
			// Legend text carries every binding.
			for _, b := range v.bindings() {
				if !strings.Contains(v.legend(), b.Shown()+" "+b.Label) {
					t.Errorf("legend %q missing %q", v.legend(), b.Shown()+" "+b.Label)
				}
			}
			for _, k := range append(slices.Clone(probeKeys), keysOf(v.bindings())...) {
				fresh := newView()
				fresh.lastH = 24
				var got []onboarding.Action
				fresh.setScreen(s, func(a onboarding.Action) { got = append(got, a) })
				handled := fresh.handleKey(k)
				if handled != listed[k] {
					t.Errorf("key %q: handled=%v listed=%v (legend: %s)", k, handled, listed[k], v.legend())
				}
				if handled && fresh.screen.Bindings != nil {
					wantAction := actionFor(fresh.bindings(), k)
					if wantAction != onboarding.ActionScroll && !slices.Equal(got, []onboarding.Action{wantAction}) {
						t.Errorf("key %q fired %v, want %v", k, got, wantAction)
					}
				}
			}
		})
	}
}

func keysOf(bs []onboarding.Binding) []string {
	var ks []string
	for _, b := range bs {
		ks = append(ks, b.Keys...)
	}
	return ks
}

func actionFor(bs []onboarding.Binding, k string) onboarding.Action {
	for _, b := range bs {
		if slices.Contains(b.Keys, k) {
			return b.Action
		}
	}
	return ""
}

func TestOverflowAddsScrollBinding(t *testing.T) {
	s := captureScreens(t)["overflow"]
	v := newView()
	v.lastH = 24
	v.setScreen(s, func(onboarding.Action) {})
	testutil.Equal(t, v.overflow, true)
	testutil.Equal(t, strings.Contains(v.legend(), "↑/↓ scroll"), true)
	v.handleKey("down")
	testutil.Equal(t, v.scroll, 1)
	v.handleKey("pgdn")
	v.handleKey("pgdn")
	v.handleKey("pgdn")
	testutil.Equal(t, v.scroll, len(v.rows)-v.bodyHeight(24)) // clamped at the end
	v.handleKey("k")
	v.handleKey("pgup")
	v.handleKey("pgup")
	v.handleKey("pgup")
	testutil.Equal(t, v.scroll, 0)
}

func TestActionFiresOnce(t *testing.T) {
	v := newView()
	n := 0
	v.setScreen(captureScreens(t)["welcome"], func(onboarding.Action) { n++ })
	v.handleKey("enter")
	v.handleKey("enter")
	testutil.Equal(t, n, 1)
}

func TestBusyHasNoBindings(t *testing.T) {
	v := newView()
	v.setScreen(captureScreens(t)["welcome"], func(onboarding.Action) { t.Fatal("fired while busy") })
	v.setBusy("Checking")
	testutil.Equal(t, v.handleKey("enter"), false)
	testutil.Equal(t, v.legend(), "please wait")
}

func TestKeyName(t *testing.T) {
	for _, tc := range []struct {
		ev   *tcell.EventKey
		want string
	}{
		{tcell.NewEventKey(tcell.KeyEnter, 0, 0), "enter"},
		{tcell.NewEventKey(tcell.KeyEscape, 0, 0), "esc"},
		{tcell.NewEventKey(tcell.KeyCtrlC, 0, 0), "ctrl+c"},
		{tcell.NewEventKey(tcell.KeyUp, 0, 0), "up"},
		{tcell.NewEventKey(tcell.KeyDown, 0, 0), "down"},
		{tcell.NewEventKey(tcell.KeyPgUp, 0, 0), "pgup"},
		{tcell.NewEventKey(tcell.KeyPgDn, 0, 0), "pgdn"},
		{tcell.NewEventKey(tcell.KeyRune, 'r', 0), "r"},
		{tcell.NewEventKey(tcell.KeyRune, ' ', 0), "space"},
		{tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModAlt), ""},
		{tcell.NewEventKey(tcell.KeyF1, 0, 0), ""},
	} {
		testutil.Equal(t, keyName(tc.ev), tc.want)
	}
}

func TestLayoutRows(t *testing.T) {
	rows := layoutRows([]onboarding.Line{
		{Tone: onboarding.ToneFail, Label: "git.version", Text: "git not found on this machine at all so the text must wrap onto a second line", Fix: "brew install git"},
		{},
		{Text: "plain"},
	}, 40)
	var texts []string
	for _, r := range rows {
		var b strings.Builder
		for _, s := range r {
			b.WriteString(s.text)
		}
		texts = append(texts, b.String())
	}
	testutil.Equal(t, strings.HasPrefix(texts[0], "✗ git.version  git not found"), true)
	testutil.Equal(t, strings.HasPrefix(texts[1], "               "), true) // continuation aligned under the text
	last := texts[len(texts)-3]
	testutil.Equal(t, strings.HasSuffix(last, "fix: brew install git"), true)
	testutil.Equal(t, texts[len(texts)-1], "plain")
}

func TestWrap(t *testing.T) {
	testutil.DeepEqual(t, wrap("aa bb cc dd", 5), []string{"aa bb", "cc dd"})
	testutil.DeepEqual(t, wrap("", 5), []string(nil))
	testutil.DeepEqual(t, wrap("toolongword", 4), []string{"toolongword"})
}

// --- SimulationScreen smoke ------------------------------------------------

type memStore struct {
	mu sync.Mutex
	kv map[string]string
}

func (m *memStore) SetConfigValue(k, v string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.kv == nil {
		m.kv = map[string]string{}
	}
	m.kv[k] = v
	return nil
}

func (m *memStore) get() map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps(m.kv)
}

func maps(in map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		out[k] = v
	}
	return out
}

type harness struct {
	t     *testing.T
	sim   tcell.SimulationScreen
	done  chan struct{}
	res   onboarding.Result
	err   error
	store *memStore
	runs  atomic.Int32
	fail  atomic.Bool
	mu    sync.Mutex
	snap  string
}

func start(t *testing.T, failing bool) *harness {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	// Run's SetScreen initializes the simulation screen, so nothing may touch
	// it until the first draw has been captured.
	sim := tcell.NewSimulationScreen("UTF-8")
	h := &harness{t: t, sim: sim, done: make(chan struct{}), store: &memStore{}}
	h.fail.Store(failing)
	go func() {
		defer close(h.done)
		h.res, h.err = Run(context.Background(), onboarding.Steps(), onboarding.Deps{
			Store: h.store,
			Check: func(context.Context) []prereq.Result {
				h.runs.Add(1)
				if h.fail.Load() {
					return failRes()
				}
				return okRes()
			},
		}, Options{Screen: sim, AfterDraw: h.capture})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for h.text() == "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	sim.SetSize(100, 30)
	t.Cleanup(func() {
		select {
		case <-h.done:
		default:
			h.sim.InjectKey(tcell.KeyCtrlC, 0, 0)
			<-h.done
		}
	})
	return h
}

func (h *harness) capture(s tcell.Screen) {
	s.Show() // tview calls AfterDraw before Show; flush so the snapshot is current
	cells, w, _ := s.(tcell.SimulationScreen).GetContents()
	var b strings.Builder
	for i, c := range cells {
		if len(c.Runes) > 0 {
			b.WriteRune(c.Runes[0])
		} else {
			b.WriteRune(' ')
		}
		if (i+1)%w == 0 {
			b.WriteByte('\n')
		}
	}
	h.mu.Lock()
	h.snap = b.String()
	h.mu.Unlock()
}

func (h *harness) text() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.snap
}

func (h *harness) waitFor(want string) {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(h.text(), want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.t.Fatalf("timed out waiting for %q; screen:\n%s", want, h.text())
}

func (h *harness) press(key tcell.Key, r rune) { h.sim.InjectKey(key, r, 0) }

func (h *harness) wait() {
	h.t.Helper()
	select {
	case <-h.done:
	case <-time.After(5 * time.Second):
		h.t.Fatalf("wizard did not exit; screen:\n%s", h.text())
	}
}

func TestSmoke_OpenNextRecheckQuit(t *testing.T) {
	h := start(t, false)
	h.waitFor("Welcome to Argus")
	h.waitFor("enter next · q quit")
	h.waitFor("step 1 of 3")

	h.press(tcell.KeyEnter, 0)
	h.waitFor("Prerequisites")
	h.waitFor("platform.macos")
	h.waitFor("enter next · esc back · r re-check · q quit")
	testutil.Equal(t, h.runs.Load(), int32(1))

	h.press(tcell.KeyRune, 'r')
	deadline := time.Now().Add(5 * time.Second)
	for h.runs.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	testutil.Equal(t, h.runs.Load(), int32(2))
	h.waitFor("enter next · esc back · r re-check · q quit")

	h.press(tcell.KeyRune, 'q')
	h.wait()
	testutil.NoError(t, h.err)
	testutil.Equal(t, h.res.Completed, false)
	testutil.Equal(t, len(h.store.get()), 0)
}

func TestSmoke_FullRunWritesOnlyCompletedVersion(t *testing.T) {
	h := start(t, false)
	h.waitFor("Welcome to Argus")
	h.press(tcell.KeyEnter, 0)
	h.waitFor("Prerequisites")
	h.press(tcell.KeyEnter, 0)
	h.waitFor("Every check passed.")
	h.waitFor("Next: run `argus`.")
	h.press(tcell.KeyEnter, 0)
	h.wait()
	testutil.NoError(t, h.err)
	testutil.Equal(t, h.res.Completed, true)
	testutil.DeepEqual(t, h.store.get(), map[string]string{onboarding.CompletedVersionKey: onboarding.Version})
}

func TestSmoke_FailureBlocksNextUntilFixed(t *testing.T) {
	h := start(t, true)
	h.waitFor("Welcome to Argus")
	h.press(tcell.KeyEnter, 0)
	h.waitFor("fix: xcode-select --install")
	h.waitFor("esc back · r re-check · q quit")
	if strings.Contains(h.text(), "enter next") {
		t.Fatalf("blocked screen still lists enter:\n%s", h.text())
	}
	h.press(tcell.KeyEnter, 0) // ignored
	time.Sleep(50 * time.Millisecond)
	h.waitFor("Required checks failed")

	h.fail.Store(false)
	h.press(tcell.KeyRune, 'r')
	h.waitFor("enter next · esc back · r re-check · q quit")
	h.press(tcell.KeyEscape, 0)
	h.waitFor("Welcome to Argus") // back works

	h.press(tcell.KeyCtrlC, 0)
	h.wait()
	testutil.Equal(t, h.res.Completed, false)
}

// A screen that fails to start (no /dev/tty, EPERM in a sandbox) ends
// app.Run before the engine has shown anything. Show and Busy must return
// instead of blocking forever on tview's dead update queue.
func TestTviewUI_DoesNotBlockOnStoppedApp(t *testing.T) {
	stopped := make(chan struct{})
	close(stopped)
	ui := &tviewUI{app: tview.NewApplication(), v: newView(), stopped: stopped}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		ui.Busy("checking")
		_, err := ui.Show(ctx, onboarding.Screen{StepID: "x"})
		ui.queue(ui.app.Stop)
		finished <- err
	}()
	select {
	case err := <-finished:
		testutil.ErrorIs(t, err, context.DeadlineExceeded)
	case <-time.After(3 * time.Second):
		t.Fatal("Show/Busy blocked on a stopped app")
	}
}
