package daemon

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"log/slog"
	"net"
	"net/rpc"
	"net/rpc/jsonrpc"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/api"
	"github.com/argus-foundry/argus/internal/backendtier"
	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/buildid"
	"github.com/argus-foundry/argus/internal/clipboard"
	"github.com/argus-foundry/argus/internal/codexcost"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/events"
	"github.com/argus-foundry/argus/internal/gitutil"
	"github.com/argus-foundry/argus/internal/hera"
	"github.com/argus-foundry/argus/internal/heragater"
	"github.com/argus-foundry/argus/internal/inject"
	injectcodex "github.com/argus-foundry/argus/internal/inject/codex"
	"github.com/argus-foundry/argus/internal/kb"
	"github.com/argus-foundry/argus/internal/lastexchange"
	"github.com/argus-foundry/argus/internal/mcp"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/notify"
	"github.com/argus-foundry/argus/internal/push"
	"github.com/argus-foundry/argus/internal/sandboxprop"
	"github.com/argus-foundry/argus/internal/scheduler"
	"github.com/argus-foundry/argus/internal/usagebudget"

	// Blank-imported for its init() side effect: registers the "things3"
	// factory with internal/todo so cfg.Todo.Backend = "things3" resolves.
	_ "github.com/argus-foundry/argus/internal/todo/things3"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/argus-foundry/argus/internal/voice"
)

// prPollInterval is the cadence at which the daemon refreshes cached PR review
// state for every eligible task. Kept well above per-tick gh cost so a large
// task set stays under GitHub's authenticated rate limit (design.md).
const prPollInterval = 60 * time.Second

// prDefaultAliasCap is the default per-query alias cap (Decision 5, design.md).
// A repo group larger than this is split into sequential chunks so each query
// stays in the cheapest GraphQL complexity tier (ceil(nodeCount/100), min 1).
const prDefaultAliasCap = 100

// prPollDisableFlag is the basename of a sentinel file under the data dir. When
// it exists, the PR-status poller skips every cycle (issues zero gh queries) — an
// instant, no-restart kill-switch for the GitHub API budget. Drop the file to
// pause, remove it to resume; toggling never requires a daemon bounce.
const prPollDisableFlag = "pr-poller.disabled"

// usageBudgetProbeInterval is the usage poll cadence. 5 min keeps routing
// readings close to reality; a spawn additionally forces a fresh read
// (freshenUsage) so a burst never routes on a stale snapshot.
const usageBudgetProbeInterval = 5 * time.Minute

const (
	// usageFreshenMinGap debounces fresh-before-spawn probes: a burst of spawns
	// shares one probe round instead of running one each.
	usageFreshenMinGap = 30 * time.Second
)

// usageFreshenTimeout bounds the wait a spawn pays for a fresh read. It is a
// hard cap: freshenUsage stops waiting even when a probe ignores its context
// (usagebudget serializes probes on a mutex, so a fresh read can queue behind
// an in-flight poll probe of up to 45s per account). A var so tests shorten it.
var usageFreshenTimeout = 5 * time.Second

// heraReclaimSweepInterval is the cadence of the periodic hera-reclaim sweep
// (runHeraReclaimSweeper) — the sibling of the once-per-boot sweep already run
// inside ReconcileOnStartup. This is background cleanup finishing interrupted
// cascade-nuke teardown (worktree/branch removal, row pruning), not a
// user-facing responsiveness path, so it errs toward the long end of the
// existing pollers' order of magnitude (prPollInterval's 60s tick vs.
// usageBudgetProbeInterval's 5m) rather than the short end.
const heraReclaimSweepInterval = 30 * time.Minute

// codexCostSweepInterval is the cadence of the Codex rollout cost sweeper
// (add-codex-cost-accrual). Each sweep reads only bytes appended since the
// last one, so a short tick keeps Codex roles' displayed cost near-live.
var codexCostSweepInterval = time.Minute

// codexCostSweepFn returns the per-tick sweep for one daemon run. It builds
// ONE Sweeper reused across ticks, because a Sweeper's first pass is the
// one-time 30-day backfill. Nil under `go test` (like
// injectGlobalBackendConfig) so ephemeral test daemons never read the
// developer's real ~/.codex or install ~/.argus/rates.toml; tests that drive
// the loop swap in their own.
var codexCostSweepFn = func() func(*Daemon) func() {
	if strings.HasSuffix(os.Args[0], ".test") {
		return nil
	}
	return func(d *Daemon) func() {
		s := codexcost.New(d.db)
		return func() { s.Sweep() }
	}
}()

// DefaultSocketPath returns the default Unix socket path.
func DefaultSocketPath() string {
	return filepath.Join(db.DataDir(), "daemon.sock")
}

// DefaultPIDPath returns the default PID file path.
func DefaultPIDPath() string {
	return filepath.Join(db.DataDir(), "daemon.pid")
}

// ExitInfo holds the exit state of a finished session, cached briefly
// so clients can query it after the stream closes.
type ExitInfo struct {
	PID                 int
	Err                 string
	Stopped             bool
	LastOutput          []byte
	StreamLost          bool // true when stream disconnected but process exit not confirmed
	PendingRestart      bool // true when a kick-restart is queued (TUI must skip status flip)
	RestartSuccessorPID int  // exact successor once the owner publishes a managed restart
}

// CleanExit is the authoritative predicate for a normal process exit.
// Ordinary confirmed exits are recoverable unless they are clean. A deliberate
// Hera reclaim records its separate terminal intent before stopping.
//
// The daemon and standalone TUI use this predicate for the sessions they own.
// The rule is timing-independent: a missing
// binary / crash arrives as a non-empty Err, so we never need a wall-clock
// heuristic to tell "did real work happen" in the common case.
func (e ExitInfo) CleanExit() bool {
	return !e.Stopped && e.Err == "" && !e.StreamLost
}

// NoEvidenceOfExit reports whether e is the all-zero value: no PID, no error, not
// stopped, not stream-lost, no pending restart and no captured output. A real
// exit carries at least the PTY's final ring tail (every agent TUI emits
// bytes), so this shape is what an OLD server answers for "nothing recorded"
// (never exited, expired or already consumed) and must not be read as a clean
// exit. Clients treat it as StreamLost. Known trade-off: a custom backend that
// exits 0 having printed nothing at all lands in_review via the tick
// reconciler instead of complete — recoverable, and the safe direction.
func (e ExitInfo) NoEvidenceOfExit() bool {
	return e.PID == 0 && e.Err == "" && !e.Stopped && !e.StreamLost && !e.PendingRestart &&
		e.RestartSuccessorPID == 0 && len(e.LastOutput) == 0
}

// Daemon manages agent sessions and exposes them over a Unix socket.
//
// The session-serving substrate (runner, stream-conn registry, exit-info cache,
// and the session-scoped RPC + stream handler) lives in the embedded
// *sessionCore, mounted here today and by the session-supervisor in P1 (see
// context/plans/session-supervisor.md). Promotion keeps every existing
// `d.runner`/`d.mu`/`d.streams`/`d.exitInfos`/`d.registerStream` call site and
// the session RPC methods byte-identical. `d.mu` (the core's mutex) guards the
// core's maps AND the daemon-local mcpPort/apiPort/listener fields below — one
// mutex, exactly as before the extraction.
type Daemon struct {
	board board.Store
	*sessionCore
	db       *db.DB
	listener net.Listener
	done     chan struct{}
	exitCtx  context.Context
	endExits context.CancelFunc

	// devStackScan / devStackStop override the dev-stack sweeper's process scan
	// and stop (nil = the real agent functions). Test seams, set before Serve.
	devStackScan       func() ([]agent.DevStackProc, error)
	devStackStop       func(worktree string, o agent.StopOptions)
	devStackReapEvery  time.Duration  // test override; zero uses the production interval
	shutdownOnce       sync.Once      // closes done exactly once across concurrent Shutdown callers
	ready              chan struct{}  // closed when Serve has set listener (or failed)
	sockPath           string         // set by Serve, used by cleanup
	pidPath            string         // set by Serve, used by cleanup
	lockFile           *os.File       // singleton flock held for the daemon's lifetime
	mcpPort            int            // actual MCP HTTP port in use (set after listen)
	apiPort            int            // actual REST API HTTP port in use (set after listen)
	mcpServer          *mcp.Server    // set when KB is enabled, shut down in cleanup
	kbIndexer          *kb.Indexer    // set when KB is enabled, stopped in cleanup
	apiServer          *api.Server    // set when API is enabled, shut down in cleanup
	boardDataDir       string         // wired by the daemon entry point before Serve
	boardHost          *boardHost     // owned by Serve and drained in cleanup
	voiceHook          *voice.Webhook // optional loopback notify-back; stopped in cleanup
	voiceWatchDone     chan struct{}  // detector when the API server is absent
	boardNoticeDone    chan struct{}
	boardDrainDone     chan struct{}
	runtimeSource      api.RuntimeSource // wired by main before Serve; backs /api/runtime
	restoreBridgeUsage func()
	scheduler          *scheduler.Scheduler // recurring scheduled-task firer; always started
	heraGater          *heragater.Watcher   // hera plan-DAG gater; started when hera enabled
	// heraRecycleWatcher drives the self-service recycle_coord path
	// (add-coordinator-context-management D5): started when hera enabled,
	// polls for coordinators with a pending recycle request and restarts
	// each once its session goes idle.
	heraRecycleWatcher *hera.RecycleWatcher
	// heraReapNudger tells coordinators which roles became archivable
	// (add-coord-reap-triggers); started when hera enabled, poked by the PR
	// poller and the MCP hera_status(done)/hera_accept paths. Nil-safe Poke.
	heraReapNudger *hera.ReapNudger
	// heraReapPoke is heraReapNudger.Poke (a seam so poller tests can count
	// pokes); nil when hera is disabled.
	heraReapPoke func()
	graduation   *graduationWatcher

	// taskRecycler is the one task_recycle runner (nil until MCP wiring); the
	// resident manager consults it so its restart never races a recycle.
	taskRecycler *taskRecycleRunner

	residentOnce sync.Once
	resident     *residentManager // add-resident-agent; built lazily by residentMgr
	clipboard    *clipboard.Store // agent-staged clipboard, in-memory

	// Boot identity — recorded once at New() so the TUI can detect when the
	// on-disk binary has been rebuilt since the daemon started. binaryHash is
	// the primary staleness signal (see isDaemonStale); binaryMtime is kept
	// for the pre-BinaryHash fallback.
	binaryPath  string
	binaryMtime time.Time
	binaryHash  string
	vcs         buildid.VCS // daemon's own commit SHA + dirty flag; display-only (blank outside a git tree)
	bootedAt    time.Time

	// prFetch is the legacy single-branch fetch seam, retained as a fallback /
	// for any non-poller caller. The batched poller no longer calls it (it uses
	// prBatchFetch instead); see the batch seams below. Defaults to
	// gitutil.FetchPRState; tests swap it for a fake.
	prFetch func(ctx context.Context, worktreeDir, branch string) (model.PRState, string, error)

	// prBatchFetch resolves PR state for every branch in a repo group with a
	// single aliased GraphQL query. branches maps branch name → alias id; the
	// returned map is keyed by branch name. The int return is the GraphQL
	// complexity cost GitHub billed the query (logged per repo for observability
	// — Decision 4, design.md). Defaults to gitutil.FetchPRStatesBatch; tests
	// swap it for a fake so the poller never spawns a real gh process. A non-nil
	// error means keep-stale for the whole group (Decision 4).
	prBatchFetch func(ctx context.Context, repo string, branches map[string]string) (map[string]gitutil.PRResult, int, error)
	// prURLFetch resolves one manually linked PR by url; tests swap it.
	prURLFetch func(ctx context.Context, url string) (gitutil.PRResult, error)
	// prEvidenceFetch resolves exact PR identities for linked board work.
	prEvidenceFetch func(context.Context, []string) (map[string]gitutil.PREvidence, error)

	// prResolveRepo resolves a worktree's default GitHub repo ("owner/name") the
	// way gh would target it — the fallback when a task has no cached pr/url to
	// parse a repo from (Decision 2, design.md). Defaults to
	// gitutil.ResolveDefaultRepo; tests swap it. Runs off the UI thread (the
	// poller goroutine), consistent with all other git ops.
	prResolveRepo func(ctx context.Context, worktree string) (string, bool)

	// prAliasCap is the per-query alias cap that triggers chunking of an
	// oversized repo group (Decision 5). Defaults to prDefaultAliasCap; tests
	// set it small to force chunking without thousands of tasks.
	prAliasCap int

	// prDisableFlagPath is the absolute path to the poller kill-switch sentinel
	// (prPollDisableFlag under the data dir). When the file exists, every poll
	// cycle is skipped before any gh query. Defaults to the real data-dir path;
	// tests point it at a temp file. Empty disables the check entirely.
	prDisableFlagPath string

	// pollCycle counts PR-poll cycles since boot (incremented once per tick in
	// runPRPoller). It is the phase input to the dormancy-tiered cadence: a task
	// on stride N is queried on the cycles where (pollCycle + hash(id)) % N == 0,
	// spreading each tier's tasks across the stride window instead of bunching
	// them onto one cycle. Reset to 0 on restart (the schedule simply re-phases).
	pollCycle uint64

	// Track the one immediate attempt without writing retry state to storage.
	prTerminalVerificationAttempted map[string]bool

	// notifier is the reliable pane-delivery service. Created in Serve once
	// the runner and focus tracker are ready. Nil until Serve runs.
	notifier *notify.Notifier

	// focusTracker tracks which task pane a human is currently focused on.
	// Shared between the daemon (notifier gate), the API server (REST wiring),
	// and the TUI (focus signals). Created in Serve.
	focusTracker *notify.FocusTracker

	// supClient is non-nil iff the daemon is in supervisor mode (cfg.Supervisor
	// .Enabled): it is the supervisor-client mounted as d.runner. Its presence
	// flips two behaviors — exit handling is driven by its OnSessionExit relay
	// (wired in UseSupervisorRunner) rather than the in-process runner's onFinish,
	// and cleanup detaches it (Close) instead of StopAll-ing, so the supervisor's
	// agents survive the daemon bounce. nil ⇒ in-process mode (byte-identical to
	// pre-P2). Set once before Serve via UseSupervisorRunner.
	supClient SupervisorClient

	// usageBudgetProbe is the external /usage probe seam. Defaults to
	// usagebudget.Probe; tests swap it so daemon startup never shells out.
	usageBudgetProbe func(context.Context) error

	// freshenMu/lastFreshen serialize and debounce freshenUsage.
	freshenMu   sync.Mutex
	lastFreshen time.Time

	// codexProbe is the external Codex rollout/PTY probe seam (add-tiered
	// -backend-routing). Defaults to backendtier.Probe; tests swap it so
	// daemon startup never shells out or reads ~/.codex.
	codexProbe func(context.Context) error

	// usageProbeEvery is the Claude/Codex usage poll cadence; New sets
	// usageBudgetProbeInterval. A field so tests can tick fast.
	usageProbeEvery   time.Duration
	launchTelemetryMu sync.Mutex
}

