package decidelaunch

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/argus-foundry/argus/internal/itermapi"
	"github.com/argus-foundry/argus/internal/uxlog"
)

const (
	// browserPluginApp is the Browser Plugin's bundle name. iTerm2 itself
	// finds the plugin through Launch Services by browserPluginBundleID
	// wherever it lives, so the Applications folders are only the cheap
	// first checks (browserPluginPath, then ~/Applications).
	browserPluginApp      = "iTermBrowserPlugin.app"
	browserPluginPath     = "/Applications/" + browserPluginApp
	browserPluginBundleID = "com.googlecode.iterm2.iTermBrowserPlugin"
	// boardVariable tags the board session so a later Argus run can find it.
	// Any program can set its own user variables (OSC 1337 SetUserVar), so
	// the tag only nominates a candidate; profilePropCommand decides.
	boardVariable = "user.argusBoard"
	// profilePropCommand is the profile property that makes a session an
	// iTerm2 browser session when its value is the JSON string "Browser". A
	// terminal session can never become a browser session.
	profilePropCommand = "Custom Command"
	browserCommand     = "Browser"
)

// Log lines (all `[decide] iterm`, class-only; never the URL, ticket,
// cookie or an error string):
//
//	fallback reason=<class>   once per class per process; classes are
//	                          not-iterm, no-plugin (not found, or the Launch
//	                          Services lookup failed), unavailable,
//	                          auth-denied, no-own-session, timeout (budget
//	                          expired, including during the plugin lookup, or
//	                          too little left to send CreateTab), rpc-error
//	opened replaced=<bool> elapsed=<ms>
//	skipped non-browser board candidate   a tagged or remembered session
//	                          iTerm2 does not report as a browser (left open)
//	tag failed / close old tab failed / activate failed class=<class>
//	                          after the tab exists; logged, never a fallback

// Seams, replaced in tests (TestMain disarms them for the whole package).
var (
	lookupEnv = os.LookupEnv
	statPath  = os.Stat
	dialITerm = itermapi.Dial
	// lookupBundle asks Launch Services whether the Browser Plugin is
	// registered; it runs under the launch budget context.
	lookupBundle = lookupBundleLS
	// itermBudget bounds discovery (dial, list, board lookup).
	itermBudget = 1500 * time.Millisecond
	// itermCreateReserve: with less budget than this left, CreateTab is not
	// sent and the launch falls back, so a create iTerm2 performs is never
	// abandoned and then duplicated in the default browser.
	itermCreateReserve = 500 * time.Millisecond
	// itermCreateTimeout bounds CreateTab and the steps after it (tag,
	// close, activate), on a context of their own.
	itermCreateTimeout = 2 * time.Second
)

// Process-local state: the board session opened by this process, the
// fallback classes already logged, and whether the Browser Plugin has been
// found (only a positive answer is kept, so installing the plugin needs no
// restart). launchMu serializes whole iTerm2 attempts: each `o` press runs
// on its own goroutine, and two overlapping attempts would both replace the
// same old tab and leave two boards.
var (
	launchMu      sync.Mutex
	boardMu       sync.Mutex
	boardSession  string
	loggedClasses sync.Map
	pluginFound   atomic.Bool
)

func rememberedBoard() string {
	boardMu.Lock()
	defer boardMu.Unlock()
	return boardSession
}

func rememberBoard(id string) {
	boardMu.Lock()
	defer boardMu.Unlock()
	boardSession = id
}

func resetITermState() {
	rememberBoard("")
	loggedClasses.Clear()
	pluginFound.Store(false)
}

// checkBrowserPlugin reports why the Browser Plugin counts as missing ("" when
// installed): no-plugin when neither Applications folder has it and Launch
// Services does not know it (or the lookup failed), timeout when the lookup
// ran out of budget. A positive answer is remembered for the process.
func checkBrowserPlugin(ctx context.Context) string {
	if pluginFound.Load() {
		return ""
	}
	paths := []string{browserPluginPath}
	if home, ok := lookupEnv("HOME"); ok && home != "" {
		paths = append(paths, filepath.Join(home, "Applications", browserPluginApp))
	}
	for _, p := range paths {
		if _, err := statPath(p); err == nil {
			pluginFound.Store(true)
			return ""
		}
	}
	found, err := lookupBundle(ctx)
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case err != nil, !found:
		return "no-plugin"
	}
	pluginFound.Store(true)
	return ""
}

