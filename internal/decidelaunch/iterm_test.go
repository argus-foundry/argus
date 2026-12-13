package decidelaunch

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/itermapi"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/uxlog"
)

const (
	itermTarget  = "http://127.0.0.1:7743/decide#ticket=secret-ticket&board=23&item=17"
	argusSession = "ARGUS-UUID"
	argusEnv     = "w0t1p0:" + argusSession
)

// fakeITerm is a stateful in-memory iTerm2: CreateTab inserts a tab and
// CloseSessions removes sessions, so a sequence of launches can be checked
// for "exactly one board tab". Sessions in browsers are browser sessions
// (CreateTab with "Custom Command": "Browser" adds one). It is safe for
// concurrent use, and every method fails once its context is done, like the
// real client whose connection dies with a canceled read or write.
type fakeITerm struct {
	t *testing.T

	mu        sync.Mutex
	windows   []itermapi.Window
	vars      map[string]string // sessionID+"/"+name -> value
	browsers  map[string]bool
	calls     []string
	deadlines []time.Time
	nextID    int
	props     map[string]any
	closed    bool

	listErr, createErr, getErr, setErr, closeErr, activateErr, propErr error
	blockCreate                                                        bool
	createDelay                                                        time.Duration
}

func newFakeITerm(t *testing.T, windows ...itermapi.Window) *fakeITerm {
	return &fakeITerm{t: t, windows: windows, vars: map[string]string{}, browsers: map[string]bool{}}
}

// tagBoard marks sessions as Argus board tabs; browser says whether iTerm2
// reports them as browser sessions.
func (f *fakeITerm) tagBoard(browser bool, sessions ...string) {
	for _, s := range sessions {
		f.vars[s+"/"+boardVariable] = "1"
		f.browsers[s] = browser
	}
}

// record logs the call under f.mu, which the caller must hold.
func (f *fakeITerm) record(ctx context.Context, call string) error {
	f.calls = append(f.calls, call)
	d, ok := ctx.Deadline()
	if !ok {
		f.t.Errorf("%s: context has no deadline", call)
	}
	f.deadlines = append(f.deadlines, d)
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("itermapi: %s: %w", call, err)
	}
	return nil
}

func (f *fakeITerm) callLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *fakeITerm) resetCalls() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.deadlines = nil, nil
}

func (f *fakeITerm) ListSessions(ctx context.Context) ([]itermapi.Window, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record(ctx, "list"); err != nil {
		return nil, err
	}
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]itermapi.Window, len(f.windows))
	for i, w := range f.windows {
		out[i] = itermapi.Window{ID: w.ID, Tabs: slices.Clone(w.Tabs)}
	}
	return out, nil
}

func (f *fakeITerm) CreateTab(ctx context.Context, windowID string, tabIndex int, props map[string]any) (string, error) {
	f.mu.Lock()
	err := f.record(ctx, fmt.Sprintf("create %s %d", windowID, tabIndex))
	f.props = props
	block, delay, createErr := f.blockCreate, f.createDelay, f.createErr
	f.mu.Unlock()
	if err != nil {
		return "", err
	}
	if block {
		<-ctx.Done()
		return "", fmt.Errorf("itermapi: create_tab: %w", ctx.Err())
	}
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return "", fmt.Errorf("itermapi: create_tab: %w", ctx.Err())
		}
	}
	if createErr != nil {
		return "", createErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	id := fmt.Sprintf("NEW-%d", f.nextID)
	f.browsers[id] = props["Custom Command"] == "Browser"
	for i := range f.windows {
		if f.windows[i].ID == windowID {
			tab := itermapi.Tab{ID: "tab-" + id, SessionIDs: []string{id}}
			tabs := f.windows[i].Tabs
			tabIndex = min(tabIndex, len(tabs))
			f.windows[i].Tabs = slices.Insert(slices.Clone(tabs), tabIndex, tab)
		}
	}
	return id, nil
}

func (f *fakeITerm) GetVariable(ctx context.Context, sessionID, name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record(ctx, "get "+sessionID+" "+name); err != nil {
		return "", err
	}
	if f.getErr != nil {
		return "", f.getErr
	}
	return f.vars[sessionID+"/"+name], nil
}

func (f *fakeITerm) SetVariable(ctx context.Context, sessionID, name, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record(ctx, "set "+sessionID+" "+name+"="+value); err != nil {
		return err
	}
	if f.setErr != nil {
		return f.setErr
	}
	f.vars[sessionID+"/"+name] = value
	return nil
}

// GetProfileProperty answers "Custom Command" as iTerm2 does: raw JSON,
// "Browser" for a browser session, "No" for a plain terminal.
func (f *fakeITerm) GetProfileProperty(ctx context.Context, sessionID string, keys ...string) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record(ctx, "prop "+sessionID+" "+strings.Join(keys, ",")); err != nil {
		return nil, err
	}
	if f.propErr != nil {
		return nil, f.propErr
	}
	out := map[string]string{}
	for _, k := range keys {
		if k != "Custom Command" {
			continue
		}
		out[k] = `"No"`
		if f.browsers[sessionID] {
			out[k] = `"Browser"`
		}
	}
	return out, nil
}

func (f *fakeITerm) CloseSessions(ctx context.Context, force bool, sessionIDs ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record(ctx, fmt.Sprintf("close force=%t %s", force, strings.Join(sessionIDs, ","))); err != nil {
		return err
	}
	if f.closeErr != nil {
		return f.closeErr
	}
	for wi := range f.windows {
		var tabs []itermapi.Tab
		for _, tab := range f.windows[wi].Tabs {
			tab.SessionIDs = slices.DeleteFunc(slices.Clone(tab.SessionIDs), func(s string) bool { return slices.Contains(sessionIDs, s) })
			if len(tab.SessionIDs) > 0 {
				tabs = append(tabs, tab)
			}
		}
		f.windows[wi].Tabs = tabs
	}
	return nil
}