// SupervisorClient is the daemon's view of a live session-supervisor connection:
// the full agent.SessionRunner surface (so it can BE d.runner), plus the exit
// relay + handshake + lifecycle hooks the daemon needs. The concrete impl is
// internal/daemon/client.Client — which imports THIS package, so the daemon must
// not import it back; it depends only on this interface, and cmd/argus injects
// the concrete value via UseSupervisorRunner.
type SupervisorClient interface {
	agent.SessionRunner
	// OnSessionExit registers the callback fired (with relayed ExitInfo, incl.
	// the GetExitInfo-failure ⇒ StreamLost backstop) when a supervisor session's
	// stream EOFs. The daemon wires it to handleSessionExit.
	OnSessionExit(func(taskID string, info ExitInfo))
	// Hello performs the protocol-version handshake with the supervisor.
	Hello() (HelloResp, error)
	// Close detaches the client (and its stream goroutines) WITHOUT stopping the
	// supervisor or its agents.
	Close() error
}

// UseSupervisorRunner switches the daemon into supervisor mode: it mounts the
// supervisor-client as d.runner — replacing the dormant in-process runner New
// created — and wires the client's exit relay to handleSessionExit so the #707
// status flip still runs against the daemon's DB. Call BEFORE Serve so every
// consumer (sessionCore RPC, scheduler, MCP, API server, notifier)
// captures the client. The in-process runner created in New is left unused; its
// onFinish never fires because it never starts a session.
func (d *Daemon) UseSupervisorRunner(c SupervisorClient) {
	if capable, ok := c.(interface{ SetLaunchRefresh(func()) }); ok {
		capable.SetLaunchRefresh(d.freshenUsage)
	}
	if guarded, ok := c.(interface {
		SetResidentWorkerIdentity(agent.ResidentWorkerIdentity)
	}); ok {
		guarded.SetResidentWorkerIdentity(d.db.IsResidentWorker)
	}
	d.runner = c
	d.supClient = c
	// Prefer the owned form: the client drops the exiting session from its map
	// before firing, so the handle must be handed over to stamp the exit-info
	// cache with the producing session. Clients without it relay unowned.
	if oc, ok := c.(interface {
		OnSessionExitOwned(func(string, ExitInfo, agent.SessionHandle))
	}); ok {
		oc.OnSessionExitOwned(d.handleSessionExitOwned)
		return
	}
	c.OnSessionExit(d.handleSessionExit)
}

// SetRuntimeSource wires the /api/runtime identity source. Must be called before
// Serve. It lives outside the daemon package's imports because the skew policy
// itself imports daemon.
func (d *Daemon) SetRuntimeSource(src api.RuntimeSource) { d.runtimeSource = src }

// BootInfo returns this daemon's own boot identity, the same data the BootInfo RPC serves.
func (d *Daemon) BootInfo() (BootInfoResp, error) {
	var resp BootInfoResp
	err := (&RPCService{daemon: d}).BootInfo(&Empty{}, &resp)
	return resp, err
}

// New creates a new Daemon.
func New(database *db.DB) *Daemon {
	exitCtx, endExits := context.WithCancel(context.Background()) //nolint:gosec // G118: Shutdown calls endExits
	d := &Daemon{
		db:        database,
		board:     board.Unavailable(database, board.ErrBoardUnavailable),
		done:      make(chan struct{}),
		exitCtx:   exitCtx,
		endExits:  endExits,
		ready:     make(chan struct{}),
		bootedAt:  time.Now(),
		clipboard: clipboard.New(),
		prFetch:   gitutil.FetchPRState,

		prBatchFetch:      gitutil.FetchPRStatesBatch,
		prURLFetch:        gitutil.FetchPRByURL,
		prEvidenceFetch:   gitutil.FetchPREvidence,
		prResolveRepo:     gitutil.ResolveDefaultRepo,
		prAliasCap:        prDefaultAliasCap,
		prDisableFlagPath: filepath.Join(db.DataDir(), prPollDisableFlag),
		usageBudgetProbe:  func(ctx context.Context) error { return usagebudget.ProbeConfiguredAccounts(ctx, database.Config()) },
		codexProbe:        backendtier.Probe,
		usageProbeEvery:   usageBudgetProbeInterval,
	}
	agent.SetRemoteBranchKeeper(database.HandoffHoldsBranch)

	// Capture the binary path, hash, and mtime at startup. The on-disk binary
	// may be rebuilt while the daemon keeps running with the old in-memory
	// image — the TUI compares its current binary's content hash against this
	// snapshot (mtime is the pre-BinaryHash fallback).
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		d.binaryPath = exe
		if st, err := os.Stat(exe); err == nil {
			d.binaryMtime = st.ModTime()
		}
		if h, err := BinaryHashFile(exe); err == nil {
			d.binaryHash = h
		}
	}
	d.vcs = buildid.Current()

	// Create the in-process runner with an onFinish callback that builds the
	// ExitInfo and hands it to handleSessionExit (the shared DB-side exit sink).
	// The closure reads promoted core fields and d.runner; it only fires after a
	// session exits (post-Serve), by which time d.sessionCore is set below.
	//
	// In supervisor mode this runner is replaced (UseSupervisorRunner) before any
	// session starts, so this onFinish never fires there — the supervisor-client's
	// OnSessionExit relay calls handleSessionExit instead (with StreamLost set on
	// a failed relay). Both sources funnel through the one sink.
	runner := agent.NewRunner(func(taskID string, err error, stopped bool, lastOutput []byte) {
		var errStr string
		if err != nil {
			errStr = err.Error()
		}
		// Snapshot HasPendingRestart once and stamp it onto ExitInfo so the
		// TUI can read it from the exit notification without an extra RPC
		// from the tview main goroutine (the gotcha at daemon-rpc.md:9).
		// The exiting session is still in the runner's map here; stamp it as the
		// ExitInfo's owner so stream attaches can tell a stale entry by identity.
		owner := d.runner.Get(taskID)
		d.handleSessionExitOwned(taskID, ExitInfo{
			PID:            d.finishedPID(taskID, owner),
			Err:            errStr,
			Stopped:        stopped,
			LastOutput:     lastOutput,
			PendingRestart: d.runner.HasPendingRestart(taskID),
		}, owner)
	}, database.IsResidentWorker)

	// Mount the session-serving substrate. The daemon owns the runner (and thus
	// the onFinish wiring above); the core owns the stream registry, exit cache,
	// and the session RPC + stream handler, all promoted onto *Daemon.
	d.sessionCore = newSessionCore(runner, d.db.Config, d.done)
	d.keepFinalizingInList = true
	runner.SetLaunchRouter(agent.NewLaunchRouter(database))
	runner.SetLaunchRefresh(d.freshenUsage)
	runner.OnRestartStarted(func(taskID string, outgoingPID, successorPID int) {
		d.linkRestart(taskID, outgoingPID, successorPID)
	})

	return d
}

// handleSessionExit is the single DB-side sink for a finished session. It caches
// ExitInfo (for GetExitInfo), flips task status (#707), recaptures the backend
// session ID, closes TUI stream clients, clears the staged clipboard, and emits
// the lifecycle event. Two callers funnel through it:
//
//   - supervisor OFF: the in-process runner's onFinish builds ExitInfo from the
//     real Cmd.Wait result (StreamLost always false) and calls this directly.
//   - supervisor ON: the supervisor-client's OnSessionExit relay delivers the
//     ExitInfo it fetched from the supervisor via GetExitInfo — including the
//     GetExitInfo-RPC-failure ⇒ StreamLost backstop, which now guards the
//     supervisor→daemon boundary exactly as it has always guarded daemon→TUI.
//
// StreamLost short-circuits the status flip + recapture: a lost relay means the
// process MAY still be alive on the supervisor, so flipping to Complete/InReview
// would be wrong (#707 — "Complete only on an observed clean exit"). The
// StreamLost ExitInfo is still cached so the daemon's own TUI clients read it via
// GetExitInfo (a zero ExitInfo would CleanExit()=true → wrong Complete) and so
// their stream conns are closed.
func (d *Daemon) handleSessionExit(taskID string, ei ExitInfo) {
	d.handleSessionExitOwned(taskID, ei, nil)
}

// handleSessionExitOwned applies effects only to the process that exited.
func (d *Daemon) handleSessionExitOwned(taskID string, ei ExitInfo, owner agent.SessionHandle) {
	slog.Info("session exited", "task", taskID, "pid", ei.PID, "stopped", ei.Stopped, "err", ei.Err, "streamLost", ei.StreamLost, "pending", ei.PendingRestart, "lastOutputBytes", len(ei.LastOutput))

	if ei.PendingRestart && ei.RestartSuccessorPID > 0 && d.linkRestart(taskID, ei.PID, ei.RestartSuccessorPID) {
		// This updates an exit already relayed.
		return
	}

	if !ei.StreamLost && !ei.PendingRestart {
		// Coordinated resume can run as soon as the supervisor retires the
		// old PTY. Its task lock covers start through the persisted launch.
		unlock, err := d.db.LockSessionMutation(d.exitCtx, taskID)
		if err != nil {
			slog.Warn("session exit: could not lock task", "task", taskID, "err", err)
			ei.StreamLost = true
		} else {
			defer unlock()
			if d.sessionExitAlreadyFinalized(taskID, ei.PID) {
				return
			}
			ei.StreamLost = !d.finalizeSessionExit(taskID, ei)
		}
	}
	d.publishSessionExit(taskID, ei, owner)
}

// publishSessionExit records a processed exit and delivers its lifecycle event.
func (d *Daemon) publishSessionExit(taskID string, ei ExitInfo, owner agent.SessionHandle) {
	pid := ei.PID
	if pid == 0 && owner != nil {
		pid = owner.PID()
		if ei.StreamLost {
			ei.PID = pid
		}
	}
	d.mu.Lock()
	latest := d.exitInfos[taskID]
	// An unconfirmed relay cannot replace a confirmed exit record for
	// another process, or be reported as that process's observed exit.
	if ei.PendingRestart && ei.RestartSuccessorPID > 0 && latest.info.PID == ei.RestartSuccessorPID {
		d.cacheExitLocked(taskID, ei, owner)
	} else if !ei.StreamLost || latest.info.PID == 0 || (latest.info.PID == pid && latest.info.StreamLost) {
		d.recordExitLocked(taskID, ei, owner)
	}
	conns := d.takeExitedStreamsLocked(taskID, pid)
	d.mu.Unlock()

	if ei.StreamLost {
		slog.Warn("session exit relay: stream lost — status unchanged, process may still be alive", "task", taskID, "clients", len(conns))
		for _, conn := range conns {
			conn.Close() //nolint:errcheck // best-effort EOF signal; conn is being discarded
		}
		return
	}

	// Signal stream EOF to all connected clients by closing their connections.
	slog.Info("session exited, closing stream clients", "task", taskID, "clients", len(conns))
	for _, conn := range conns {
		conn.Close() //nolint:errcheck // best-effort EOF signal; conn is being discarded
	}

	// Surface session lifecycle to plugins. Fired AFTER the DB transition so an
	// SSE subscriber waking on this event sees a coherent snapshot.
	events.Emit(model.EventTypeSessionExited, taskID, map[string]any{
		"pid":             ei.PID,
		"stopped":         ei.Stopped,
		"err":             ei.Err,
		"pending_restart": ei.PendingRestart,
	})
}

