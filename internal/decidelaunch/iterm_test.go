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
// for "exactly one board tab".
type fakeITerm struct {
	t         *testing.T
	windows   []itermapi.Window
	vars      map[string]string // sessionID+"/"+name -> value
	calls     []string
	deadlines []time.Time
	nextID    int
	props     map[string]any
	closed    bool

	listErr, createErr, getErr, setErr, closeErr, activateErr error
	blockCreate                                               bool
}

func newFakeITerm(t *testing.T, windows ...itermapi.Window) *fakeITerm {
	return &fakeITerm{t: t, windows: windows, vars: map[string]string{}}
}

func (f *fakeITerm) record(ctx context.Context, call string) {
	f.calls = append(f.calls, call)
	d, ok := ctx.Deadline()
	if !ok {
		f.t.Errorf("%s: context has no deadline", call)
	}
	f.deadlines = append(f.deadlines, d)
}

func (f *fakeITerm) ListSessions(ctx context.Context) ([]itermapi.Window, error) {
	f.record(ctx, "list")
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
	f.record(ctx, fmt.Sprintf("create %s %d", windowID, tabIndex))
	f.props = props
	if f.blockCreate {
		<-ctx.Done()
		return "", fmt.Errorf("itermapi: create_tab: %w", ctx.Err())
	}
	if f.createErr != nil {
		return "", f.createErr
	}
	f.nextID++
	id := fmt.Sprintf("NEW-%d", f.nextID)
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
	f.record(ctx, "get "+sessionID+" "+name)
	if f.getErr != nil {
		return "", f.getErr
	}
	return f.vars[sessionID+"/"+name], nil
}

func (f *fakeITerm) SetVariable(ctx context.Context, sessionID, name, value string) error {
	f.record(ctx, "set "+sessionID+" "+name+"="+value)
	if f.setErr != nil {
		return f.setErr
	}
	f.vars[sessionID+"/"+name] = value
	return nil
}

func (f *fakeITerm) CloseSessions(ctx context.Context, force bool, sessionIDs ...string) error {
	f.record(ctx, fmt.Sprintf("close force=%t %s", force, strings.Join(sessionIDs, ",")))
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
	f.record(ctx, "activate "+sessionID)
	return f.activateErr
}

func (f *fakeITerm) Close() error {
	f.closed = true
	return nil
}