func (f *fakeITerm) Activate(ctx context.Context, sessionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record(ctx, "activate "+sessionID); err != nil {
		return err
	}
	return f.activateErr
}

func (f *fakeITerm) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	return nil
}

// boardSessions returns every session tagged as a board in the window.
func (f *fakeITerm) boardSessions(windowID string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, w := range f.windows {
		if w.ID != windowID {
			continue
		}
		for _, tab := range w.Tabs {
			for _, s := range tab.SessionIDs {
				if f.vars[s+"/"+boardVariable] == "1" {
					out = append(out, s)
				}
			}
		}
	}
	return out
}

func tab(sessions ...string) itermapi.Tab {
	return itermapi.Tab{ID: "tab-" + sessions[0], SessionIDs: sessions}
}

// testHome stands in for $HOME; the real home directory is never consulted.
const testHome = "/test-home"

var homePluginPath = testHome + "/Applications/iTermBrowserPlugin.app"

// itermEnv installs eligible seams (darwin env, plugin present in
// /Applications, dial to f) and returns a reader for the captured ux log.
// The Launch Services lookup answers "not registered" unless a test says
// otherwise.
type itermEnv struct {
	mu         sync.Mutex
	env        map[string]string
	plugin     bool // /Applications/iTermBrowserPlugin.app exists
	homePlugin bool // ~/Applications/iTermBrowserPlugin.app exists
	stats      []string
	// Launch Services lookup fake: bundleFound/bundleErr answer it,
	// bundleBlock waits for the context to end instead.
	bundleFound bool
	bundleErr   error
	bundleBlock bool
	lookups     int
	lookupCtx   time.Time
	dialErr     error
	dialed      int
	dialCtx     time.Time
	logPath     string
}

func setupITerm(t *testing.T, f *fakeITerm) *itermEnv {
	t.Helper()
	resetITermState()
	t.Cleanup(resetITermState)
	e := &itermEnv{env: map[string]string{"ITERM_SESSION_ID": argusEnv, "HOME": testHome}, plugin: true}
	oldEnv, oldStat, oldDial, oldLookup := lookupEnv, statPath, dialITerm, lookupBundle
	oldBudget, oldReserve, oldCreate := itermBudget, itermCreateReserve, itermCreateTimeout
	t.Cleanup(func() {
		lookupEnv, statPath, dialITerm, lookupBundle = oldEnv, oldStat, oldDial, oldLookup
		itermBudget, itermCreateReserve, itermCreateTimeout = oldBudget, oldReserve, oldCreate
	})
	lookupEnv = func(k string) (string, bool) {
		e.mu.Lock()
		defer e.mu.Unlock()
		v, ok := e.env[k]
		return v, ok
	}
	statPath = func(p string) (fs.FileInfo, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.stats = append(e.stats, p)
		switch {
		case p == browserPluginPath && e.plugin, p == homePluginPath && e.homePlugin:
			return nil, nil
		case p != browserPluginPath && p != homePluginPath:
			t.Errorf("unexpected stat of %q", p)
		}
		return nil, fs.ErrNotExist
	}
	lookupBundle = func(ctx context.Context) (bool, error) {
		e.mu.Lock()
		e.lookups++
		d, ok := ctx.Deadline()
		testutil.True(t, ok)
		e.lookupCtx = d
		block, found, err := e.bundleBlock, e.bundleFound, e.bundleErr
		e.mu.Unlock()
		if block {
			<-ctx.Done()
			return false, ctx.Err()
		}
		return found, err
	}
	dialITerm = func(ctx context.Context) (itermapi.Client, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.dialed++
		d, ok := ctx.Deadline()
		testutil.True(t, ok)
		testutil.True(t, time.Until(d) > 0 && time.Until(d) <= 1500*time.Millisecond)
		e.dialCtx = d
		if e.dialErr != nil {
			return nil, e.dialErr
		}
		if f == nil {
			return nil, errors.New("no fake")
		}
		return f, nil
	}
	e.logPath = filepath.Join(t.TempDir(), "ux.log")
	uxlog.Close()
	testutil.NoError(t, uxlog.Init(e.logPath))
	t.Cleanup(uxlog.Close)
	return e
}

func (e *itermEnv) log(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(e.logPath)
	testutil.NoError(t, err)
	return string(data)
}

// launch runs open on darwin, recording whether the AppleScript reuse and
// the fallback ran; the fallback must always receive the original URL.
func launch(t *testing.T, platform, target string) (ran, fellBack bool, err error) {
	t.Helper()
	run := func(context.Context, string, string) (string, error) { ran = true; return "no-match", nil }
	fallback := func(raw string) error {
		fellBack = true
		testutil.Equal(t, raw, target)
		return nil
	}
	err = open(platform, target, run, fallback)
	return ran, fellBack, err
}

func argusWindow() itermapi.Window {
	return itermapi.Window{ID: "w1", Tabs: []itermapi.Tab{tab("OTHER"), tab(argusSession), tab("SHELL")}}
}

// tabSessions returns the session IDs of every tab in the window.
func (f *fakeITerm) tabSessions(windowID string) [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out [][]string
	for _, w := range f.windows {
		if w.ID != windowID {
			continue
		}
		for _, tab := range w.Tabs {
			out = append(out, slices.Clone(tab.SessionIDs))
		}
	}
	return out
}