func (d *Daemon) sessionExitAlreadyFinalized(taskID string, pid int) bool {
	if pid <= 0 {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, entry := range d.recentExits[taskID] {
		if entry.info.PID == pid {
			return !entry.info.StreamLost && !entry.info.PendingRestart
		}
	}
	return false
}

// finalizeSessionExit is called with exclusive ownership of the task's
// lifecycle. Probe the supervisor directly: runner.Get may be a cached
// stream, while the supervisor already has (or retired) a replacement.
func (d *Daemon) finalizeSessionExit(taskID string, ei ExitInfo) bool {
	if owner, ok := d.supClient.(sessionProber); ok {
		if ei.PID == 0 {
			slog.Warn("session exit: supervisor did not identify the retiring process; restart Session Supervisor from System in Settings", "task", taskID)
			return false
		}
		info, err := owner.ProbeSession(taskID)
		if err != nil || info.Alive ||
			(info.PID != 0 && info.PID != ei.PID) ||
			(info.LastExitPID != 0 && info.LastExitPID != ei.PID) {
			slog.Info("session exit: current owner did not confirm retired process", "task", taskID, "pid", ei.PID,
				"owner_pid", info.PID, "last_exit_pid", info.LastExitPID, "err", err)
			return false
		}
	}

	armedPID, err := d.db.HeraReclaimStopPID(taskID)
	if err != nil && !errors.Is(err, db.ErrTaskNotFound) {
		slog.Warn("session exit: could not read reclaim intent", "task", taskID, "pid", ei.PID, "err", err)
		return false
	}
	reclaim := ei.PID > 0 && armedPID == ei.PID
	forceComplete := false
	if reclaim {
		task, err := d.db.Get(taskID)
		if err != nil {
			slog.Warn("session exit: could not load reclaim task", "task", taskID, "pid", ei.PID, "err", err)
			return false
		}
		forceComplete = task.Archived && !task.IsResident()
	}
	if !d.transitionTaskOnExit(taskID, ei.CleanExit() || forceComplete) {
		return false
	}
	// Clear only after the terminal transition commits. If we stop between
	// these writes, recovery sees the same PID and an already-terminal row.
	if reclaim {
		if err := d.db.ClearHeraReclaimStop(taskID, ei.PID); err != nil {
			slog.Warn("session exit: could not clear finalized reclaim intent", "task", taskID, "pid", ei.PID, "err", err)
			return false
		}
	}
	d.captureSessionIDPostExit(taskID)
	d.clipboard.Clear(taskID)
	return true
}

// Runner returns the underlying session runner. Typed as agent.SessionRunner
// since d.runner may be an in-process *agent.Runner (supervisor OFF) or a
// supervisor-client (supervisor ON).
func (d *Daemon) Runner() agent.SessionRunner {
	return d.runner
}

// captureSessionIDPostExit refreshes a task's session UUID from backend state.
// The recapture decision is delegated to agent.NeedsSessionRecapture:
// codex/pi capture once (while SessionID is empty), Claude refreshes on every
// exit (a /clear mints a new UUID under ~/.claude/projects), unknown backends
// never recapture. Connected clients leave this write to the daemon.
//
// No-op for unknown backends (dispatcher returns ("", nil)), for unchanged IDs
// (the common no-/clear Claude exit), and for tasks already deleted before the
// goroutine runs.
//
// NOTE on log lines: this logs without a backend-kind tag (e.g. "codex" /
// "pi"). The daemon's slog output already carries the structured task=<id>
// field, so a consumer can resolve the kind from the task row. The TUI's
// analog DOES include the tag because uxlog is a flat text channel and
// operators searching for "pi capture failed" need it inline. Keep this
// asymmetry intentional — don't mirror the TUI tag dance here.
func (d *Daemon) captureSessionIDPostExit(taskID string) {
	t, err := d.db.Get(taskID)
	if err != nil || t == nil || t.Worktree == "" {
		return
	}
	// Codex/Pi capture once (guard on empty SessionID); Claude refreshes on
	// every exit so a /clear-minted UUID supersedes the stale one. Unknown
	// backends never recapture.
	cfg := d.db.Config()
	if !agent.NeedsSessionRecapture(t, cfg) {
		return
	}
	sid, err := agent.CaptureSessionID(t, cfg)
	if err != nil {
		// Capture failure leaves the existing SessionID intact — never clobber.
		slog.Warn("daemon: session ID capture failed", "task", taskID, "err", err)
		return
	}
	if sid == "" || sid == t.SessionID {
		return // Unrecognized backend, or no change (common no-/clear exit).
	}
	written, uerr := d.db.RefreshSessionID(taskID, t.SessionID, sid)
	if uerr != nil {
		slog.Warn("daemon: session ID persist failed", "task", taskID, "err", uerr)
		return
	}
	if written {
		slog.Info("daemon: session ID captured", "task", taskID, "sid", sid)
	}
}

// transitionTaskOnExit flips an InProgress task to its terminal status when
// its session exits. Only a clean exit (ExitInfo.CleanExit — the process ended
// on its own with a zero exit code, e.g. the user typed Ctrl-D / `/exit`) lands
// the task in Complete; every other exit (explicit stop, crash, missing-binary
// launch failure, unconfirmed stream loss) lands in InReview so the user can
// resume rather than having a still-unfinished task silently marked done.
// No-op if the row has already moved on (e.g., the user changed status mid-exit).
func (d *Daemon) transitionTaskOnExit(taskID string, cleanExit bool) bool {
	// Hera worker finish policy (BUG-050, locked decision #4) — the EXIT-HOOK
	// BACKSTOP. The PRIMARY trigger is hera_status("done") in the MCP arm
	// (Claude workers finish their report and go idle rather than exiting); this
	// exit hook catches the cases where a worker session actually ends. Both go
	// through db.RollHeraWorkerToReview so they can't drift: a task holding a
	// live worker-kind binding NEVER self-completes — it lands in_review (even on
	// a clean exit) and is stamped meta:hera.ready_to_close for coordinator/human
	// close-out. Coordinators/freelance and non-hera tasks are NOT rolled here and
	// fall through to the unchanged #707 rule below.
	if flipped, err := d.db.RollHeraWorkerToReview(taskID); err != nil {
		// Soft-fail: a hera lookup error must not change the default behaviour.
		slog.Warn("session exit: hera worker roll failed (using default policy)", "task", taskID, "err", err)
	} else if flipped {
		slog.Info("session exit: hera worker rolled to in_review", "task", taskID)
		return true
	}

	// Non-worker (or worker no longer in_progress): unchanged #707 logic.
	t, err := d.db.Get(taskID)
	if err != nil {
		return errors.Is(err, db.ErrTaskNotFound)
	}
	if t == nil || t.Status != model.StatusInProgress {
		return true
	}
	if t.IsResident() {
		// The resident stays in_progress permanently; the ensure-running loop
		// (not a status flip) handles its exit.
		residentLog("[resident] session exit task=%s clean=%t (status unchanged)", taskID, cleanExit)
		return true
	}
	if cleanExit {
		t.SetStatus(model.StatusComplete)
	} else {
		t.SetStatus(model.StatusInReview)
	}
	if uerr := d.db.SetStatus(taskID, t.Status); uerr != nil {
		slog.Warn("session exit: status update failed", "task", taskID, "err", uerr)
		return false
	}
	slog.Info("session exit: status flipped", "task", taskID, "status", t.Status.String())
	return true
}

// heraSpawnWorker performs the transactional born-bound worker spawn (M4). It
// is injected into the MCP server via SetHeraService. The actual spawn semantics
// live in the shared agent.SpawnHeraWorker primitive (single source of truth,
// also called by the native Hera view's rail `w` key); this method is a thin
// adapter that translates the MCP payload to/from the shared types.
func (d *Daemon) heraSpawnWorker(in mcp.HeraSpawnInput) (*mcp.HeraSpawnResult, error) {
	res, err := agent.SpawnHeraWorker(d.db, d.runner, agent.HeraWorkerSpawnInput{
		Account:        in.Account,
		OrchestratorID: in.OrchestratorID,
		BaseName:       in.BaseName,
		// These three spawns are agent-driven (the TUI calls the agent package
		// itself), so the launch prompt is not the user's.
		TaskPrompt: lastexchange.MarkSystemTurn(in.TaskPrompt),
		RolePrompt: in.RolePrompt,
		Project:    in.Project,
		Branch:     in.Branch,
		Backend:    in.Backend,
		Model:      in.Model,
		Archetype:  in.Archetype,
	})
	if err != nil {
		return nil, err
	}
	return &mcp.HeraSpawnResult{Task: res.Task, Role: res.Role, Binding: res.Binding}, nil
}

// heraReviveRole performs the PULL-revive gating+action (add-hera-revive) for
// the hera_revive MCP tool, injected via SetHeraReviver. The gating sequence
// lives in the shared hera.ReviveRole primitive (mirrors RecycleCoord's
// architecture); this method just supplies the real daemon.HeraReviveRunner
// adapter over d.db + d.runner. See design.md D3 for why the TUI's Enter-key
// revive (internal/tui/heraactions.go) is NOT routed through this same call —
// it keeps its own inline implementation, sharing every underlying primitive
// (agent.BlockedOnPrompt, db.ReviveHeraWorkerToInProgress,
// SessionRunner.KickRerender/StartOrReattach) but not the top-level orchestration.
func (d *Daemon) heraReviveRole(in mcp.HeraReviveInput) (string, error) {
	rr := NewHeraReviveRunner(d.db, d.runner, d.cfgFn)
	outcome, err := reviveForInput(d.db, rr, in)
	if err != nil {
		return "", err
	}
	return string(outcome), nil
}

// heraGaterMaterialize is the gater's Materializer adapter (add-hera-plan-substrate):
// it binds + starts a pre-created planned role via the shared
// agent.MaterializeHeraWorker primitive. The gater resolves project / base_branch /
// the check-in-prefixed prompt; this adapter just plumbs them into the agent layer.
func (d *Daemon) heraGaterMaterialize(role *db.HeraRole, taskPrompt, project, branch, backend, model string) error {
	_, err := agent.MaterializeHeraWorker(d.db, d.runner, agent.HeraMaterializeInput{
		Role:       role,
		TaskPrompt: lastexchange.MarkSystemTurn(taskPrompt),
		Project:    project,
		Branch:     branch,
		Backend:    backend,
		Model:      model,
	})
	return err
}

// heraGaterMaterializeSubCoord is the gater's second Materializer adapter
// (add-hera-subcoord-nodes): it materializes a pre-created planned SUBCOORD node
// as a distinct coordinator agent via the shared agent.MaterializeHeraSubCoordinator
// primitive (one new task carrying both a parent-worker binding and a child-coord
// binding). Wired via Watcher.SetSubCoordMaterializer; the worker path stays on
// heraGaterMaterialize.
func (d *Daemon) heraGaterMaterializeSubCoord(role *db.HeraRole, taskPrompt, project, branch, backend, model string) error {
	_, err := agent.MaterializeHeraSubCoordinator(d.db, d.runner, agent.HeraMaterializeInput{
		Role:       role,
		TaskPrompt: lastexchange.MarkSystemTurn(taskPrompt),
		Project:    project,
		Branch:     branch,
		Backend:    backend,
		Model:      model,
	})
	return err
}

// pollPRStatesOnce runs a single PR-status refresh pass over every eligible
// task. Eligible = not archived AND has a non-empty Branch AND its cached PR
// state (task_meta namespace "pr", key "state") is not terminal (merged/closed).
// A terminal state never changes, so once observed the task is excluded from all
// future polls — this conserves the GitHub API budget that re-polling long-merged
// PRs would otherwise drain. The skip reads the persisted cache, so it survives a
// daemon restart.
//
// Flow (design.md Decisions 2/4/5): eligible → group → chunk → fetch → apply.
// Eligible tasks are grouped by resolved PR repo (cached pr/url first, then the
// worktree's default GitHub repo via d.prResolveRepo). Each repo group is split
// into chunks of at most d.prAliasCap branches and resolved with one batched
// GraphQL query per chunk (d.prBatchFetch) — collapsing per-cycle GitHub API
// cost from O(tasks) to ~O(repos).
//
// Keep-stale contract: a chunk fetch returning a non-nil error is transient —
// every cached value for that chunk's tasks is left untouched (no write). A
// successful fetch is authoritative and each branch's state+url is written into
// task_meta namespace "pr", INCLUDING writing "none" when the query found no PR.
//
// Count semantics: skipped/written/errored count TASKS, not branches or repos,
// so the cycle invariant eligible == written + errored + skipped always holds.
// Two tasks sharing a branch share one PR — the branch is queried once and the
// single result is written to BOTH tasks (each counted in written); neither is
// silently dropped. The per-repo `cost=` line reports the real GraphQL cost
// summed across that repo's chunks (Decision 4, design.md).
func (d *Daemon) pollPRStatesOnce(ctx context.Context) {
	// Kill-switch: an operator-dropped sentinel file pauses the poller without a
	// daemon bounce. Checked before any DB read or gh query so a paused poller
	// costs nothing against the GitHub API budget. Logged each cycle (not spammy
	// — only while explicitly paused) so daemon.log shows the pause is in effect.
	if d.prDisableFlagPath != "" {
		if _, statErr := os.Stat(d.prDisableFlagPath); statErr == nil {
			slog.Info("[pr] poll skipped: paused via kill-switch", "flag", d.prDisableFlagPath)
			return
		}
	}

	tasks, err := d.db.Tasks()
	if err != nil {
		uxlog.Log("[pr] poll: list tasks failed: %v", err)
		return
	}

	// Read the persisted PR-state cache once so the eligibility filter can skip
	// tasks whose PR has already reached a terminal state (merged/closed). The
	// cache lives in task_meta namespace "pr" (the same place this poller
	// writes), so a terminal-state skip survives a daemon restart — a bounce
	// does not re-poll the whole backlog. On a batch-read error, fall back to
	// polling everything eligible (fail-open) so a transient meta failure never
	// silently halts all polling.
	prMeta, err := d.db.ListMetaByNamespace("pr")
	if err != nil {
		uxlog.Log("[pr] poll: read cached pr states failed (polling all eligible): %v", err)
		prMeta = nil
	}

	// Collect eligible tasks up front so the logged count is exact. Two kinds of
	// task are dropped here and counted in `skipped` (everything eligible by base
	// criteria but not queried this cycle), preserving len(eligible) == written +
	// errored:
	//   1. Terminal cached state with verified merged/closed lifecycle.
	//      Unverified terminal entries get one immediate attempt before dormancy retries.
	//   2. Dormancy cadence — an eligible task not due this cycle. GitHub's
	//      GraphQL budget is cost-based (~1 unit per branch resolved), so querying
	//      every dormant PR-less branch every cycle drains it; we poll them on a
	//      stride instead (prPollCadenceStride). An open PR overrides the stride
	//      and is always polled.
	now := time.Now()
	manualPRs, merr := d.db.ManualPRs()
	if merr != nil {
		uxlog.Log("[pr] poll: read manual links failed: %v", merr)
	}
	// Archived tasks whose role was handed off (add-hera-handoff-archive) stay
	// poll-eligible until the PR merges or closes. A read failure only means
	// they are skipped this cycle (the safe direction: nothing is settled).
	handoffs, herr := d.db.OpenHandoffRecords()
	if herr != nil {
		uxlog.Log("[pr] poll: read open handoff records failed: %v", herr)
		handoffs = nil
	}
	// A handoff outlives its task row (task delete): watch it from the record.
	orphans := orphanedHandoffTasks(tasks, handoffs)
	tasks = append(tasks, orphans...)
	orphaned := make(map[string]bool, len(orphans))
	for _, t := range orphans {
		orphaned[t.ID] = true
	}
	eligible := make([]*model.Task, 0, len(tasks))
	terminalAtStart := make(map[string]bool, len(tasks))
	var skipped int
	for _, t := range tasks {
		if !prPollEligible(t) && !handedOffEligible(t, handoffs) {
			continue
		}
		if _, manual := manualPRs[t.ID]; manual {
			continue
		}
		// Parse the cached PR state once: it drives both the terminal skip and the
		// cadence floor (an open PR is always polled). A missing or unparseable
		// value is treated as PRNone (no known PR → dormancy-tiered).
		state := model.PRNone
		if raw := prMeta[t.ID]["state"]; raw != "" {
			if st, perr := model.ParsePRState(raw); perr == nil {
				state = st
			}
		}
		terminalAtStart[t.ID] = state.IsTerminal()
		lifecycle := model.ParsePRLifecycle(prMeta[t.ID]["lifecycle"])
		// A terminal result that is still unsettled means settling failed: retry.
		unsettled := handedOffEligible(t, handoffs) && state.IsTerminal()
		if !unsettled && !d.shouldPollPR(t, state, lifecycle, now) {
			skipped++
			continue
		}
		eligible = append(eligible, t)
	}
	if len(eligible) == 0 {
		if skipped > 0 {
			uxlog.Log("[pr] poll: eligible=0 skipped=%d", skipped)
		}
		return
	}

	// Build the grouping inputs. The alias id is a sanitized, GraphQL-safe
	// derivation of the task id (prAliasID) so the batched query never emits an
	// illegal alias; aliasToTask maps each alias back to its task for the write
	// pass. The branch is the GraphQL lookup key (headRefName); the cached
	// pr/url (when present) is authoritative for repo resolution, else the
	// worktree's default GitHub repo via d.prResolveRepo.
	aliasToTask := make(map[string]*model.Task, len(eligible))
	inputs := make([]gitutil.BranchRepoInput, 0, len(eligible))
	for _, t := range eligible {
		alias := prAliasID(t.ID)
		aliasToTask[alias] = t
		url := prMeta[t.ID]["url"]
		if url == "" && t.Archived {
			// Archive wipes task_meta and reclaim removes the worktree.
			url = handoffs[t.ID].PRURL
		}
		inputs = append(inputs, gitutil.BranchRepoInput{
			ID:        alias,
			Branch:    t.Branch,
			Worktree:  t.Worktree,
			CachedURL: url,
		})
	}

	groups := gitutil.GroupBranchesByRepo(ctx, inputs, d.prResolveRepo)

	var written, errored int
	aliasCap := d.prAliasCap
	if aliasCap < 1 {
		aliasCap = prDefaultAliasCap
	}

	for repo, branchToAliases := range groups {
		// Stable, deterministic chunk boundaries: order DISTINCT branches before
		// slicing so chunking (and any logs) are reproducible. Chunking is by
		// distinct branch — two tasks sharing a branch share the same PR, so the
		// branch is queried once and the result fans out to every alias for it.
		branches := make([]string, 0, len(branchToAliases))
		for branch := range branchToAliases {
			branches = append(branches, branch)
		}
		sort.Strings(branches)

		// repoCost accumulates the GraphQL cost across this repo's chunks so the
		// per-repo log line reports the real summed cost (Decision 4, design.md).
		var repoCost, repoBranches int

		for start := 0; start < len(branches); start += aliasCap {
			end := start + aliasCap
			if end > len(branches) {
				end = len(branches)
			}
			// chunk maps each distinct branch to ONE alias (the lookup key for the
			// query). Results fan back out to ALL aliases for that branch below.
			chunkBranches := branches[start:end]
			chunk := make(map[string]string, len(chunkBranches))
			for _, branch := range chunkBranches {
				chunk[branch] = branchToAliases[branch][0]
			}

			// chunkTaskCount is the number of TASKS this chunk covers (summed
			// across shared branches), so errored/written count tasks, not
			// branches — keeping eligible == written + errored + skipped.
			var chunkTaskCount int
			for _, branch := range chunkBranches {
				chunkTaskCount += len(branchToAliases[branch])
			}

			results, cost, ferr := d.prBatchFetch(ctx, repo, chunk)
			if ferr != nil {
				// Whole-chunk transient failure: keep every cached value in this
				// chunk stale (no write). This relies on FetchPRStatesBatch
				// surfacing GraphQL `errors` arrays as a non-nil error — the real
				// runner depends on `gh api graphql` exiting non-zero on them.
				errored += chunkTaskCount
				uxlog.Log("[pr] poll: repo=%s branches=%d fetch failed (keeping stale): %v", repo, len(chunk), ferr)
				continue
			}

			repoCost += cost
			repoBranches += len(chunk)

			for _, branch := range chunkBranches {
				res, ok := results[branch]
				if !ok {
					// Branch absent from a successful response — treat as no PR
					// (the batch fetcher maps empty nodes to PRNone, so this is
					// only reachable for a malformed partial response). Keep
					// stale rather than clobbering with a guessed value.
					uxlog.Log("[pr] poll: branch=%s missing from repo=%s response (keeping stale)", branch, repo)
					continue
				}
				// Fan the single PRResult out to every task sharing this branch:
				// they all point at the same PR, so each gets the same state+url.
				for _, alias := range branchToAliases[branch] {
					t := aliasToTask[alias]
					if t == nil {
						continue
					}
					if orphaned[t.ID] {
						// No row to cache PR state on.
						written++
						d.settleHandoffFromPR(t.ID, res)
						continue
					}
					// IfChanged, not SetMetaBatch: an unchanged result must commit
					// nothing, because every commit bumps data_version and forces
					// every TUI's Hera rail to rebuild (one commit per task per
					// minute before this). The merge notifications below key off
					// the fetched result, not off whether a write happened.
					lifecycle := res.Lifecycle()
					wrote, werr := d.db.SetAutoPRMetaIfChanged(t.ID, map[string]string{
						"state":     res.State.String(),
						"url":       res.URL,
						"lifecycle": string(lifecycle),
					})
					if errors.Is(werr, db.ErrPRLinkChanged) {
						uxlog.Log("[pr] poll: skip superseded association for %s", t.ID)
						continue
					}
					if werr != nil {
						uxlog.Log("[pr] poll: persist failed for %s: %v", t.ID, werr)
						continue
					}
					written++
					if wrote {
						events.Emit(model.EventTypeTaskPRChanged, t.ID, model.PRChangedPayload{
							URL: res.URL, State: res.State.String(), Lifecycle: lifecycle,
							Source: model.PRSourceAutomatic,
						})
						uxlog.Log("[pr] poll: %s changed state=%s lifecycle=%s", t.ID, res.State, lifecycle)
						// A PR-state change can make a hera role archivable
						// (merged, or open with CI settled); the watcher
						// re-checks after its debounce.
						if d.heraReapPoke != nil {
							d.heraReapPoke()
						}
					}
					if _, handedOff := handoffs[t.ID]; handedOff && t.Archived {
						// The board item from SettleHandoff replaces the merge notices:
						// the role is archived and cannot receive mail.
						d.settleHandoffFromPR(t.ID, res)
					} else if res.Merged && !terminalAtStart[t.ID] {
						d.notifyCoordinatorOfMergedPR(t, res.URL)
						d.notifyRoleOfMergedPR(t, res.URL)
					} else if res.Merged {
						uxlog.Log("[pr] poll: suppress historical merge notices for %s", t.ID)
					}
				}
			}
		}

		if repoBranches > 0 {
			uxlog.Log("[pr] poll: repo=%s branches=%d cost=%d", repo, repoBranches, repoCost)
		}
	}

	uxlog.Log("[pr] poll: eligible=%d skipped=%d written=%d errored=%d", len(eligible), skipped, written, errored)
}

// resolveHeraRoleAndCoordinator resolves a task's most recent Hera role (any
// binding, live or ended, via ListHeraBindingsByTask's most-recent-first
// order) and that role's orchestrator's coordinator, mirroring the
// coordinator-resolution pattern the plan-DAG gater already uses for its own
// hold/fan-in notices. Shared by both merge-triggered notifications below so
// neither can drift on how the role/coordinator pair is found. Returns
// ok=false when the task never held a Hera role at all (the common case,
// since most PR-tracked tasks are not Hera-bound) or no coordinator role
// resolves for that orchestrator.
func (d *Daemon) resolveHeraRoleAndCoordinator(taskID string) (role, coord *db.HeraRole, ok bool) {
	bindings, err := d.db.ListHeraBindingsByTask(taskID)
	if err != nil || len(bindings) == 0 {
		return nil, nil, false
	}
	role, err = d.db.HeraRole(bindings[0].RoleID)
	if err != nil {
		return nil, nil, false
	}
	coords, err := d.db.ListHeraRolesByKind(role.OrchestratorID, db.HeraKindCoordinator)
	if err != nil || len(coords) == 0 {
		return nil, nil, false
	}
	return role, coords[0], true
}

// heraNotifyService builds a hera.Service for a merge-triggered notification.
// d.notifier is a concrete *notify.Notifier, set once by Serve before the PR
// poller ever starts; guarded here (rather than passed unconditionally) so a
// bare Daemon built via New() without Serve() (every test in this package)
// gets a TRUE nil hera.Notifier interface instead of a non-nil interface
// wrapping a nil pointer, which panics on the first Send.
func (d *Daemon) heraNotifyService() *hera.Service {
	var notifier hera.Notifier
	if d.notifier != nil {
		notifier = d.notifier
	}
	return hera.New(d.db, notifier)
}

// notifyCoordinatorOfMergedPR sends a nudge (never a status or hera
// role-status change) to a task's Hera coordinator once its PR resolves as
// genuinely merged (add-hera-accept-lifecycle) – a strong signal the work is
// worth reviewing/accepting, never treated as proof it is done.
//
// Entirely silent (no error, no log spam) on every resolution miss: most
// PR-tracked tasks are not Hera-bound at all, so a missing role or
// coordinator is the common case, not a failure. Delivery itself is
// best-effort – a send failure is logged, never returned, since a poll cycle
// must never fail over a notification.
func (d *Daemon) notifyCoordinatorOfMergedPR(t *model.Task, prURL string) {
	role, coord, ok := d.resolveHeraRoleAndCoordinator(t.ID)
	if !ok {
		return
	}
	if coord.ID == role.ID {
		return // the coordinator's own PR merged; it does not need telling
	}
	body := fmt.Sprintf("PR merged for %s (%s) - worth reviewing/accepting its work.", t.Name, prURL)
	tldr := fmt.Sprintf("PR merged: %s", t.Name)
	if _, sErr := d.heraNotifyService().Send(role.ID, coord.ID, body, tldr, nil); sErr != nil {
		uxlog.Log("[pr] poll: merge nudge failed for %s: %v", t.ID, sErr)
	}
}

// notifyRoleOfMergedPR asks the task's OWN Hera role to decide, on its own
// judgment, whether the just-merged PR means it's actually done
// (add-pr-merge-autocomplete). Rather than the daemon mechanically inferring
// "done" from structural signals (which a prior explicit decision – see
// context/knowledge/gotchas/orchestration.md – judged too ambiguous for
// Hera-descended tasks: squash merges, folded-in workers with no PR of their
// own), this hands the decision to the agent that actually has the context:
// the message tells it the PR merged and instructs it, if it has no further
// tasks here, to inform its coordinator (hera_send/hera_status) and mark
// itself complete via its own existing task_complete tool. No new
// completion primitive is introduced; the daemon only delivers information.
//
// Applies to any role kind, while its task is neither complete nor archived.
// The store re-reads task state in the send transaction so stale poll snapshots
// cannot send obsolete prompts. Coordinator visibility remains independent.
//
// Silent no-op when the task never held a Hera role, no coordinator role
// resolves (needed to identify the sender), or the resolved role IS ITSELF
// the coordinator: db.SendHeraMessage hard-rejects fromRoleID==toRoleID
// (ErrHeraMessageSelfSend) with no exception, so a coordinator's own bound
// task can never receive this notice via the hera_messages channel at all –
// an accepted structural gap, not a deliberate design choice (unlike
// notifyCoordinatorOfMergedPR's own self-skip above, which is a judgment
// call: "it does not need telling"). Best-effort delivery otherwise: a send
// failure is logged, never returned.
func (d *Daemon) notifyRoleOfMergedPR(t *model.Task, prURL string) {
	role, coord, ok := d.resolveHeraRoleAndCoordinator(t.ID)
	if !ok || role.ID == coord.ID {
		return
	}
	body := fmt.Sprintf(
		"Your PR merged: %s\n\nIf you have no further tasks on %s, please inform your coordinator and mark yourself complete (task_complete). If you still have work to do here, no action is needed — just continue.",
		prURL, t.Name)
	tldr := fmt.Sprintf("PR merged: %s — check for further tasks", t.Name)
	msg, sErr := d.db.SendHeraMergeNotice(t.ID, coord.ID, role.ID, body, tldr)
	if sErr != nil {
		uxlog.Log("[pr] poll: role merge notice failed for %s: %v", t.ID, sErr)
	} else if msg != nil {
		d.heraNotifyService().Deliver(msg)
	}
}

// handedOffEligible reports whether an archived, branched task still has an
// unsettled handed-off archive record the poller must watch.
func handedOffEligible(t *model.Task, handoffs map[string]db.ArchiveRecord) bool {
	if t == nil || !t.Archived || t.Branch == "" || t.IsResident() {
		return false
	}
	_, ok := handoffs[t.ID]
	return ok
}

// orphanedHandoffTasks stands in for the deleted task of each open handoff.
func orphanedHandoffTasks(tasks []*model.Task, handoffs map[string]db.ArchiveRecord) []*model.Task {
	present := make(map[string]bool, len(tasks))
	for _, t := range tasks {
		present[t.ID] = true
	}
	var out []*model.Task
	for id, rec := range handoffs {
		if !present[id] && rec.Branch != "" && rec.PRURL != "" {
			out = append(out, &model.Task{ID: id, Branch: rec.Branch, Archived: true, CreatedAt: rec.CreatedAt, EndedAt: rec.CreatedAt})
		}
	}
	return out
}

// settleHandoffFromPR applies a polled PR result to a handed-off archive:
// merged settles it (task completes, coordinator fyi); closed without merge
// un-archives and revives the role and posts a coordinator decision item; any
// other state changes nothing.
func (d *Daemon) settleHandoffFromPR(taskID string, res gitutil.PRResult) {
	var outcome db.HandoffOutcome
	switch {
	case res.Merged:
		outcome = db.HandoffMerged
	case res.State == model.PRMergedClosed:
		outcome = db.HandoffClosed
	default:
		return
	}
	settled, err := d.board.SettleHandoff(taskID, outcome, res.URL)
	if err != nil {
		uxlog.Log("[pr] handoff settle failed task=%s outcome=%s: %v", taskID, outcome, err)
		return
	}
	if settled {
		uxlog.Log("[pr] handoff settled task=%s outcome=%s url=%s", taskID, outcome, res.URL)
	}
}

// prPollEligible is the PR poller's base eligibility: a live, branched task.
// The resident has no branch and is never polled (add-resident-agent).
func prPollEligible(t *model.Task) bool {
	return t != nil && !t.Archived && !t.IsResident() && t.Branch != ""
}

// shouldPollPR shares terminal verification and dormancy eligibility across pollers.
func (d *Daemon) shouldPollPR(t *model.Task, state model.PRState, lifecycle model.PRLifecycle, now time.Time) bool {
	if state.IsTerminal() && (lifecycle == model.PRLifecycleMerged || lifecycle == model.PRLifecycleClosed) {
		uxlog.Log("[pr] poll: skip terminal %s (state=%s)", t.ID, state)
		return false
	}
	if state.IsTerminal() && !d.prTerminalVerificationAttempted[t.ID] {
		if d.prTerminalVerificationAttempted == nil {
			d.prTerminalVerificationAttempted = make(map[string]bool)
		}
		d.prTerminalVerificationAttempted[t.ID] = true
		uxlog.Log("[pr] poll: first terminal verification %s (lifecycle=%s)", t.ID, lifecycle)
		return true
	}
	stride := prPollCadenceStride(t, state, now)
	if !prCadenceSelects(d.pollCycle, t.ID, stride) {
		if state.IsTerminal() {
			uxlog.Log("[pr] poll: defer terminal verification %s (stride=%d)", t.ID, stride)
		}
		return false
	}
	return true
}

// prPollCadenceStride returns how many poll cycles apart a task should be
// queried, tiered by dormancy to bound the GitHub GraphQL budget (cost-based —
// ~1 unit per branch resolved — so per-repo batching alone does not cap it). An
// open PR (draft/awaiting-review/changes-requested/approved) overrides the tier
// and is polled every cycle (stride 1) so externally-driven review/merge
// transitions surface promptly. Otherwise the stride is derived from the task's
// most recent lifecycle activity (latest of EndedAt/StartedAt/CreatedAt):
// within 1h → 1, 1h–24h → 5, 24h–7d → 15, older → 30.
func prPollCadenceStride(t *model.Task, state model.PRState, now time.Time) int {
	switch state {
	case model.PRDraft, model.PRAwaitingReview, model.PRChangesRequested, model.PRApproved:
		return 1
	}
	last := t.CreatedAt
	if t.StartedAt.After(last) {
		last = t.StartedAt
	}
	if t.EndedAt.After(last) {
		last = t.EndedAt
	}
	switch age := now.Sub(last); {
	case age < time.Hour:
		return 1
	case age < 24*time.Hour:
		return 5
	case age < 7*24*time.Hour:
		return 15
	default:
		return 30
	}
}

// prCadenceSelects reports whether a task on the given stride is due on this
// poll cycle. Stride 1 is always due. Otherwise selection is phased by a stable
// hash of the task id so a tier's tasks spread across the stride window rather
// than all firing on the same cycle (a thundering herd that would defeat the
// budget saving).
func prCadenceSelects(cycle uint64, taskID string, stride int) bool {
	if stride <= 1 {
		return true
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(taskID))
	return (cycle+h.Sum64())%uint64(stride) == 0
}

// prAliasID derives a GraphQL-safe alias from a task id. A GraphQL alias must
// match [_A-Za-z][_0-9A-Za-z]*; argus task ids are numeric, so a bare id would
// start with a digit (illegal). We prefix a constant "t" and replace any
// non-[0-9A-Za-z_] rune with "_", yielding a valid alias that still maps
// uniquely back to the task: the "t" prefix guarantees a letter lead, and the
// 1:1 alias→task map (aliasToTask) preserves the association even if two ids
// were to sanitize to the same string (last-writer-wins is impossible here
// because the caller dedups by task id upstream).
func prAliasID(id string) string {
	var b strings.Builder
	b.Grow(len(id) + 1)
	b.WriteByte('t')
	for _, r := range id {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// runPRPoller is the PR-status poller goroutine body. It runs pollPRStatesOnce
// every prPollInterval until d.done is closed, at which point it returns so
// daemon shutdown does not hang. Extracted from Serve so tests can verify the
// d.done-gated exit deterministically without binding a real socket.
func (d *Daemon) runPRPoller() {
	ticker := time.NewTicker(prPollInterval)
	defer ticker.Stop()

	// Also cancel a tick already inside a GitHub request on shutdown.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-d.done:
			cancel()
		case <-ctx.Done():
		}
	}()

	for {
		select {
		case <-d.done:
			return
		case <-ticker.C:
			d.pollCycle++
			d.pollPRStatesOnce(ctx)
			d.pollManualPRsOnce(ctx)
			if !board.IsDisabled(d.board) {
				d.pollBoardTaskEvidence(ctx)
			}
		}
	}
}

// runUsageBudgetPoller is the Claude weekly-usage probe goroutine body. It
// refreshes internal/usagebudget's in-memory cache on a fixed cadence and exits
// promptly on daemon shutdown. Spawns read only that cache, never this live
// subprocess path.
func (d *Daemon) runUsageBudgetPoller() {
	ticker := time.NewTicker(d.usageProbeInterval())
	defer ticker.Stop()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	d.probeUsageBudgetOnce(ctx)
	for {
		select {
		case <-d.done:
			cancel()
			return
		case <-ticker.C:
			d.probeUsageBudgetOnce(ctx)
		}
	}
}

// usageProbeInterval is the poll cadence, defaulting to
// usageBudgetProbeInterval for a Daemon not built by New.
func (d *Daemon) usageProbeInterval() time.Duration {
	if d.usageProbeEvery > 0 {
		return d.usageProbeEvery
	}
	return usageBudgetProbeInterval
}

// freshenUsage runs the Claude and Codex probes now (in parallel) so the spawn
// that called it routes on current readings. Serialized, so concurrent spawns
// wait for one round, and debounced by usageFreshenMinGap. The wait is hard
// capped at usageFreshenTimeout: a round still running then is abandoned to
// finish (or bail on its expired context) in the background, and the spawn
// routes fail-open on the cached/last-known readings. Probe failures are
// logged by the probes themselves.
func (d *Daemon) freshenUsage() {
	select {
	case <-d.done:
		// A stopped daemon never probes, even if a stale process-global hook
		// (backendtier.SetFreshener restore order) still points here.
		return
	default:
	}
	d.freshenMu.Lock()
	defer d.freshenMu.Unlock()
	select {
	case <-d.done: // stopped while this spawn queued behind another round
		return
	default:
	}
	if since := time.Since(d.lastFreshen); !d.lastFreshen.IsZero() && since < usageFreshenMinGap {
		return
	}
	timeout := usageFreshenTimeout
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	start := time.Now()
	done := make(chan struct{})
	go func() {
		defer cancel()
		defer close(done)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); d.probeUsageBudgetOnce(ctx) }()
		go func() { defer wg.Done(); d.probeCodexOnce(ctx) }()
		wg.Wait()
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		uxlog.Log("[routing] fresh usage read before spawn took %s", time.Since(start).Round(time.Millisecond))
		slog.Info("[routing] fresh usage read before spawn", "took", time.Since(start).Round(time.Millisecond))
	case <-timer.C:
		uxlog.Log("[routing] fresh usage read before spawn exceeded %s; routing on cached readings", timeout)
		slog.Warn("[routing] fresh usage read before spawn exceeded cap; routing on cached readings", "cap", timeout)
	}
	// Stamp after the wait either way, so an abandoned round still debounces
	// the next spawn instead of stacking another blocked round behind it.
	d.lastFreshen = time.Now()
}

