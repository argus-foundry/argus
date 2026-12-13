package decidelaunch

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/argus-foundry/argus/internal/itermapi"
	"github.com/argus-foundry/argus/internal/uxlog"
)

const (
	// browserPluginPath is where iTerm2 documents installing its Browser
	// Plugin; a plugin elsewhere is not detected (the browser path still works).
	browserPluginPath = "/Applications/iTermBrowserPlugin.app"
	// boardVariable tags the board session so a later Argus run can find it.
	boardVariable = "user.argusBoard"
)

// Seams, replaced in tests (TestMain disarms them for the whole package).
var (
	lookupEnv   = os.LookupEnv
	statPath    = os.Stat
	dialITerm   = itermapi.Dial
	itermBudget = 1500 * time.Millisecond
)

// Process-local state: the board session opened by this process, and the
// fallback classes already logged.
var (
	boardMu       sync.Mutex
	boardSession  string
	loggedClasses sync.Map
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
// replacing the previous board tab. It reports whether the tab opened; on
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
	if _, err := statPath(browserPluginPath); err != nil {
		logITermFallback("no-plugin")
		return false
	}

	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), itermBudget)
	defer cancel()
	client, err := dialITerm(ctx)
	if err != nil {
		logITermFallback(classifyITermError(ctx, err))
		return false
	}
	defer func() { _ = client.Close() }()

	replaced, class, err := replaceBoardTab(ctx, client, own, rawURL)
	if err != nil {
		class = classifyITermError(ctx, err)
	}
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

// replaceBoardTab runs the D2 flow. A non-empty class or a non-nil error
// means nothing was created and the caller should fall back; failures after
// the tab exists are logged and swallowed so no second tab opens.
func replaceBoardTab(ctx context.Context, client itermapi.Client, own, rawURL string) (replaced bool, class string, err error) {
	windows, err := client.ListSessions(ctx)
	if err != nil {
		return false, "", err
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
		return false, "no-own-session", nil
	}

	old := rememberedBoard()
	if _, ok := locs[old]; !ok || old == own {
		old, err = findTaggedBoard(ctx, client, argusWindow, argus.tab)
		if err != nil {
			return false, "", err
		}
	}

	index := argus.tab + 1
	if loc, ok := locs[old]; ok && old != "" && loc.window == argus.window && loc.tab != argus.tab {
		index = loc.tab
	}
	props := map[string]any{"Custom Command": "Browser", "Initial URL": rawURL}
	created, err := client.CreateTab(ctx, argus.window, index, props)
	if err != nil {
		return false, "", err
	}
	rememberBoard(created)

	if err := client.SetVariable(ctx, created, boardVariable, "1"); err != nil {
		uxlog.Log("[decide] iterm tag failed class=%s", classifyITermError(ctx, err))
	}
	if old != "" {
		if err := client.CloseSessions(ctx, true, old); err != nil {
			uxlog.Log("[decide] iterm close old tab failed class=%s", classifyITermError(ctx, err))
		}
	}
	if err := client.Activate(ctx, created); err != nil {
		uxlog.Log("[decide] iterm activate failed class=%s", classifyITermError(ctx, err))
	}
	return old != "", "", nil
}

// findTaggedBoard returns the first session in Argus's window, outside
// Argus's own tab, tagged by an earlier Argus run, or "" when none is.
func findTaggedBoard(ctx context.Context, client itermapi.Client, w itermapi.Window, argusTab int) (string, error) {
	for i, t := range w.Tabs {
		if i == argusTab {
			continue
		}
		for _, s := range t.SessionIDs {
			v, err := client.GetVariable(ctx, s, boardVariable)
			if err != nil {
				return "", err
			}
			if v == "1" {
				return s, nil
			}
		}
	}
	return "", nil
}