func TestITerm_FirstLaunchOpensTabAfterArgus(t *testing.T) {
	f := newFakeITerm(t, argusWindow())
	e := setupITerm(t, f)

	ran, fellBack, err := launch(t, "darwin", itermTarget)
	testutil.NoError(t, err)
	testutil.False(t, ran)
	testutil.False(t, fellBack)
	testutil.DeepEqual(t, f.callLog(), []string{
		"list",
		"get OTHER user.argusBoard",
		"get SHELL user.argusBoard",
		"create w1 2",
		"set NEW-1 user.argusBoard=1",
		"activate NEW-1",
	})
	testutil.DeepEqual(t, f.props, map[string]any{"Custom Command": "Browser", "Initial URL": itermTarget})
	testutil.True(t, f.closed)
	// Discovery runs under the launch budget; CreateTab and the steps after
	// it share their own context so a sent create is never abandoned.
	testutil.Equal(t, len(f.deadlines), 6)
	for _, d := range f.deadlines[:3] {
		testutil.Equal(t, d, e.dialCtx)
	}
	for _, d := range f.deadlines[3:] {
		testutil.Equal(t, d, f.deadlines[3])
	}
	testutil.True(t, f.deadlines[3].After(e.dialCtx))
	testutil.Equal(t, rememberedBoard(), "NEW-1")
	testutil.DeepEqual(t, f.tabSessions("w1"), [][]string{{"OTHER"}, {argusSession}, {"NEW-1"}, {"SHELL"}})
	logs := e.log(t)
	testutil.Contains(t, logs, "[decide] iterm opened replaced=false elapsed=")
	testutil.False(t, strings.Contains(logs, "secret"))
}

func TestITerm_RelaunchReplacesRememberedTab(t *testing.T) {
	f := newFakeITerm(t, argusWindow())
	e := setupITerm(t, f)

	_, _, err := launch(t, "darwin", itermTarget)
	testutil.NoError(t, err)
	f.resetCalls()

	ran, fellBack, err := launch(t, "darwin", itermTarget)
	testutil.NoError(t, err)
	testutil.False(t, ran)
	testutil.False(t, fellBack)
	testutil.DeepEqual(t, f.callLog(), []string{
		"list",
		"prop NEW-1 Custom Command",
		"get OTHER user.argusBoard",
		"get SHELL user.argusBoard",
		"create w1 2",
		"set NEW-2 user.argusBoard=1",
		"close force=true NEW-1",
		"activate NEW-2",
	})
	testutil.DeepEqual(t, f.boardSessions("w1"), []string{"NEW-2"})
	testutil.DeepEqual(t, f.tabSessions("w1"), [][]string{{"OTHER"}, {argusSession}, {"NEW-2"}, {"SHELL"}})
	testutil.Equal(t, rememberedBoard(), "NEW-2")
	testutil.Contains(t, e.log(t), "[decide] iterm opened replaced=true elapsed=")
}

func TestITerm_RestartReplacesTaggedTab(t *testing.T) {
	w := argusWindow()
	w.Tabs = append(w.Tabs, tab("OLD-BOARD"))
	f := newFakeITerm(t, w)
	f.tagBoard(true, "OLD-BOARD")
	setupITerm(t, f)

	ran, fellBack, err := launch(t, "darwin", itermTarget)
	testutil.NoError(t, err)
	testutil.False(t, ran)
	testutil.False(t, fellBack)
	testutil.DeepEqual(t, f.callLog(), []string{
		"list",
		"get OTHER user.argusBoard",
		"get SHELL user.argusBoard",
		"get OLD-BOARD user.argusBoard",
		"prop OLD-BOARD Custom Command",
		"create w1 3",
		"set NEW-1 user.argusBoard=1",
		"close force=true OLD-BOARD",
		"activate NEW-1",
	})
	testutil.DeepEqual(t, f.boardSessions("w1"), []string{"NEW-1"})
	testutil.DeepEqual(t, f.tabSessions("w1"), [][]string{{"OTHER"}, {argusSession}, {"SHELL"}, {"NEW-1"}})
}

// Spec scenario "Terminal session tagged as the board": any program can set
// its own user variables (OSC 1337 SetUserVar), so the tag alone never
// authorizes a force-close.
func TestITerm_TaggedTerminalSessionIsLeftOpen(t *testing.T) {
	f := newFakeITerm(t, itermapi.Window{ID: "w1", Tabs: []itermapi.Tab{tab(argusSession), tab("TERM")}})
	f.tagBoard(false, "TERM")
	e := setupITerm(t, f)

	ran, fellBack, err := launch(t, "darwin", itermTarget)
	testutil.NoError(t, err)
	testutil.False(t, ran)
	testutil.False(t, fellBack)
	for _, c := range f.callLog() {
		testutil.False(t, strings.HasPrefix(c, "close "))
	}
	testutil.DeepEqual(t, f.tabSessions("w1"), [][]string{{argusSession}, {"NEW-1"}, {"TERM"}})
	logs := e.log(t)
	testutil.Contains(t, logs, "[decide] iterm skipped non-browser board candidate")
	testutil.Contains(t, logs, "[decide] iterm opened replaced=false")
}