func (d *Daemon) probeUsageBudgetOnce(ctx context.Context) {
	if d.usageBudgetProbe == nil {
		return
	}
	if err := d.usageBudgetProbe(ctx); err != nil {
		uxlog.Log("[usagebudget] probe returned error: %v", err)
	}
	d.publishLaunchTelemetry()
}

// runHeraReclaimSweeper is the periodic hera-reclaim-sweep goroutine body. It
// re-runs hera.ReconcileHeraReclaims on heraReclaimSweepInterval so cascade-nuke
// cleanup interrupted mid-session (a reclaim goroutine lost to something other
// than a daemon restart) still gets durably finished without requiring one —
// ReconcileOnStartup already covers the once-per-boot case; this is its
// periodic sibling. Mirrors runPRPoller/runUsageBudgetPoller's d.done-gated
// shutdown shape.
func (d *Daemon) runHeraReclaimSweeper() {
	ticker := time.NewTicker(heraReclaimSweepInterval)
	defer ticker.Stop()
	// The supervisor retains exit receipts for less than the worktree sweep
	// interval. Recover missing relays before that evidence expires.
	recovery := time.NewTicker(15 * time.Second)
	defer recovery.Stop()

	for {
		select {
		case <-d.done:
			return
		case <-recovery.C:
			recovered := d.recoverHeraReclaimExits()
			pending, err := d.db.HasPendingResidentReclaims()
			if err != nil {
				slog.Warn("hera reclaim: read pending resident cleanup", "err", err)
			}
			if recovered > 0 || pending {
				d.sweepHeraReclaims()
			}
		case <-ticker.C:
			d.recoverHeraReclaimExits()
			d.sweepHeraReclaims()
		}
	}
}