// bundleLookupScript prints "yes" when Launch Services knows an application
// with the Browser Plugin's bundle identifier, "no" otherwise.
const bundleLookupScript = `use AppleScript version "2.4"
use framework "AppKit"
set appURL to current application's NSWorkspace's sharedWorkspace()'s URLForApplicationWithBundleIdentifier:"` + browserPluginBundleID + `"
if appURL is missing value then return "no"
return "yes"
`

// lookupBundleLS runs bundleLookupScript; exec.CommandContext kills osascript
// when ctx (the launch budget) ends.
func lookupBundleLS(ctx context.Context) (bool, error) {
	out, err := bundleLookupCommand(ctx).Output()
	if err != nil {
		return false, err
	}
	return parseBundleLookup(out)
}

// bundleLookupCommand builds (without starting) the osascript child that
// reads bundleLookupScript from stdin.
func bundleLookupCommand(ctx context.Context) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-")
	cmd.Stdin = strings.NewReader(bundleLookupScript)
	return cmd
}

var errBundleLookupOutput = errors.New("decidelaunch: unexpected bundle lookup output")

func parseBundleLookup(out []byte) (bool, error) {
	switch strings.TrimSpace(string(out)) {
	case "yes":
		return true, nil
	case "no":
		return false, nil
	}
	return false, errBundleLookupOutput
}

// logITermFallback records why the iTerm2 path was skipped, once per class
// per process. Only the class is logged: never the URL or an error string.
func logITermFallback(class string) {
	if _, seen := loggedClasses.LoadOrStore(class, struct{}{}); !seen {
		uxlog.Log("[decide] iterm fallback reason=%s", class)
	}
}

// itermSessionUUID returns the unique session identifier from an
// ITERM_SESSION_ID value ("w0t0p0:UUID"), or "" when it has none.
func itermSessionUUID(v string) string {
	_, id, ok := strings.Cut(v, ":")
	if !ok {
		return ""
	}
	return id
}

func classifyITermError(ctx context.Context, err error) string {
	switch {
	// After a deadline the client reports later calls as ErrRPC, so the
	// context decides first.
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, itermapi.ErrUnavailable):
		return "unavailable"
	case errors.Is(err, itermapi.ErrAuth):
		return "auth-denied"
	default:
		return "rpc-error"
	}
}

// openITermTab opens rawURL in an iTerm2 browser tab beside Argus's tab,
// replacing the previous board tabs. It reports whether the tab opened; on
// false the caller continues with the default-browser flow. The URL only
// travels inside the CreateTab profile property.
func openITermTab(rawURL string) bool {
	own := ""
	if v, ok := lookupEnv("ITERM_SESSION_ID"); ok {
		own = itermSessionUUID(v)
	}
	if own == "" {
		logITermFallback("not-iterm")
		return false
	}

	// The budget starts once this attempt holds the lock, so a launch
	// queued behind another still gets its full budget. The plugin check
	// (which may run osascript) shares it with the iTerm2 calls.
	launchMu.Lock()
	defer launchMu.Unlock()
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), itermBudget)
	defer cancel()
	if class := checkBrowserPlugin(ctx); class != "" {
		logITermFallback(class)
		return false
	}
	client, err := dialITerm(ctx)
	if err != nil {
		logITermFallback(classifyITermError(ctx, err))
		return false
	}
	defer func() { _ = client.Close() }()

	replaced, class := replaceBoardTab(ctx, client, own, rawURL)
	if class != "" {
		logITermFallback(class)
		return false
	}
	uxlog.Log("[decide] iterm opened replaced=%t elapsed=%dms", replaced, time.Since(start).Milliseconds())
	return true
}

type sessionLoc struct {
	window string
	tab    int
}