func TestITerm_BoardSessionSelection(t *testing.T) {
	for _, tc := range []struct {
		name       string
		windows    []itermapi.Window
		tagged     []string // tagged browser sessions
		browsers   []string // untagged browser sessions
		remembered string
		wantCalls  []string
		wantTabs   [][]string // final tabs of w1
	}{
		{
			name:      "argus own tagged session is never a board",
			windows:   []itermapi.Window{{ID: "w1", Tabs: []itermapi.Tab{tab(argusSession)}}},
			tagged:    []string{argusSession},
			wantCalls: []string{"list", "create w1 1", "set NEW-1 user.argusBoard=1", "activate NEW-1"},
			wantTabs:  [][]string{{argusSession}, {"NEW-1"}},
		},
		{
			name:       "remembered argus own session is ignored",
			windows:    []itermapi.Window{{ID: "w1", Tabs: []itermapi.Tab{tab(argusSession), tab("SHELL")}}},
			browsers:   []string{argusSession},
			remembered: argusSession,
			wantCalls:  []string{"list", "get SHELL user.argusBoard", "create w1 1", "set NEW-1 user.argusBoard=1", "activate NEW-1"},
			wantTabs:   [][]string{{argusSession}, {"NEW-1"}, {"SHELL"}},
		},
		{
			name:       "stale remembered session falls back to tag scan",
			windows:    []itermapi.Window{{ID: "w1", Tabs: []itermapi.Tab{tab(argusSession), tab("TAGGED")}}},
			tagged:     []string{"TAGGED"},
			remembered: "GONE",
			wantCalls: []string{
				"list", "get TAGGED user.argusBoard", "prop TAGGED Custom Command", "create w1 1",
				"set NEW-1 user.argusBoard=1", "close force=true TAGGED", "activate NEW-1",
			},
			wantTabs: [][]string{{argusSession}, {"NEW-1"}},
		},
		{
			name: "remembered session in another window is closed after creating beside argus",
			windows: []itermapi.Window{
				{ID: "w0", Tabs: []itermapi.Tab{tab("AWAY")}},
				{ID: "w1", Tabs: []itermapi.Tab{tab("SHELL"), tab(argusSession)}},
			},
			browsers:   []string{"AWAY"},
			remembered: "AWAY",
			wantCalls: []string{
				"list", "prop AWAY Custom Command", "get SHELL user.argusBoard", "create w1 2",
				"set NEW-1 user.argusBoard=1", "close force=true AWAY", "activate NEW-1",
			},
			wantTabs: [][]string{{"SHELL"}, {argusSession}, {"NEW-1"}},
		},
		{
			name: "tagged session in another window is ignored",
			windows: []itermapi.Window{
				{ID: "w0", Tabs: []itermapi.Tab{tab("FOREIGN")}},
				{ID: "w1", Tabs: []itermapi.Tab{tab(argusSession)}},
			},
			tagged:    []string{"FOREIGN"},
			wantCalls: []string{"list", "create w1 1", "set NEW-1 user.argusBoard=1", "activate NEW-1"},
			wantTabs:  [][]string{{argusSession}, {"NEW-1"}},
		},
		{
			name:       "remembered split in argus tab is replaced beside argus",
			windows:    []itermapi.Window{{ID: "w1", Tabs: []itermapi.Tab{tab(argusSession, "SPLIT")}}},
			browsers:   []string{"SPLIT"},
			remembered: "SPLIT",
			wantCalls: []string{
				"list", "prop SPLIT Custom Command", "create w1 1",
				"set NEW-1 user.argusBoard=1", "close force=true SPLIT", "activate NEW-1",
			},
			wantTabs: [][]string{{argusSession}, {"NEW-1"}},
		},
		{
			name:       "remembered terminal session is never closed",
			windows:    []itermapi.Window{{ID: "w1", Tabs: []itermapi.Tab{tab(argusSession), tab("TERM")}}},
			remembered: "TERM",
			wantCalls: []string{
				"list", "prop TERM Custom Command", "create w1 1", "set NEW-1 user.argusBoard=1", "activate NEW-1",
			},
			wantTabs: [][]string{{argusSession}, {"NEW-1"}, {"TERM"}},
		},
		{
			name:    "every stale tagged browser tab is closed",
			windows: []itermapi.Window{{ID: "w1", Tabs: []itermapi.Tab{tab(argusSession), tab("A"), tab("B")}}},
			tagged:  []string{"A", "B"},
			wantCalls: []string{
				"list", "get A user.argusBoard", "prop A Custom Command", "get B user.argusBoard", "prop B Custom Command",
				"create w1 1", "set NEW-1 user.argusBoard=1", "close force=true A,B", "activate NEW-1",
			},
			wantTabs: [][]string{{argusSession}, {"NEW-1"}},
		},
		{
			name:       "remembered and tagged boards are both closed",
			windows:    []itermapi.Window{{ID: "w1", Tabs: []itermapi.Tab{tab(argusSession), tab("SHELL"), tab("REM"), tab("TAG")}}},
			tagged:     []string{"REM", "TAG"},
			remembered: "REM",
			wantCalls: []string{
				"list", "prop REM Custom Command", "get SHELL user.argusBoard", "get TAG user.argusBoard", "prop TAG Custom Command",
				"create w1 2", "set NEW-1 user.argusBoard=1", "close force=true REM,TAG", "activate NEW-1",
			},
			wantTabs: [][]string{{argusSession}, {"SHELL"}, {"NEW-1"}},
		},
		{
			name:    "board tab left of argus gives the new tab its index",
			windows: []itermapi.Window{{ID: "w1", Tabs: []itermapi.Tab{tab("OLD"), tab(argusSession), tab("SHELL")}}},
			tagged:  []string{"OLD"},
			wantCalls: []string{
				"list", "get OLD user.argusBoard", "prop OLD Custom Command", "get SHELL user.argusBoard",
				"create w1 0", "set NEW-1 user.argusBoard=1", "close force=true OLD", "activate NEW-1",
			},
			wantTabs: [][]string{{"NEW-1"}, {argusSession}, {"SHELL"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeITerm(t, tc.windows...)
			f.tagBoard(true, tc.tagged...)
			for _, s := range tc.browsers {
				f.browsers[s] = true
			}
			setupITerm(t, f)
			rememberBoard(tc.remembered)

			ran, fellBack, err := launch(t, "darwin", itermTarget)
			testutil.NoError(t, err)
			testutil.False(t, ran)
			testutil.False(t, fellBack)
			testutil.DeepEqual(t, f.callLog(), tc.wantCalls)
			testutil.DeepEqual(t, f.tabSessions("w1"), tc.wantTabs)
		})
	}
}

// Spec scenario "Rapid repeated launches": each `o` press runs on its own
// goroutine, and the attempts are serialized so they cannot both replace
// the same old tab.
func TestITerm_ConcurrentLaunchesLeaveOneBoardTab(t *testing.T) {
	f := newFakeITerm(t, itermapi.Window{ID: "w1", Tabs: []itermapi.Tab{tab(argusSession), tab("OLD")}})
	f.tagBoard(true, "OLD")
	f.createDelay = 30 * time.Millisecond // widen the window an unserialized launch would race in
	setupITerm(t, f)

	var wg sync.WaitGroup
	var mu sync.Mutex
	fellBack := 0
	for range 2 {
		wg.Go(func() {
			run := func(context.Context, string, string) (string, error) { return "no-match", nil }
			err := open("darwin", itermTarget, run, func(string) error {
				mu.Lock()
				fellBack++
				mu.Unlock()
				return nil
			})
			testutil.NoError(t, err)
		})
	}
	wg.Wait()

	testutil.Equal(t, fellBack, 0)
	testutil.DeepEqual(t, f.boardSessions("w1"), []string{"NEW-2"})
	testutil.DeepEqual(t, f.tabSessions("w1"), [][]string{{argusSession}, {"NEW-2"}})
	testutil.Equal(t, rememberedBoard(), "NEW-2")
}

// With too little budget left, CreateTab is never sent: a create that
// iTerm2 performs after the caller gave up would duplicate the board in the
// default browser.
func TestITerm_LowBudgetSkipsCreate(t *testing.T) {
	f := newFakeITerm(t, argusWindow())
	e := setupITerm(t, f)
	itermBudget = 400 * time.Millisecond // below the default 500ms create reserve

	ran, fellBack, err := launch(t, "darwin", itermTarget)
	testutil.NoError(t, err)
	testutil.True(t, ran)
	testutil.True(t, fellBack)
	for _, c := range f.callLog() {
		testutil.False(t, strings.HasPrefix(c, "create "))
	}
	testutil.Equal(t, rememberedBoard(), "")
	testutil.Contains(t, e.log(t), "[decide] iterm fallback reason=timeout")
}

// A create that finishes after the launch budget has expired still counts:
// CreateTab and the steps after it run under their own context, so nothing
// falls back to the browser and the post-create steps do not fail.
func TestITerm_SlowCreatePastBudgetDoesNotFallBack(t *testing.T) {
	w := argusWindow()
	w.Tabs = append(w.Tabs, tab("OLD"))
	f := newFakeITerm(t, w)
	f.tagBoard(true, "OLD")
	f.createDelay = 200 * time.Millisecond
	e := setupITerm(t, f)
	itermBudget = 80 * time.Millisecond
	itermCreateReserve = 20 * time.Millisecond
	rememberBoard("OLD")

	ran, fellBack, err := launch(t, "darwin", itermTarget)
	testutil.NoError(t, err)
	testutil.False(t, ran)
	testutil.False(t, fellBack)
	calls := f.callLog()
	testutil.DeepEqual(t, calls[len(calls)-4:], []string{
		"create w1 3", "set NEW-1 user.argusBoard=1", "close force=true OLD", "activate NEW-1",
	})
	testutil.True(t, time.Now().After(e.dialCtx)) // the budget really expired
	testutil.DeepEqual(t, f.boardSessions("w1"), []string{"NEW-1"})
	logs := e.log(t)
	testutil.Contains(t, logs, "[decide] iterm opened replaced=true")
	testutil.False(t, strings.Contains(logs, "failed"))
	testutil.False(t, strings.Contains(logs, "reason="))
}

// Failures after the tab exists are logged but never open a browser tab too.
func TestITerm_PostCreateFailuresDoNotFallBack(t *testing.T) {
	boom := fmt.Errorf("itermapi: %w: boom", itermapi.ErrRPC)
	for _, tc := range []struct {
		name    string
		setup   func(*fakeITerm)
		wantLog string
		wantRem string
	}{
		{name: "tag", setup: func(f *fakeITerm) { f.setErr = boom }, wantLog: "[decide] iterm tag failed class=rpc-error", wantRem: "NEW-1"},
		{name: "close old", setup: func(f *fakeITerm) { f.closeErr = boom }, wantLog: "[decide] iterm close old tab failed class=rpc-error", wantRem: "NEW-1"},
		{name: "activate", setup: func(f *fakeITerm) { f.activateErr = boom }, wantLog: "[decide] iterm activate failed class=rpc-error", wantRem: "NEW-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := argusWindow()
			w.Tabs = append(w.Tabs, tab("OLD"))
			f := newFakeITerm(t, w)
			f.browsers["OLD"] = true
			tc.setup(f)
			e := setupITerm(t, f)
			rememberBoard("OLD")

			ran, fellBack, err := launch(t, "darwin", itermTarget)
			testutil.NoError(t, err)
			testutil.False(t, ran)
			testutil.False(t, fellBack)
			testutil.True(t, f.closed)
			testutil.Equal(t, rememberedBoard(), tc.wantRem)
			logs := e.log(t)
			testutil.Contains(t, logs, tc.wantLog)
			testutil.Contains(t, logs, "[decide] iterm opened")
			testutil.False(t, strings.Contains(logs, "secret"))
			testutil.False(t, strings.Contains(logs, "boom"))
		})
	}
}