func (d *Daemon) sweepHeraReclaims() {
	if sum, err := hera.ReconcileHeraReclaims(d.db, d.runner); err != nil {
		slog.Warn("hera reclaim sweep failed", "err", err)
	} else if sum.Candidates > 0 {
		slog.Info("hera reclaim sweep",
			"candidates", sum.Candidates,
			"worktrees_retried", sum.WorktreesRetried,
			"stacked_branches_deleted", sum.StackedBranchesDeleted,
			"pruned", sum.Pruned,
			"skipped_live_session", sum.SkippedLiveSession)
	}
}

// runCodexCostSweeper is the Codex rollout cost sweeper goroutine body
// (add-codex-cost-accrual): one sweep at startup (which also runs the
// one-time backfill), then one per
// codexCostSweepInterval until d.done closes. Codex never runs the Claude
// Stop hook or bridge mod, so this is the only path that prices Codex roles.
// A panicking sweep is logged and the loop continues.
func (d *Daemon) runCodexCostSweeper() {
	if codexCostSweepFn == nil {
		return
	}
	sweep := codexCostSweepFn(d)
	run := func() {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("[codexcost] sweep panicked", "panic", r)
			}
		}()
		sweep()
	}
	ticker := time.NewTicker(codexCostSweepInterval)
	defer ticker.Stop()

	run()
	for {
		select {
		case <-d.done:
			return
		case <-ticker.C:
			run()
		}
	}
}