// replaceBoardTab runs the D2 flow. A non-empty class means nothing was
// created and the caller should fall back; failures after the tab exists
// are logged and swallowed so no second board opens in the browser.
func replaceBoardTab(ctx context.Context, client itermapi.Client, own, rawURL string) (replaced bool, class string) {
	windows, err := client.ListSessions(ctx)
	if err != nil {
		return false, classifyITermError(ctx, err)
	}
	locs := map[string]sessionLoc{}
	var argusWindow itermapi.Window
	for _, w := range windows {
		for i, t := range w.Tabs {
			for _, s := range t.SessionIDs {
				locs[s] = sessionLoc{window: w.ID, tab: i}
				if s == own {
					argusWindow = w
				}
			}
		}
	}
	argus, ok := locs[own]
	if !ok {
		return false, "no-own-session"
	}

	stale, err := findBoardSessions(ctx, client, locs, argusWindow, own)
	if err != nil {
		return false, classifyITermError(ctx, err)
	}

	// Take the first stale board's place in Argus's window (outside Argus's
	// own tab); otherwise go right after Argus.
	index := argus.tab + 1
	for _, s := range stale {
		if loc := locs[s]; loc.window == argus.window && loc.tab != argus.tab {
			index = loc.tab
			break
		}
	}

	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < itermCreateReserve {
		return false, "timeout"
	}
	// Once sent, CreateTab and every step after it run on their own
	// context: the budget context may expire mid-create, and abandoning a
	// create iTerm2 performs would open the board twice. The websocket only
	// watches a context during the call that uses it, so the expired budget
	// context does not close the connection.
	createCtx, cancel := context.WithTimeout(context.Background(), itermCreateTimeout)
	defer cancel()
	props := map[string]any{profilePropCommand: browserCommand, "Initial URL": rawURL}
	created, err := client.CreateTab(createCtx, argus.window, index, props)
	if err != nil {
		return false, classifyITermError(createCtx, err)
	}
	rememberBoard(created)

	if err := client.SetVariable(createCtx, created, boardVariable, "1"); err != nil {
		uxlog.Log("[decide] iterm tag failed class=%s", classifyITermError(createCtx, err))
	}
	if len(stale) > 0 {
		if err := client.CloseSessions(createCtx, true, stale...); err != nil {
			uxlog.Log("[decide] iterm close old tab failed class=%s", classifyITermError(createCtx, err))
		}
	}
	if err := client.Activate(createCtx, created); err != nil {
		uxlog.Log("[decide] iterm activate failed class=%s", classifyITermError(createCtx, err))
	}
	return len(stale) > 0, ""
}

// findBoardSessions returns every board session to replace, in discovery
// order: the session remembered by this process (wherever it is), then each
// session in Argus's window tagged by an Argus run. Argus's own session is
// never one. A candidate counts only if iTerm2 reports it as a browser
// session; the tag alone is spoofable by any terminal program.
func findBoardSessions(ctx context.Context, client itermapi.Client, locs map[string]sessionLoc, w itermapi.Window, own string) ([]string, error) {
	var boards []string
	checked := map[string]bool{own: true}
	consider := func(s string) error {
		checked[s] = true
		props, err := client.GetProfileProperty(ctx, s, profilePropCommand)
		if err != nil {
			return err
		}
		if !isBrowserProfile(props) {
			uxlog.Log("[decide] iterm skipped non-browser board candidate")
			return nil
		}
		boards = append(boards, s)
		return nil
	}

	if rem := rememberedBoard(); rem != "" && !checked[rem] {
		if _, ok := locs[rem]; ok {
			if err := consider(rem); err != nil {
				return nil, err
			}
		}
	}
	for _, t := range w.Tabs {
		for _, s := range t.SessionIDs {
			if checked[s] {
				continue
			}
			v, err := client.GetVariable(ctx, s, boardVariable)
			if err != nil {
				return nil, err
			}
			if v != "1" {
				continue
			}
			if err := consider(s); err != nil {
				return nil, err
			}
		}
	}
	return boards, nil
}

// isBrowserProfile reports whether the raw JSON profile properties mark an
// iTerm2 browser session ("Custom Command" is the JSON string "Browser").
func isBrowserProfile(props map[string]string) bool {
	raw, ok := props[profilePropCommand]
	if !ok {
		return false
	}
	var v string
	return json.Unmarshal([]byte(raw), &v) == nil && v == browserCommand
}