func TestITerm_FallsBackToExistingFlow(t *testing.T) {
	rpc := fmt.Errorf("itermapi: %w: status 3", itermapi.ErrRPC)
	for _, tc := range []struct {
		name      string
		platform  string
		setup     func(*itermEnv, *fakeITerm)
		wantClass string // "" means no iterm log line at all
		wantDial  bool
		wantClose bool
		wantRun   bool
	}{
		{name: "not darwin", platform: "linux", wantClass: ""},
		{name: "ITERM_SESSION_ID unset", setup: func(e *itermEnv, _ *fakeITerm) { delete(e.env, "ITERM_SESSION_ID") }, wantClass: "not-iterm", wantRun: true},
		{name: "ITERM_SESSION_ID empty", setup: func(e *itermEnv, _ *fakeITerm) { e.env["ITERM_SESSION_ID"] = "" }, wantClass: "not-iterm", wantRun: true},
		{name: "ITERM_SESSION_ID without uuid", setup: func(e *itermEnv, _ *fakeITerm) { e.env["ITERM_SESSION_ID"] = "w0t1p0" }, wantClass: "not-iterm", wantRun: true},
		{name: "ITERM_SESSION_ID empty uuid", setup: func(e *itermEnv, _ *fakeITerm) { e.env["ITERM_SESSION_ID"] = "w0t1p0:" }, wantClass: "not-iterm", wantRun: true},
		{name: "plugin missing", setup: func(e *itermEnv, _ *fakeITerm) { e.plugin = false }, wantClass: "no-plugin", wantRun: true},
		{name: "api unavailable", setup: func(e *itermEnv, _ *fakeITerm) {
			e.dialErr = fmt.Errorf("itermapi: %w: no api socket", itermapi.ErrUnavailable)
		}, wantClass: "unavailable", wantDial: true, wantRun: true},
		{name: "auth denied", setup: func(e *itermEnv, _ *fakeITerm) {
			e.dialErr = fmt.Errorf("itermapi: %w: handshake rejected", itermapi.ErrAuth)
		}, wantClass: "auth-denied", wantDial: true, wantRun: true},
		{name: "dial timeout", setup: func(e *itermEnv, _ *fakeITerm) {
			e.dialErr = fmt.Errorf("itermapi: dial: %w", context.DeadlineExceeded)
		}, wantClass: "timeout", wantDial: true, wantRun: true},
		{name: "argus session missing", setup: func(e *itermEnv, _ *fakeITerm) { e.env["ITERM_SESSION_ID"] = "w9t9p9:ELSEWHERE" },
			wantClass: "no-own-session", wantDial: true, wantClose: true, wantRun: true},
		{name: "list sessions rpc error", setup: func(_ *itermEnv, f *fakeITerm) { f.listErr = rpc },
			wantClass: "rpc-error", wantDial: true, wantClose: true, wantRun: true},
		{name: "get variable rpc error", setup: func(_ *itermEnv, f *fakeITerm) { f.getErr = rpc },
			wantClass: "rpc-error", wantDial: true, wantClose: true, wantRun: true},
		{name: "profile property rpc error", setup: func(_ *itermEnv, f *fakeITerm) {
			f.tagBoard(true, "SHELL")
			f.propErr = rpc
		}, wantClass: "rpc-error", wantDial: true, wantClose: true, wantRun: true},
		{name: "remembered profile property rpc error", setup: func(_ *itermEnv, f *fakeITerm) {
			rememberBoard("SHELL")
			f.propErr = rpc
		}, wantClass: "rpc-error", wantDial: true, wantClose: true, wantRun: true},
		{name: "create tab rpc error", setup: func(_ *itermEnv, f *fakeITerm) { f.createErr = rpc },
			wantClass: "rpc-error", wantDial: true, wantClose: true, wantRun: true},
		{name: "create tab auth error", setup: func(_ *itermEnv, f *fakeITerm) {
			f.createErr = fmt.Errorf("itermapi: %w: rejected", itermapi.ErrAuth)
		}, wantClass: "auth-denied", wantDial: true, wantClose: true, wantRun: true},
		{name: "budget too short to create", setup: func(_ *itermEnv, f *fakeITerm) {
			itermBudget = 20 * time.Millisecond
			f.blockCreate = true
		}, wantClass: "timeout", wantDial: true, wantClose: true, wantRun: true},
		{name: "create tab times out", setup: func(_ *itermEnv, f *fakeITerm) {
			itermCreateReserve = 0
			itermCreateTimeout = 20 * time.Millisecond
			f.blockCreate = true
		}, wantClass: "timeout", wantDial: true, wantClose: true, wantRun: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeITerm(t, argusWindow())
			e := setupITerm(t, f)
			if tc.setup != nil {
				tc.setup(e, f)
			}
			remembered := rememberedBoard()
			platform := tc.platform
			if platform == "" {
				platform = "darwin"
			}

			ran, fellBack, err := launch(t, platform, itermTarget)
			testutil.NoError(t, err)
			testutil.True(t, fellBack)
			testutil.Equal(t, ran, tc.wantRun)
			testutil.Equal(t, e.dialed > 0, tc.wantDial)
			testutil.Equal(t, f.closed, tc.wantClose)
			testutil.Equal(t, rememberedBoard(), remembered) // a fallback never remembers a tab
			for _, c := range f.callLog() {
				testutil.False(t, strings.HasPrefix(c, "set ") || strings.HasPrefix(c, "close ") || strings.HasPrefix(c, "activate "))
			}
			if tc.wantClass == "" || tc.wantClass == "not-iterm" {
				// The cheap checks short-circuit before any stat or subprocess.
				testutil.Equal(t, len(e.stats), 0)
				testutil.Equal(t, e.lookups, 0)
			}
			logs := e.log(t)
			testutil.False(t, strings.Contains(logs, "secret"))
			testutil.False(t, strings.Contains(logs, "status 3"))
			if tc.wantClass == "" {
				testutil.False(t, strings.Contains(logs, "[decide] iterm"))
				return
			}
			testutil.Contains(t, logs, "[decide] iterm fallback reason="+tc.wantClass)
		})
	}
}