// injectGlobalBackendConfig runs every backend family's InjectGlobal hook
// (OpenCode's MCP entry; Antigravity's MCP entry and skills manifest).
// Skipped under `go test` so ephemeral test daemons never edit the
// developer's real CLI config files.
func injectGlobalBackendConfig(port int) {
	if strings.HasSuffix(os.Args[0], ".test") {
		return
	}
	runGlobalInjectors(agent.Families(), port)
}

// runGlobalInjectors calls each family's InjectGlobal, logging per family so
// one failure never blocks the others.
func runGlobalInjectors(fams []*agent.Family, port int) {
	for _, fam := range fams {
		if fam.InjectGlobal == nil {
			continue
		}
		if err := fam.InjectGlobal(port, false); err != nil {
			slog.Error("inject backend global config", "backend", fam.Kind, "err", err)
		} else {
			slog.Info("inject backend global config", "backend", fam.Kind, "port", port)
		}
	}
}

// runCodexProbePoller is the Codex usage probe goroutine body
// (add-tiered-backend-routing). It is a sibling of runUsageBudgetPoller, not an
// extension of it: same cadence (usageBudgetProbeInterval), own ticker and own
// d.done-gated exit, so the existing Claude probe's goroutine and cadence stay
// untouched. Refreshes internal/backendtier's in-memory Codex cache for the
// tiered backend resolver.
func (d *Daemon) runCodexProbePoller() {
	ticker := time.NewTicker(d.usageProbeInterval())
	defer ticker.Stop()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	d.probeCodexOnce(ctx)
	for {
		select {
		case <-d.done:
			cancel()
			return
		case <-ticker.C:
			d.probeCodexOnce(ctx)
		}
	}
}

func (d *Daemon) probeCodexOnce(ctx context.Context) {
	if d.codexProbe == nil {
		return
	}
	// Reflect the current config live, every tick, so a config.toml edit
	// takes effect without a daemon restart (fix-backend-routing-semantics).
	backendtier.SetCodexPTYFallbackEnabled(d.db.Config().BackendRouting.CodexPTYFallbackEnabled)
	if err := d.codexProbe(ctx); err != nil {
		uxlog.Log("[backendtier] codex probe returned error: %v", err)
	}
	d.publishLaunchTelemetry()
}

// Clipboard returns the agent-staged clipboard store. Used by the API
// server (HTTP + SSE subscribe) and the MCP server (agent stages text).
func (d *Daemon) Clipboard() *clipboard.Store {
	return d.clipboard
}