// boardSessions returns every session tagged as a board in the window.
func (f *fakeITerm) boardSessions(windowID string) []string {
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

// itermEnv installs eligible seams (darwin env, plugin present, dial to f)
// and returns a reader for the captured ux log.
type itermEnv struct {
	env     map[string]string
	plugin  bool
	dialErr error
	dialed  int
	dialCtx time.Time
	logPath string
}

func setupITerm(t *testing.T, f *fakeITerm) *itermEnv {
	t.Helper()
	resetITermState()
	t.Cleanup(resetITermState)
	e := &itermEnv{env: map[string]string{"ITERM_SESSION_ID": argusEnv}, plugin: true}
	oldEnv, oldStat, oldDial, oldBudget := lookupEnv, statPath, dialITerm, itermBudget
	t.Cleanup(func() { lookupEnv, statPath, dialITerm, itermBudget = oldEnv, oldStat, oldDial, oldBudget })
	lookupEnv = func(k string) (string, bool) { v, ok := e.env[k]; return v, ok }
	statPath = func(p string) (fs.FileInfo, error) {
		testutil.Equal(t, p, browserPluginPath)
		if e.plugin {
			return nil, nil
		}
		return nil, fs.ErrNotExist
	}
	dialITerm = func(ctx context.Context) (itermapi.Client, error) {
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

func TestITerm_FirstLaunchOpensTabAfterArgus(t *testing.T) {
	f := newFakeITerm(t, argusWindow())
	e := setupITerm(t, f)

	ran, fellBack, err := launch(t, "darwin", itermTarget)
	testutil.NoError(t, err)
	testutil.False(t, ran)
	testutil.False(t, fellBack)
	testutil.DeepEqual(t, f.calls, []string{
		"list",
		"get OTHER user.argusBoard",
		"get SHELL user.argusBoard",
		"create w1 2",
		"set NEW-1 user.argusBoard=1",
		"activate NEW-1",
	})
	testutil.DeepEqual(t, f.props, map[string]any{"Custom Command": "Browser", "Initial URL": itermTarget})
	testutil.True(t, f.closed)
	for _, d := range f.deadlines {
		testutil.Equal(t, d, e.dialCtx) // one context for the whole attempt
	}
	testutil.Equal(t, rememberedBoard(), "NEW-1")
	logs := e.log(t)
	testutil.Contains(t, logs, "[decide] iterm opened replaced=false elapsed=")
	testutil.False(t, strings.Contains(logs, "secret"))
}

func TestITerm_RelaunchReplacesRememberedTab(t *testing.T) {
	f := newFakeITerm(t, argusWindow())
	e := setupITerm(t, f)

	_, _, err := launch(t, "darwin", itermTarget)
	testutil.NoError(t, err)
	f.calls = nil

	ran, fellBack, err := launch(t, "darwin", itermTarget)
	testutil.NoError(t, err)
	testutil.False(t, ran)
	testutil.False(t, fellBack)
	testutil.DeepEqual(t, f.calls, []string{
		"list",
		"create w1 2",
		"set NEW-2 user.argusBoard=1",
		"close force=true NEW-1",
		"activate NEW-2",
	})
	testutil.DeepEqual(t, f.boardSessions("w1"), []string{"NEW-2"})
	testutil.Equal(t, len(f.windows[0].Tabs), 4)
	testutil.Equal(t, f.windows[0].Tabs[2].SessionIDs[0], "NEW-2")
	testutil.Equal(t, rememberedBoard(), "NEW-2")
	testutil.Contains(t, e.log(t), "[decide] iterm opened replaced=true elapsed=")
}

func TestITerm_RestartReplacesTaggedTab(t *testing.T) {
	w := argusWindow()
	w.Tabs = append(w.Tabs, tab("OLD-BOARD"))
	f := newFakeITerm(t, w)
	f.vars["OLD-BOARD/"+boardVariable] = "1"
	setupITerm(t, f)

	ran, fellBack, err := launch(t, "darwin", itermTarget)
	testutil.NoError(t, err)
	testutil.False(t, ran)
	testutil.False(t, fellBack)
	testutil.DeepEqual(t, f.calls, []string{
		"list",
		"get OTHER user.argusBoard",
		"get SHELL user.argusBoard",
		"get OLD-BOARD user.argusBoard",
		"create w1 3",
		"set NEW-1 user.argusBoard=1",
		"close force=true OLD-BOARD",
		"activate NEW-1",
	})
	testutil.DeepEqual(t, f.boardSessions("w1"), []string{"NEW-1"})
	testutil.Equal(t, f.windows[0].Tabs[3].SessionIDs[0], "NEW-1")
}

func TestITerm_BoardSessionSelection(t *testing.T) {
	for _, tc := range []struct {
		name       string
		windows    []itermapi.Window
		tagged     []string
		remembered string
		wantCalls  []string
	}{
		{
			name:      "argus own session is never a board",
			windows:   []itermapi.Window{{ID: "w1", Tabs: []itermapi.Tab{tab(argusSession)}}},
			tagged:    []string{argusSession},
			wantCalls: []string{"list", "create w1 1", "set NEW-1 user.argusBoard=1", "activate NEW-1"},
		},
		{
			name:       "stale remembered session falls back to tag scan",
			windows:    []itermapi.Window{{ID: "w1", Tabs: []itermapi.Tab{tab(argusSession), tab("TAGGED")}}},
			tagged:     []string{"TAGGED"},
			remembered: "GONE",
			wantCalls: []string{
				"list", "get TAGGED user.argusBoard", "create w1 1",
				"set NEW-1 user.argusBoard=1", "close force=true TAGGED", "activate NEW-1",
			},
		},
		{
			name: "remembered session in another window is closed after creating beside argus",
			windows: []itermapi.Window{
				{ID: "w0", Tabs: []itermapi.Tab{tab("AWAY")}},
				{ID: "w1", Tabs: []itermapi.Tab{tab("SHELL"), tab(argusSession)}},
			},
			remembered: "AWAY",
			wantCalls: []string{
				"list", "create w1 2", "set NEW-1 user.argusBoard=1", "close force=true AWAY", "activate NEW-1",
			},
		},
		{
			name: "tagged session in another window is ignored",
			windows: []itermapi.Window{
				{ID: "w0", Tabs: []itermapi.Tab{tab("FOREIGN")}},
				{ID: "w1", Tabs: []itermapi.Tab{tab(argusSession)}},
			},
			tagged:    []string{"FOREIGN"},
			wantCalls: []string{"list", "create w1 1", "set NEW-1 user.argusBoard=1", "activate NEW-1"},
		},
		{
			name:       "remembered split in argus tab is replaced beside argus",
			windows:    []itermapi.Window{{ID: "w1", Tabs: []itermapi.Tab{tab(argusSession, "SPLIT")}}},
			remembered: "SPLIT",
			wantCalls: []string{
				"list", "create w1 1", "set NEW-1 user.argusBoard=1", "close force=true SPLIT", "activate NEW-1",
			},
		},
		{
			name:      "first tagged session wins",
			windows:   []itermapi.Window{{ID: "w1", Tabs: []itermapi.Tab{tab(argusSession), tab("A"), tab("B")}}},
			tagged:    []string{"A", "B"},
			wantCalls: []string{"list", "get A user.argusBoard", "create w1 1", "set NEW-1 user.argusBoard=1", "close force=true A", "activate NEW-1"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeITerm(t, tc.windows...)
			for _, s := range tc.tagged {
				f.vars[s+"/"+boardVariable] = "1"
			}
			setupITerm(t, f)
			rememberBoard(tc.remembered)

			ran, fellBack, err := launch(t, "darwin", itermTarget)
			testutil.NoError(t, err)
			testutil.False(t, ran)
			testutil.False(t, fellBack)
			testutil.DeepEqual(t, f.calls, tc.wantCalls)
		})
	}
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
		{name: "tag", setup: func(f *fakeITerm) { f.setErr = boom }, wantLog: "[decide] iterm tag failed", wantRem: "NEW-1"},
		{name: "close old", setup: func(f *fakeITerm) { f.closeErr = boom }, wantLog: "[decide] iterm close old tab failed", wantRem: "NEW-1"},
		{name: "activate", setup: func(f *fakeITerm) { f.activateErr = boom }, wantLog: "[decide] iterm activate failed", wantRem: "NEW-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := argusWindow()
			w.Tabs = append(w.Tabs, tab("OLD"))
			f := newFakeITerm(t, w)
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
		{name: "create tab rpc error", setup: func(_ *itermEnv, f *fakeITerm) { f.createErr = rpc },
			wantClass: "rpc-error", wantDial: true, wantClose: true, wantRun: true},
		{name: "create tab auth error", setup: func(_ *itermEnv, f *fakeITerm) {
			f.createErr = fmt.Errorf("itermapi: %w: rejected", itermapi.ErrAuth)
		}, wantClass: "auth-denied", wantDial: true, wantClose: true, wantRun: true},
		{name: "deadline exceeded", setup: func(_ *itermEnv, f *fakeITerm) {
			itermBudget = 20 * time.Millisecond
			f.blockCreate = true
		}, wantClass: "timeout", wantDial: true, wantClose: true, wantRun: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeITerm(t, argusWindow())
			e := setupITerm(t, f)
			if tc.setup != nil {
				tc.setup(e, f)
			}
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
			testutil.Equal(t, rememberedBoard(), "")
			for _, c := range f.calls {
				testutil.False(t, strings.HasPrefix(c, "set ") || strings.HasPrefix(c, "close ") || strings.HasPrefix(c, "activate "))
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

// The deadline case must actually stop at the budget, not hang.
func TestITerm_DeadlineBoundsTheAttempt(t *testing.T) {
	f := newFakeITerm(t, argusWindow())
	f.blockCreate = true
	setupITerm(t, f)
	itermBudget = 30 * time.Millisecond

	start := time.Now()
	_, fellBack, err := launch(t, "darwin", itermTarget)
	testutil.NoError(t, err)
	testutil.True(t, fellBack)
	testutil.True(t, time.Since(start) < time.Second)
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
			testutil.Equal(t, len(f.calls), 0)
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