// iTerm2 finds its Browser Plugin through Launch Services wherever it lives,
// so Argus checks both Applications folders, then asks Launch Services by
// bundle identifier, under the launch budget.
func TestITerm_PluginDetection(t *testing.T) {
	for _, tc := range []struct {
		name        string
		setup       func(*itermEnv)
		wantStats   []string
		wantLookups int
		wantClass   string // "" means the tab opened
	}{
		{name: "in /Applications", wantStats: []string{browserPluginPath}},
		{name: "in ~/Applications", setup: func(e *itermEnv) { e.plugin, e.homePlugin = false, true },
			wantStats: []string{browserPluginPath, homePluginPath}},
		{name: "registered with Launch Services", setup: func(e *itermEnv) { e.plugin, e.bundleFound = false, true },
			wantStats: []string{browserPluginPath, homePluginPath}, wantLookups: 1},
		{name: "HOME unset skips ~/Applications", setup: func(e *itermEnv) {
			e.plugin, e.bundleFound = false, true
			delete(e.env, "HOME")
		}, wantStats: []string{browserPluginPath}, wantLookups: 1},
		{name: "HOME empty skips ~/Applications", setup: func(e *itermEnv) {
			e.plugin, e.bundleFound = false, true
			e.env["HOME"] = ""
		}, wantStats: []string{browserPluginPath}, wantLookups: 1},
		{name: "not registered", setup: func(e *itermEnv) { e.plugin = false },
			wantStats: []string{browserPluginPath, homePluginPath}, wantLookups: 1, wantClass: "no-plugin"},
		{name: "lookup error", setup: func(e *itermEnv) {
			e.plugin, e.bundleFound, e.bundleErr = false, true, errors.New("osascript: exit status 1")
		}, wantStats: []string{browserPluginPath, homePluginPath}, wantLookups: 1, wantClass: "no-plugin"},
		{name: "lookup reports deadline", setup: func(e *itermEnv) {
			e.plugin, e.bundleErr = false, fmt.Errorf("lookup: %w", context.DeadlineExceeded)
		}, wantStats: []string{browserPluginPath, homePluginPath}, wantLookups: 1, wantClass: "timeout"},
		{name: "lookup outlasts the budget", setup: func(e *itermEnv) {
			e.plugin, e.bundleBlock = false, true
			itermBudget = 20 * time.Millisecond
		}, wantStats: []string{browserPluginPath, homePluginPath}, wantLookups: 1, wantClass: "timeout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeITerm(t, argusWindow())
			e := setupITerm(t, f)
			if tc.setup != nil {
				tc.setup(e)
			}

			start := time.Now()
			ran, fellBack, err := launch(t, "darwin", itermTarget)
			testutil.NoError(t, err)
			testutil.True(t, time.Since(start) < time.Second)
			testutil.DeepEqual(t, e.stats, tc.wantStats)
			testutil.Equal(t, e.lookups, tc.wantLookups)
			logs := e.log(t)
			testutil.False(t, strings.Contains(logs, "secret"))
			testutil.False(t, strings.Contains(logs, "exit status"))
			if tc.wantClass != "" {
				testutil.True(t, fellBack)
				testutil.True(t, ran)
				testutil.Equal(t, e.dialed, 0)
				testutil.Contains(t, logs, "[decide] iterm fallback reason="+tc.wantClass)
				return
			}
			testutil.False(t, fellBack)
			testutil.Equal(t, e.dialed, 1)
			if tc.wantLookups > 0 {
				// The lookup shares the launch's budget context with the dial.
				testutil.Equal(t, e.lookupCtx, e.dialCtx)
			}
			testutil.Contains(t, logs, "[decide] iterm opened")
		})
	}
}