// Serve starts listening on the given socket path and accepts connections.
// Blocks until Shutdown is called or the listener is closed.
func (d *Daemon) Serve(sockPath string) error {
	// Derive the singleton trio (sock/pid/lock) from the socket path so tests
	// using temp dirs don't touch ~/.argus/ and accidentally kill a real
	// running daemon. For ".../daemon.sock" this yields ".../daemon.pid" and
	// ".../daemon.lock" — byte-identical to the prior hard-wired derivation.
	sp := singletonPathsForSock(sockPath)
	pidPath := sp.pid
	d.sockPath = sockPath
	d.pidPath = pidPath

	// Kill any existing daemon process before taking over the socket.
	killExistingDaemon(pidPath)

	// Singleton guard: exactly one daemon may own the socket. killExistingDaemon
	// is pid-file based and racy — a startup race (e.g. a launchd job and the
	// TUI autostart firing together at login) lets multiple daemons each pass
	// that check, unlink+rebind the socket, and coexist. The result is a
	// split-brain: the agent session lives in one daemon's runner while the
	// TUI's input/stream RPCs land on another, so keyboard input vanishes and
	// StartSession reports "session already exists". The flock makes the loser
	// of any such race exit cleanly. See gotchas/daemon-rpc.md.
	lockFile, lerr := acquireSingletonLock(sp.lock, daemonLockTimeout)
	if lerr != nil {
		close(d.ready) // unblock Shutdown waiters even on early return
		if errors.Is(lerr, ErrDaemonAlreadyRunning) {
			slog.Info("another daemon already holds the singleton lock; exiting", "sock", sockPath)
			return ErrDaemonAlreadyRunning
		}
		return fmt.Errorf("acquire daemon lock: %w", lerr)
	}
	d.lockFile = lockFile

	// Remove stale socket file.
	os.Remove(sockPath)

	// Reconcile DB session state against reality before accepting connections so
	// first-poll clients see the settled state. Mode-aware (see ReconcileOnStartup):
	// in-process mode flips every stale InProgress→InReview and replays bounce
	// signals from the live-tasks file; supervisor mode re-attaches the agents the
	// supervisor kept alive and flips only the true orphans.
	cfg := d.db.Config()
	d.ReconcileOnStartup()

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		close(d.ready) // unblock Shutdown even on listen failure
		return fmt.Errorf("listen: %w", err)
	}
	d.mu.Lock()
	d.listener = ln
	d.mu.Unlock()
	close(d.ready)
	if err := writePIDFile(pidPath); err != nil {
		ln.Close()
		return fmt.Errorf("pid file: %w", err)
	}
	var boardErr error
	if !cfg.Board.BoardEnabled() {
		// Off switch: no listener, no migration, nothing under ~/.argus/takk.
		// ForServer below returns the disabled store.
		boardErr = board.ErrBoardDisabled
		slog.Info("[board] disabled in config")
		uxlog.Log("[board] disabled in config")
	} else if d.boardDataDir != "" {
		var trustedOrigins []string
		if cfg.Board.URL == "" && cfg.API.Enabled {
			trustedOrigins = api.TakkDecideOrigins(cfg.API.HTTPPort)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		d.boardHost, err = startBoardWith(ctx, cfg.Board, d.boardDataDir, d.db, trustedOrigins...)
		cancel()
		if err != nil {
			slog.Warn("[board] embedded Takk unavailable", "err", err)
		}
		ctx, cancel = context.WithTimeout(context.Background(), 5*time.Minute)
		migrationErr := d.migrateBoardOnStartup(ctx, cfg.Board, err)
		cancel()
		if migrationErr != nil {
			boardErr = migrationErr
			slog.Error("[board] board unavailable after migration failure", "err", migrationErr)
			if d.boardHost != nil {
				d.boardHost.stop()
				d.boardHost = nil
			}
		}
		if d.boardHost != nil {
			defer d.boardHost.stop() // also cover an early Serve error
		}
	}

	d.board = board.ForServer(context.Background(), d.db, cfg.Board, boardErr)
	// Hera orientation prompts carry the board's enabled kinds, read live at spawn.
	// A disabled or unavailable board yields no section.
	agent.SetBoardKindsProvider(func() string { return board.OrientationKinds(d.board, 0) })
	defer agent.SetBoardKindsProvider(nil)
	d.boardDrainDone = make(chan struct{})
	go func() {
		defer close(d.boardDrainDone)
		board.WatchNotices(d.exitCtx, d.board, 5*time.Second)
	}()

	// Push manager — best-effort, single instance shared between the API
	// server's idle watcher and the scheduler's kick-off hook so both use
	// the same VAPID keypair and subscriber list. Nil disables push.
	pushMgr, perr := push.New(d.db)
	if perr != nil {
		slog.Warn("push disabled", "err", perr)
		pushMgr = nil
	}

	// Start the scheduler (recurring scheduled tasks). Always-on — empty
	// table is a no-op, so there's no setting to gate it. Created before
	// the MCP server so SetScheduleManager can be wired before listening.
	sch := scheduler.New(d.db, func(name, prompt, project, backend, taskModel string) (*model.Task, error) {
		// Schedule names are user-edited (then suffixed with a timestamp) —
		// already meaningful; no auto-rename. backend is the per-schedule
		// override (sched.Backend) and taskModel is the per-schedule model
		// override (sched.Model); empty strings fall back to the configured
		// defaults inside agent.CreateAndStart.
		return HeadlessCreateTask(d.db, d.runner, HeadlessInput{
			Name: name,
			// Nobody is typing when a schedule fires.
			Prompt:  lastexchange.MarkSystemTurn(prompt),
			Project: project,
			Backend: backend,
			Model:   taskModel,
		})
	})
	if pushMgr != nil {
		// Push when a scheduled task fires from the cron tick. RunNow
		// (manual user-triggered fires from the UI) is intentionally exempt
		// in scheduler.go — the user is right there, they don't need a
		// notification for an action they just took.
		sch.SetOnFire(func(task *model.Task) {
			name := task.Name
			if name == "" {
				name = task.ID
			}
			// Empty throttle key: each scheduler fire creates a fresh task ID,
			// so a "schedule:<taskID>" throttle would accumulate one entry per
			// fire forever (memory leak) and never actually suppress anything.
			// The scheduler's own NextRunAt bookkeeping already prevents
			// double-fires for the same cron tick.
			pushMgr.Notify("", name, "Scheduled task started", task.ID)
		})
	}
	d.scheduler = sch
	go func() {
		if err := sch.Start(); err != nil {
			slog.Error("scheduler start", "err", err)
		}
	}()

	// Reliable pane-delivery: create the FocusTracker and Notifier before
	// the MCP and API servers so both can be wired at construction.
	d.focusTracker = notify.NewFocusTracker(func(taskID string, focused bool) {
		events.Emit(model.EventTypeSessionFocus, taskID, map[string]any{"focused": focused})
	})
	d.notifier = notify.New(notify.AdaptRunner(func(id string) notify.SessionHandleIface {
		return d.runner.Get(id)
	}), d.focusTracker)
	d.notifier.SetPasteRoute(PasteRoute(d.db))

	// Plugin substrate (PR 4): build the runtime MCP-tool registry up front
	// so both the MCP server (which consults it on tools/list and tools/call)
	// and the API server (which exposes POST/DELETE /api/mcp/tools) see the
	// same persistent table. The registry itself has no goroutines — the
	// sweep loop below is the only background work.
	pluginRegistry := mcp.NewRegistry(d.db)

	// Plugin-MCP idle sweep (PR 4). Tools whose plugin has gone silent for
	// DefaultIdleWindow fall away on the next tick. The tick period is half
	// the window so a tool's eviction lands within at most one full window
	// of its last heartbeat. d.done gates the loop so daemon shutdown
	// terminates the goroutine promptly.
	go func() {
		ticker := time.NewTicker(mcp.DefaultIdleWindow / 2)
		defer ticker.Stop()
		for {
			select {
			case <-d.done:
				return
			case <-ticker.C:
				swept, err := pluginRegistry.SweepIdle(mcp.DefaultIdleWindow)
				if err != nil {
					slog.Error("mcp idle sweep", "err", err)
					continue
				}
				for _, t := range swept {
					slog.Info("mcp idle sweep", "scope", t.Scope, "name", t.Name, "last_seen", t.LastSeenAt.UTC().Format(time.RFC3339))
				}
			}
		}
	}()

	// PR-status poller (add-pr-review-indicator). Refreshes cached GitHub PR
	// review state for every non-archived task that has a branch, persisting
	// into task_meta namespace "pr". Mirrors the idle-sweep shutdown pattern:
	// d.done terminates the goroutine promptly on daemon shutdown. Each tick's
	// work is factored into pollPRStatesOnce so tests can drive a single pass
	// directly instead of racing the ticker.
	go d.runPRPoller()

	// Usage-budget probe (add-usage-budget-routing). Refreshes the cached
	// account-wide Claude weekly usage for budget-aware Hera worker routing.
	// Probe failures are fail-open inside internal/usagebudget; this loop only
	// owns cadence and shutdown cancellation.
	// Replace any previous daemon's handoff before accepting starts. In
	// particular a restarted daemon may have different auth override flags.
	d.publishLaunchTelemetry()
	go d.runUsageBudgetPoller()
	if owner, ok := d.runner.(*agent.Runner); ok {
		go owner.PollLaunchAuth(d.cfgFn, d.done)
	}

	// Fresh read before spawn: tasks created in this process (hera, MCP, REST,
	// schedules) probe usage first; see freshenUsage.
	restoreFreshener := backendtier.SetFreshener(d.freshenUsage)
	go func() { <-d.done; restoreFreshener() }()

	// Periodic hera-reclaim sweep (fix-hera-nuke-cleanup Stage 6). Sibling of
	// the once-per-boot sweep already run inside ReconcileOnStartup above —
	// this catches a reclaim goroutine lost mid-session without requiring a
	// daemon restart. Idempotent; a no-op tick when there are no candidates.
	go d.runHeraReclaimSweeper()

	// Codex rollout cost sweeper (add-codex-cost-accrual). Prices every call
	// recorded in Codex-backend hera workers' rollout files into their
	// bindings' cost columns — the Codex counterpart of the Claude Stop hook.
	go d.runCodexCostSweeper()

	// Finished-session reaper (stop-finished-task-sessions). Stops the agent
	// session of any complete or archived task once it has idled for two
	// consecutive ticks — otherwise every finished task's agent (and the MCP
	// servers it holds, e.g. Playwright MCP) lives until a supervisor restart.
	// The first tick after startup clears the backlog.
	go d.runFinishedSessionReaper()

	// Finished-task dev-stack sweeper (stop-finished-task-devstacks). Stops the
	// devbox dev stack left running in the managed worktree of a complete or
	// archived task with no live session. Gated by devstack.stop_finished.
	go d.runDevStackReaper()
	go d.runBrowserReaper()

	// Codex usage probe (add-tiered-backend-routing). Sibling of the
	// usage-budget probe above, same cadence, refreshing internal/backendtier's
	// cached Codex usage for the general tiered backend resolver. Inactive by
	// default: with no [backend_routing] tiers configured, the resolver never
	// reads this cache, and the probe itself is fail-open on any error.
	go d.runCodexProbePoller()

	// Host-suspend watchdog (detect-host-suspend). Detects a laptop sleep /
	// hibernate / VM pause from a large wall-clock gap between its own ticks and
	// broadcasts an advisory ARGUS_HOST_SUSPENDED note to every running task, so a
	// hera coordinator does not misread the concurrent silence (its workers were
	// frozen alongside it) as a stuck worker and spawn duplicate retry nodes. Runs
	// UNCONDITIONALLY (not gated on cfg.Hera.Enabled): a bare-worker coordinator
	// misjudges the same way, and the note is harmless for a non-coordinator.
	// Per-tick logic is factored into hostSuspendTick so tests drive one pass with
	// synthetic times instead of sleeping.
	go d.runHostSuspendWatcher()

	// Bounce-recovery worker (add-bounce-recovery). Resumes, throttled and
	// coordinator-first, the agents a supervisor restart killed (ledger written
	// by reattachSupervised). Inert with an empty ledger or when
	// [bounce_recovery] enabled=false.
	go d.runBounceRecovery()

	// Hera plan-DAG gater (add-hera-plan-substrate). Runs whenever hera is
	// enabled, independent of the KB/MCP server: it materializes already-authored
	// planned nodes whose blockers have all reached role-status done. Inert when no
	// plan exists (empty planned-node list every tick). The ping adapter sends the
	// failure-hold notice over the same hera.Service / notifier the MCP tools use.
	if cfg.Hera.Enabled {
		gaterSvc := hera.New(d.db, d.notifier)
		d.heraGater = heragater.New(d.db, d.heraGaterMaterialize,
			func(fromRoleID, coordRoleID int64, body, tldr string) error {
				// The held planned node (fromRoleID) is the sender, so Service.Send's
				// self-send guard never trips — it reads as "the node telling its
				// coordinator it cannot start". Delivery is best-effort (the node has
				// no live binding, so only the durable store write matters).
				_, err := gaterSvc.Send(fromRoleID, coordRoleID, body, tldr, nil)
				return err
			})
		// Route subcoord plan nodes through the distinct-coordinator materialize
		// path (add-hera-subcoord-nodes); without this the gater would fall back to
		// the worker path and never spawn a sub-coordinator agent.
		d.heraGater.SetSubCoordMaterializer(d.heraGaterMaterializeSubCoord)
		// Auto-accept a materialized node's blockers (add-hera-accept-lifecycle):
		// the same shared hera.AcceptRole primitive the hera_accept MCP tool
		// calls, reusing gaterSvc as the AcceptSender exactly as the ping
		// adapter above reuses it for Send.
		d.heraGater.SetAccepter(func(coordRoleID, blockerRoleID int64) error {
			_, err := hera.AcceptRole(d.db, gaterSvc, coordRoleID, blockerRoleID, "")
			return err
		})
		go d.heraGater.Start()

		// Self-service recycle_coord sweep (add-coordinator-context-management
		// D5). Independent of the gater above (that materializes planned
		// nodes; this recycles live coordinators) but gated on the same
		// cfg.Hera.Enabled — both are hera-native background loops with no
		// meaning when hera is off.
		d.heraRecycleWatcher = hera.NewRecycleWatcher(d.db, d.heraRecycleRunner())
		go d.heraRecycleWatcher.Start()

		ar, ag, ah := d.heraArchiver()
		d.heraReapNudger = hera.NewReapNudger(d.db, ar, ag, ah, d.heraNotifyService().Deliver)
		d.heraReapNudger.Archive = hera.ArchiveWithBoard(d.db, d.board)
		d.heraReapPoke = d.heraReapNudger.Poke
		go d.heraReapNudger.Start()
		d.graduation = newGraduationWatcher(d.db, d.runner, d.cfgFn, d.notifier)
		go d.graduation.start()
	}

	// Remove Argus-owned user-wide entries from older builds. Task launches now
	// receive the MCP URL directly, including when the KB server is disabled.
	// Unit tests start ephemeral daemons but must not edit the developer's real
	// Claude/Codex files. Production daemon startup performs this migration.
	if !strings.HasSuffix(os.Args[0], ".test") {
		if err := inject.RemoveGlobal(); err != nil {
			slog.Error("remove global claude mcp", "err", err)
		}
		if err := injectcodex.RemoveGlobal(); err != nil {
			slog.Error("remove global codex mcp", "err", err)
		}
	}

	// Voice notify-back. Empty webhook_url is a no-op until config.toml sets a
	// loopback URL; the hook reads config on each event, so a reload applies
	// without a restart. It does not depend on the MCP or REST servers.
	d.voiceHook = voice.NewWebhook(
		func() string { return d.cfgFn().Voice.WebhookURL },
		func(id string) string {
			t, err := d.db.Get(id)
			if err != nil || t == nil {
				return ""
			}
			return t.Name
		},
	)
	d.voiceHook.Start()

	// Start MCP HTTP server and KB indexer (only when KB is enabled in settings).
	// One claude.ai artifact publisher, shared by the MCP artifact_publish
	// tool and POST /api/artifacts/publish (add-argus-artifact-publish).
	artifactPublisher := newArtifactPublisher(d.cfgFn)

	if cfg.KB.Enabled {
		mcpSrv := mcp.New(d.db, cfg.KB.HTTPPort, cfg.KB.MetisVaultPath)
		mcpSrv.SetBoardStore(d.board)
		mcpSrv.SetTaskManager(
			func(input mcp.TaskCreateInput) (*model.Task, error) {
				return HeadlessCreateTask(d.db, d.runner, headlessInputFromMCP(input))
			},
			d.db,
			d.runner,
		)
		// Constructed once, not per call: taskRecycleRunner's inFlight dedup
		// (see task_recycle.go) only works across calls if the map itself
		// persists between them.
		taskRecycler := d.taskRecycleRunner()
		mcpSrv.SetTaskRecycler(func(in mcp.TaskRecycleInput) error {
			return taskRecycler.Recycle(in.TaskID, in.HandoffNote)
		})
		mcpSrv.SetClipboard(d.clipboard)
		mcpSrv.SetSandboxProposer(sandboxprop.Proposer{DB: d.db})
		mcpSrv.SetScheduleManager(d.db, sch)
		mcpSrv.SetProjectManager(d.db)
		mcpSrv.SetMessageManager(d.db, runnerNudger{notifier: d.notifier})
		// Gate on cfg.Hera.Enabled: when disabled, the native hera_* tools are
		// not registered so the MCP server exposes no hera-scope tools. An
		// external Hera daemon (if running) can still register its tools via the
		// plugin proxy path — the dup-tool guard (hera-scope filter) is already
		// in place when the native service is wired, and is simply absent here.
		if cfg.Hera.Enabled {
			mcpSrv.SetHeraService(hera.New(d.db, d.notifier), d.db, d.heraSpawnWorker)
			mcpSrv.SetHeraReviver(d.heraReviveRole)
			ar, ag, ah := d.heraArchiver()
			mcpSrv.SetHeraArchiver(ar, ag)
			mcpSrv.SetHeraHandoff(ah)
			mcpSrv.SetHeraReapPoke(d.heraReapNudger.Poke)
			mcpSrv.SetHeraGraduationPreflight(d.graduation.preflight)
		}
		mcpSrv.SetArtifactManager(d.db)
		mcpSrv.SetArtifactPublisher(artifactPublisher)
		// The daemon reads agent-supplied paths unsandboxed (artifact_register,
		// artifact_publish); every task's paths are confined to the directories
		// its sandbox could write, minus its deny-read paths, per live config.
		mcpSrv.SetPathPolicy(func(t *model.Task) (write, deny []string) {
			cfg := d.cfgFn()
			return agent.SandboxWriteRoots(t, cfg), agent.SandboxDenyReadPaths(t, cfg)
		})
		mcpSrv.SetProfileResolver(d.db)
		// d.db.Config() is read live on every tools/list/tools/call (see
		// TodoConfigStore) — a backend selected in Settings takes effect
		// immediately, with no daemon restart or re-wiring here.
		mcpSrv.SetTodoManager(d.db)
		mcpSrv.SetAssistants(d.db)
		mcpSrv.SetPluginRegistry(pluginRegistry)
		d.mcpServer = mcpSrv
		actualPort, err := mcpSrv.ListenAndServe()
		if err != nil {
			slog.Error("mcp server error", "err", err)
		} else {
			d.mu.Lock()
			d.mcpPort = actualPort
			d.mu.Unlock()
			if portSetter, ok := d.runner.(interface{ SetMCPPort(int) }); ok {
				portSetter.SetMCPPort(actualPort)
			}
			slog.Info("mcp server listening", "port", actualPort)

			// Families that read MCP servers only from global config (no
			// per-launch flag) get Argus registered there, idempotently.
			go injectGlobalBackendConfig(actualPort)
		}

		// Start the KB indexer for the Metis vault.
		if cfg.KB.MetisVaultPath != "" {
			idx := kb.NewIndexer(d.db, cfg.KB.MetisVaultPath)
			d.kbIndexer = idx
			go func() {
				if err := idx.Start(); err != nil {
					slog.Error("kb indexer start", "err", err)
				}
			}()
		}
	}

	// Start HTTP API server (when enabled in settings).
	if cfg.API.Enabled {
		tokenPath := filepath.Join(db.DataDir(), "api-token")
		token, err := api.LoadOrCreateToken(tokenPath)
		if err != nil {
			slog.Error("api token error", "err", err)
		} else {
			apiSrv := api.New(d.db, d.runner, token, func(name, prompt, project, backend, taskModel, sandboxOverride, account string, autoName bool) (*model.Task, error) {
				return HeadlessCreateTask(d.db, d.runner, HeadlessInput{
					Name:            name,
					Prompt:          prompt,
					Project:         project,
					Backend:         backend,
					Model:           taskModel,
					AutoName:        autoName,
					SandboxOverride: sandboxOverride,
					Account:         account,
				})
			}, pushMgr)
			apiSrv.SetBoardStore(d.board)
			endpoint := cfg.Board.URL
			if d.boardHost != nil {
				endpoint = d.boardHost.endpoint.URL
			}
			apiSrv.SetBoardDisabled(!cfg.Board.BoardEnabled())
			if !cfg.Board.BoardEnabled() {
				endpoint = "" // enabled = false beats [board] url
			}
			if err := apiSrv.SetTakkDecide(endpoint); err != nil {
				slog.Error("[decide] configure Takk proxy", "err", err)
			}
			apiSrv.SetScheduler(sch)
			apiSrv.SetClipboard(d.clipboard)
			apiSrv.SetResidentPermissionHook(func(id string) bool {
				launch, err := agent.ReadResidentApprovalLaunch()
				return err == nil && launch.TaskID == id
			})
			apiSrv.SetMCPRegistry(pluginRegistry)
			apiSrv.SetArtifactPublisher(artifactPublisher)
			// Always wired: the policy is read live per request (see
			// newGitSigner), so an agent-key toggle needs no restart.
			var signRPC gitSignRPC
			if owner, ok := d.supClient.(interface {
				SignGit(context.Context, GitSignReq) (GitSignResp, error)
			}); ok {
				signRPC = owner.SignGit
			}
			apiSrv.SetGitSigner(routeGitSigning(d.cfgFn, token, signRPC, newGitSigner(d.cfgFn, gitSignResolve)))
			apiSrv.SetNotifier(d.notifier)
			apiSrv.SetArchiveGuard(d.heraArchiver())
			apiSrv.SetFocusTracker(d.focusTracker)
			if d.runtimeSource != nil {
				apiSrv.SetRuntimeSource(d.runtimeSource)
			}
			d.mu.Lock()
			d.apiServer = apiSrv
			d.mu.Unlock()
			d.restoreBridgeUsage = usagebudget.SetBridgeReader(apiSrv.BridgeUsage)
			// argus_api_get: agents read daemon REST state in-process through the
			// MCP server instead of curl + the master token. Only present when both
			// the MCP server (KB.Enabled) and the REST API are up.
			if d.mcpServer != nil {
				d.mcpServer.SetAPIGetter(apiSrv.ReadOnlyGet)
				d.mcpServer.SetAccountMover(apiSrv.MoveTaskAccount)
				d.mcpServer.SetVoice(voice.NewRouter(apiSrv.VoiceOperator()), token)
				d.mcpServer.SetLumi(apiSrv.LumiBackend(), lumiSkillDirs())
			}
			// Wire the events.Sink to the API server's event bus so emission
			// sites (db, orch, runner, this file) feed /api/events/stream.
			// Cleared on daemon shutdown so a torn-down apiSrv can't be
			// invoked after the listener is closed.
			events.SetSink(apiSrv)
			apiPort, err := apiSrv.ListenAndServe(cfg.API.HTTPPort)
			if err != nil {
				slog.Error("api server error", "err", err)
			} else {
				d.mu.Lock()
				d.apiPort = apiPort
				d.mu.Unlock()
				slog.Info("api server listening", "port", apiPort)
				// Publish the bound port for processes that outlive a daemon
				// bounce (the argus-bridge mod inside agent sessions re-reads
				// it on any connection failure). Best-effort: a write failure
				// only costs the bridge its discovery, never the daemon.
				if err := api.WritePortFile(filepath.Join(db.DataDir(), api.PortFileName), apiPort); err != nil {
					slog.Warn("api port file write failed", "err", err)
				}
			}
		}
	}

	if d.apiServer == nil {
		d.boardNoticeDone = make(chan struct{})
		go d.watchBoardNotices()
		d.voiceWatchDone = make(chan struct{})
		go func() {
			defer close(d.voiceWatchDone)
			api.WatchVoiceNeedsInput(d.done, func() bool {
				return strings.TrimSpace(d.cfgFn().Voice.WebhookURL) != ""
			}, d.db, d.runner)
		}()
	}

	// Resident agent ensure-running loop (add-resident-agent D3). Runs after
	// ReconcileOnStartup so a supervisor-held session is re-attached rather than
	// double-started, and after the MCP/API servers are set up so the recycling
	// and waiting closures see d.taskRecycler/d.apiServer and the first spawn
	// gets the MCP port (the loop also waits on mcpReady). Inert while
	// resident.enabled is false.
	go d.residentMgr().run(d.done)

	// Register RPC service.
	// Embed the same *sessionCore so the session-scoped RPC methods (promoted
	// from the core) register under "Daemon" exactly as before.
	svc := &RPCService{sessionCore: d.sessionCore, daemon: d}
	server := rpc.NewServer()
	if err := server.RegisterName("Daemon", svc); err != nil {
		ln.Close()
		return fmt.Errorf("register rpc: %w", err)
	}

	// Trap signals for graceful shutdown.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		select {
		case <-sigCh:
			d.Shutdown()
		case <-d.done:
		}
		// Restore default signal handling so a subsequent SIGTERM from
		// killExistingDaemon (new daemon starting) terminates the process
		// instead of being swallowed by the buffered sigCh channel.
		signal.Stop(sigCh)
	}()

	slog.Info("daemon listening", "sockPath", sockPath, "pid", os.Getpid())

	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-d.done:
				// Shutdown only signals. Finish cleanup before Serve returns.
				d.cleanup()
				return nil // clean shutdown
			default:
				return fmt.Errorf("accept: %w", err)
			}
		}
		go d.handleConn(conn, server)
	}
}

// handleConn dispatches a connection based on its first byte:
// 'R' for JSON-RPC, 'S' for output streaming.
func (d *Daemon) handleConn(conn net.Conn, server *rpc.Server) {
	defer conn.Close()

	// Read dispatch byte.
	var prefix [1]byte
	if _, err := io.ReadFull(conn, prefix[:]); err != nil {
		return
	}

	switch prefix[0] {
	case 'R':
		server.ServeCodec(jsonrpc.NewServerCodec(conn))
	case 'S':
		d.handleStream(conn)
	default:
		slog.Warn("conn: unknown prefix byte", "byte", fmt.Sprintf("0x%02x", prefix[0]))
	}
}

// Shutdown signals the daemon to stop. It closes the done channel and the
// listener, causing the Serve accept loop to exit. Actual cleanup (StopAll,
// file removal) happens in Serve's exit path on the main goroutine — this
// ensures cleanup completes before the process exits.
func (d *Daemon) Shutdown() {
	// A select-then-close lets two concurrent callers (the Shutdown RPC and a
	// signal or test cleanup) both see done open and both close it, panicking
	// with "close of closed channel".
	first := false
	d.shutdownOnce.Do(func() {
		d.endExits()
		close(d.done)
		first = true
	})
	if !first {
		return // already shutting down
	}

	// Wait for Serve to have set the listener (or failed to start).
	<-d.ready

	d.mu.Lock()
	ln := d.listener
	d.mu.Unlock()
	if ln != nil {
		ln.Close()
	}
}

// cleanup runs on the main goroutine (Serve's exit path) to ensure it
// completes before the process exits. If Shutdown ran these on its goroutine
// (signal/RPC handler), main() could return from Serve() first, killing
// the cleanup goroutine and leaving zombie agent processes + stale files.
func (d *Daemon) cleanup() {
	slog.Info("daemon shutting down")
	// Voice jobs share the runner. Drain them before stopping sessions or
	// detaching from the supervisor.
	if d.mcpServer != nil {
		if runner, ok := d.runner.(*agent.Runner); ok {
			runner.CancelPendingStarts()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := d.mcpServer.Shutdown(ctx); err != nil {
			slog.Error("mcp server shutdown", "err", err)
		}
		cancel()
	}
	if d.voiceHook != nil {
		d.voiceHook.Stop()
	}
	if d.voiceWatchDone != nil {
		<-d.voiceWatchDone
	}
	if d.boardNoticeDone != nil {
		<-d.boardNoticeDone
	}
	if d.boardDrainDone != nil {
		<-d.boardDrainDone
	}

	// Shut down the API HTTP server if running.
	if d.apiServer != nil {
		if d.restoreBridgeUsage != nil {
			d.restoreBridgeUsage()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := d.apiServer.Shutdown(ctx); err != nil {
			slog.Error("api server shutdown", "err", err)
		}
		events.SetSink(nil)
		// The port is about to be dead: stop advertising it so a session's
		// argus-bridge mod doesn't keep sending the master token to whatever
		// else binds that port. Only if the file is still ours (takeover).
		d.mu.Lock()
		port := d.apiPort
		d.mu.Unlock()
		if port != 0 && api.RemovePortFile(filepath.Join(db.DataDir(), api.PortFileName), port) {
			slog.Info("api port file removed", "port", port)
		}
	}
	if d.boardHost != nil {
		d.boardHost.stop()
	}

	if d.graduation != nil {
		close(d.graduation.stop)
		<-d.graduation.done
	}
	if d.supClient != nil {
		// Supervisor mode: the supervisor owns the agent PTYs and MUST survive
		// this daemon's exit — that is the entire point (agents keep running
		// across a daemon bounce; P3 re-attaches them). So do NOT StopAll (it
		// would kill them) and do NOT write the bounce live-tasks file (re-attach
		// supersedes the bounce-signal replay; that's P3). Just detach the client
		// connection + its stream goroutines.
		if err := d.supClient.Close(); err != nil {
			slog.Warn("supervisor client close", "err", err)
		}
	} else {
		// In-process mode (pre-P2 path, byte-identical): persist the live session
		// set before stopping agents so hera workers detect the bounce on the next
		// daemon start (see bounce.go), then stop every agent.
		if err := writeLiveTasksFile(d.runner, db.DataDir()); err != nil {
			slog.Warn("bounce: persist live-tasks failed", "err", err)
		}
		d.runner.StopAll()
	}

	// Stop the scheduler if running.
	if d.scheduler != nil {
		d.scheduler.Stop()
	}

	// Stop the hera plan-DAG gater if running.
	if d.heraGater != nil {
		d.heraGater.Stop()
	}

	// Stop the hera recycle_coord self-service watcher if running.
	if d.heraReapNudger != nil {
		d.heraReapNudger.Stop()
	}
	if d.heraRecycleWatcher != nil {
		d.heraRecycleWatcher.Stop()
	}

	// Stop the KB indexer if running.
	if d.kbIndexer != nil {
		d.kbIndexer.Stop()
	}

	// Only clean up socket and PID files if we still own them.
	// A newer daemon may have already replaced these files — removing them
	// would break the newer daemon's stream connections.
	removeIfOwnedByPID(d.sockPath, d.pidPath, os.Getpid())

	// Release the singleton lock last, so a daemon waiting to take over only
	// proceeds once our socket/pid cleanup is done. Closing the fd releases
	// the flock; the lock file itself is intentionally left in place (flock
	// contenders must open the same inode). Process exit would release it
	// anyway, but explicit close keeps takeover fast and deterministic.
	if d.lockFile != nil {
		d.lockFile.Close() //nolint:errcheck // releasing the lock; close errors are non-actionable
		d.lockFile = nil
	}
}

// writePIDFile atomically writes the current process PID to a file.
func writePIDFile(path string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strconv.Itoa(os.Getpid())), 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// readPIDFile reads the PID from a PID file. Returns 0 if the file
// doesn't exist or can't be parsed.
func readPIDFile(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0
	}
	return pid
}

// killExistingDaemon reads the PID file and kills the existing daemon
// process if it's still alive. Waits briefly for it to exit.
func killExistingDaemon(pidPath string) {
	pid := readPIDFile(pidPath)
	if pid == 0 || pid == os.Getpid() {
		return
	}

	proc, err := os.FindProcess(pid)
	if err != nil {
		return
	}

	// Check if process is alive (signal 0 doesn't kill, just checks).
	if err := proc.Signal(syscall.Signal(0)); err != nil {
		return // process already dead
	}

	slog.Info("killing existing daemon", "pid", pid)
	_ = proc.Signal(syscall.SIGTERM)

	// Wait up to 2 seconds for it to exit.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := proc.Signal(syscall.Signal(0)); err != nil {
			return // exited
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Force kill if still alive.
	slog.Warn("force-killing daemon", "pid", pid)
	_ = proc.Signal(syscall.SIGKILL)
}

// removeIfOwnedByPID removes the socket and PID files only if the PID file
// still contains our PID. Prevents a zombie daemon from deleting a newer
// daemon's socket.
func removeIfOwnedByPID(sockPath, pidPath string, ourPID int) {
	currentPID := readPIDFile(pidPath)
	if currentPID != ourPID {
		slog.Warn("skipping file cleanup", "pidFileOwner", currentPID, "ourPID", ourPID)
		return
	}
	os.Remove(sockPath)
	os.Remove(pidPath)
}

// headlessInputFromMCP maps an MCP task_create request onto the daemon's
// headless creation input.
func headlessInputFromMCP(input mcp.TaskCreateInput) HeadlessInput {
	return HeadlessInput{
		Name:             input.Name,
		Prompt:           input.Prompt,
		Project:          input.Project,
		Backend:          input.Backend,
		Model:            input.Model,
		AutoName:         input.AutoName,
		BaseBranch:       input.BaseBranch,
		Account:          input.Account,
		InheritedAccount: input.InheritedAccount,
		SandboxOverride:  input.SandboxOverride,

		UseDefaultBackend: input.UseDefaultBackend,
	}
}

// lumiSkillDirs locates the user skills directory (read-only) and the draft
// directory the skill_save_from_task tool writes to. Drafts are not the KB and
// not a live skills directory.
func lumiSkillDirs() mcp.LumiSkillDirs {
	home, err := os.UserHomeDir()
	if err != nil {
		return mcp.LumiSkillDirs{}
	}
	return mcp.LumiSkillDirs{
		User:   filepath.Join(home, ".claude", "skills"),
		Drafts: filepath.Join(home, ".argus", "skill-drafts"),
	}
}