// A found plugin is remembered for the process; a missing one is checked
// again on every launch, so installing the plugin needs no Argus restart.
func TestITerm_PluginResultCaching(t *testing.T) {
	t.Run("positive is cached", func(t *testing.T) {
		f := newFakeITerm(t, argusWindow())
		e := setupITerm(t, f)
		e.plugin, e.bundleFound = false, true

		_, fellBack, err := launch(t, "darwin", itermTarget)
		testutil.NoError(t, err)
		testutil.False(t, fellBack)
		testutil.Equal(t, e.lookups, 1)

		e.stats = nil
		_, fellBack, err = launch(t, "darwin", itermTarget)
		testutil.NoError(t, err)
		testutil.False(t, fellBack)
		testutil.Equal(t, e.lookups, 1)
		testutil.Equal(t, len(e.stats), 0)
	})
	t.Run("negative is rechecked", func(t *testing.T) {
		f := newFakeITerm(t, argusWindow())
		e := setupITerm(t, f)
		e.plugin = false

		_, fellBack, err := launch(t, "darwin", itermTarget)
		testutil.NoError(t, err)
		testutil.True(t, fellBack)
		testutil.Equal(t, e.lookups, 1)

		// The plugin is installed after the first launch.
		e.bundleFound = true
		_, fellBack, err = launch(t, "darwin", itermTarget)
		testutil.NoError(t, err)
		testutil.False(t, fellBack)
		testutil.Equal(t, e.lookups, 2)
	})
	t.Run("error is rechecked", func(t *testing.T) {
		f := newFakeITerm(t, argusWindow())
		e := setupITerm(t, f)
		e.plugin, e.bundleErr = false, errors.New("osascript failed")

		_, fellBack, _ := launch(t, "darwin", itermTarget)
		testutil.True(t, fellBack)
		e.bundleErr, e.bundleFound = nil, true
		_, fellBack, _ = launch(t, "darwin", itermTarget)
		testutil.False(t, fellBack)
		testutil.Equal(t, e.lookups, 2)
	})
}

func TestITerm_ParseBundleLookup(t *testing.T) {
	for _, tc := range []struct {
		out     string
		want    bool
		wantErr bool
	}{
		{"yes\n", true, false},
		{"yes", true, false},
		{"no\n", false, false},
		{"", false, true},
		{"maybe\n", false, true},
	} {
		t.Run(fmt.Sprintf("%q", tc.out), func(t *testing.T) {
			got, err := parseBundleLookup([]byte(tc.out))
			testutil.Equal(t, got, tc.want)
			testutil.Equal(t, err != nil, tc.wantErr)
		})
	}
}

// The lookup script asks Launch Services for the plugin by bundle id and
// takes nothing from argv or the environment.
func TestITerm_BundleLookupCommand(t *testing.T) {
	cmd := bundleLookupCommand(context.Background())
	testutil.DeepEqual(t, cmd.Args, []string{"/usr/bin/osascript", "-"})
	testutil.Contains(t, bundleLookupScript, `use framework "AppKit"`)
	testutil.Contains(t, bundleLookupScript, `URLForApplicationWithBundleIdentifier:"com.googlecode.iterm2.iTermBrowserPlugin"`)
	testutil.True(t, cmd.Stdin != nil)
}

// A hung iTerm2 must not hang the launch: discovery stops at the budget and
// a sent CreateTab stops at its own short timeout.
func TestITerm_DeadlineBoundsTheAttempt(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*fakeITerm)
	}{
		{"discovery", func(f *fakeITerm) {
			itermBudget = 30 * time.Millisecond
			f.blockCreate = true
		}},
		{"create", func(f *fakeITerm) {
			itermCreateReserve = 0
			itermCreateTimeout = 30 * time.Millisecond
			f.blockCreate = true
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeITerm(t, argusWindow())
			setupITerm(t, f)
			tc.setup(f)

			start := time.Now()
			_, fellBack, err := launch(t, "darwin", itermTarget)
			testutil.NoError(t, err)
			testutil.True(t, fellBack)
			testutil.True(t, time.Since(start) < time.Second)
		})
	}
}

func TestITerm_IsBrowserSession(t *testing.T) {
	for _, tc := range []struct {
		name  string
		props map[string]string
		want  bool
	}{
		{"browser", map[string]string{"Custom Command": `"Browser"`}, true},
		{"browser with json whitespace", map[string]string{"Custom Command": ` "Browser" `}, true},
		{"terminal", map[string]string{"Custom Command": `"No"`}, false},
		{"custom shell command", map[string]string{"Custom Command": `"Yes"`}, false},
		{"lowercase", map[string]string{"Custom Command": `"browser"`}, false},
		{"unquoted", map[string]string{"Custom Command": `Browser`}, false},
		{"null", map[string]string{"Custom Command": `null`}, false},
		{"missing", map[string]string{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Equal(t, isBrowserProfile(tc.props), tc.want)
		})
	}
}

func TestITerm_FallbackReasonLoggedOncePerClass(t *testing.T) {
	e := setupITerm(t, nil)
	e.plugin = false
	for range 3 {
		_, fellBack, err := launch(t, "darwin", itermTarget)
		testutil.NoError(t, err)
		testutil.True(t, fellBack)
	}
	delete(e.env, "ITERM_SESSION_ID")
	for range 2 {
		_, _, _ = launch(t, "darwin", itermTarget)
	}
	logs := e.log(t)
	testutil.Equal(t, strings.Count(logs, "reason=no-plugin"), 1)
	testutil.Equal(t, strings.Count(logs, "reason=not-iterm"), 1)
}

// An invalid launch URL never reaches iTerm2.
func TestITerm_InvalidURLSkipsITerm(t *testing.T) {
	for _, target := range []string{
		"http://127.0.0.1:7743/other#ticket=secret",
		"http://127.0.0.1:7743/decide#board=1",
		"file:///decide#ticket=secret",
	} {
		t.Run(target, func(t *testing.T) {
			f := newFakeITerm(t, argusWindow())
			e := setupITerm(t, f)
			_, fellBack, err := launch(t, "darwin", target)
			testutil.NoError(t, err)
			testutil.True(t, fellBack)
			testutil.Equal(t, e.dialed, 0)
			testutil.Equal(t, len(f.callLog()), 0)
		})
	}
}

func TestITerm_SessionIDParsing(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"w0t1p0:ABC-123", "ABC-123"},
		{"w0t1p0:", ""},
		{"w0t1p0", ""},
		{"", ""},
		{":ABC", "ABC"},
	} {
		t.Run(tc.in, func(t *testing.T) {
			testutil.Equal(t, itermSessionUUID(tc.in), tc.want)
		})
	}
}

func TestITerm_ClassifyErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("x: %w", context.DeadlineExceeded), "timeout"},
		{fmt.Errorf("x: %w", itermapi.ErrUnavailable), "unavailable"},
		{fmt.Errorf("x: %w", itermapi.ErrAuth), "auth-denied"},
		{fmt.Errorf("x: %w", itermapi.ErrRPC), "rpc-error"},
		{errors.New("other"), "rpc-error"},
	} {
		t.Run(tc.want+"/"+tc.err.Error(), func(t *testing.T) {
			testutil.Equal(t, classifyITermError(context.Background(), tc.err), tc.want)
		})
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	testutil.Equal(t, classifyITermError(ctx, itermapi.ErrRPC), "timeout")
}
