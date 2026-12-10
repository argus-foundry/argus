package agent

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/events"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// pendingRestart holds the state needed to restart a session after
// KickRerender or Recycle stops it. Stored under Runner.mu. The entry stays
// in the map until its successor is published (so HasPendingRestart / Running
// surface "still alive" during the BuildCmd gap).
//
// resume distinguishes the two callers: KickRerender always sets true (the
// agent re-emits its full conversation at the new PTY width via --resume);
// Recycle always sets false (a fresh, empty-context session — the whole
// point of a recycle — via --session-id or no session flag at all,
// depending on whether task.SessionID was cleared by the caller).
type pendingRestart struct {
	task        *model.Task
	cfg         config.Config
	rows        uint16
	cols        uint16
	resume      bool
	outgoingPID int
	finalizing  bool
}

// Runner manages multiple agent sessions keyed by task ID.
type Runner struct {
	residentWorker   ResidentWorkerIdentity
	launchRouter     *LaunchRouter
	launchRefresh    func()
	mu               sync.Mutex
	mcpPort          int
	sessions         map[string]*Session
	stopped          map[string]bool // tracks task IDs where Stop was explicitly called
	pendingRestart   map[string]*pendingRestart
	onFinish         func(taskID string, err error, stopped bool, lastOutput []byte)
	onRestartStarted func(taskID string, outgoingPID, successorPID int)

	// needsInput is the set of task IDs the daemon's idle/needs-input watcher
	// last flagged as blocked waiting on user input (the red ? in the TUI).
	// The watcher (internal/api/push.go) owns the detection; the API reads it
	// back to publish per-task needs_input over /api/tasks. Guarded by mu.
	needsInput map[string]bool

	// shutdownCtx is cancelled by StopAll so any long-running pre-launch
	// work (e.g. ollama prelaunch on cold qwen3:32b load — up to 5 min)
	// unblocks promptly when the daemon receives SIGTERM. Without this,
	// a graceful shutdown would wait out the full prelaunch budget.
	shutdownCtx    context.Context
	shutdownCancel context.CancelFunc
	launchesClosed bool // guarded by mu
}

// SetMCPPort updates the listener port used by future task launches.
func (r *Runner) SetMCPPort(port int) {
	r.mu.Lock()
	r.mcpPort = port
	r.mu.Unlock()
}

// OnRestartStarted registers the session owner's callback before launches.
// The runner calls it before it begins observing the successor's exit.
func (r *Runner) OnRestartStarted(fn func(taskID string, outgoingPID, successorPID int)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onRestartStarted = fn
}

// NewRunner creates a Runner. The onFinish callback is called (in a goroutine)
// when any managed session's process exits. lastOutput contains the final ring
// buffer contents so callers can display error messages after the session is gone.
func NewRunner(onFinish func(taskID string, err error, stopped bool, lastOutput []byte), identity ...ResidentWorkerIdentity) *Runner {
	ctx, cancel := context.WithCancel(context.Background())
	r := &Runner{
		sessions:       make(map[string]*Session),
		stopped:        make(map[string]bool),
		pendingRestart: make(map[string]*pendingRestart),
		needsInput:     make(map[string]bool),
		onFinish:       onFinish,
		shutdownCtx:    ctx,
		shutdownCancel: cancel,
	}
	if len(identity) > 0 {
		r.residentWorker = identity[0]
	}
	return r
}

// SetLaunchRouter is called by the PTY owner before it serves requests.
func (r *Runner) SetLaunchRouter(router *LaunchRouter) { r.launchRouter = router }

// SetLaunchRefresh installs the daemon's bounded, debounced freshness hook.
func (r *Runner) SetLaunchRefresh(refresh func()) { r.launchRefresh = refresh }

// PollLaunchAuth warms previews on the process that actually owns the PTY.
func (r *Runner) PollLaunchAuth(configFn func() config.Config, done <-chan struct{}) {
	if r.launchRouter == nil {
		return
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		r.launchRouter.RefreshLaunchAuth(r.shutdownCtx, configFn())
		select {
		case <-done:
			return
		case <-ticker.C:
		}
	}
}

// Start launches a new agent session for the given task.
// rows and cols set the initial PTY size (falls back to 80x24 if zero).
// If resume is true, the agent reconnects to an existing conversation via --resume.
// Returns an error if a session already exists for this task.
func (r *Runner) Start(task *model.Task, cfg config.Config, rows, cols uint16, resume bool) (SessionHandle, error) {
	return r.start(task, cfg, rows, cols, resume, nil)
}

func (r *Runner) start(task *model.Task, cfg config.Config, rows, cols uint16, resume bool, restart *pendingRestart) (SessionHandle, error) {
	if _, err := residentWorkerPreflight(task, cfg, r.residentWorker); err != nil {
		return nil, err
	}
	// Reserve the slot under the lock to prevent TOCTOU races: two concurrent
	// Start() calls for the same task ID could both pass an exists-check and
	// overwrite each other, leaking PTY fds and sandbox cleanup closures.
	r.mu.Lock()
	if r.launchesClosed {
		r.mu.Unlock()
		return nil, context.Canceled
	}
	if r.pendingRestart[task.ID] != restart {
		r.mu.Unlock()
		return nil, ErrSessionStarting
	}
	if session, exists := r.sessions[task.ID]; exists {
		unavailable := session == nil || r.stopped[task.ID] || !session.Alive()
		r.mu.Unlock()
		if unavailable {
			return nil, ErrSessionStarting
		}
		return nil, fmt.Errorf("session already exists for task %s", task.ID)
	}
	// Place a nil sentinel so concurrent callers see the reservation.
	r.sessions[task.ID] = nil
	if r.mcpPort != 0 {
		cfg.MCPPort = r.mcpPort
	}
	r.mu.Unlock()

	// On failure, remove the reservation.
	cleanup := func() {
		r.mu.Lock()
		if r.sessions[task.ID] == nil {
			delete(r.sessions, task.ID)
		}
		r.mu.Unlock()
	}

	slog.Info("runner.Start", "task", task.ID, "session", task.SessionID, "resume", resume, "pty", fmt.Sprintf("%dx%d", cols, rows), "dir", task.Worktree)

	if resume {
		// A missing transcript can still have detached workers. Reap using
		// the original ID before recovery replaces it with a fresh one.
		reapBackgroundSessionForResume(task, cfg)
	}
	resume, err := prepareResume(task, cfg, resume)
	if err != nil {
		cleanup()
		return nil, err
	}

	if !resume && r.launchRefresh != nil && UsesLaunchPolicy(task, cfg) && task.Model == "" {
		r.launchRefresh()
	}
	routed, finishRoute, err := r.launchRouter.prepare(r.shutdownCtx, task, cfg, resume)
	if err != nil {
		cleanup()
		return nil, err
	}
	// Record failure before freeing the slot and record success before the
	// exit watcher or a new launch can observe this session.
	fail := func() { finishRoute(false); cleanup() }
	var preflight launchPreflight
	cmd, sandboxCleanup, err := buildLaunchCmd(task, cfg, resume, &preflight, routed, r.residentWorker)
	if err != nil {
		slog.Error("runner.Start: BuildCmd failed", "task", task.ID, "err", err)
		fail()
		return nil, err
	}
	// Run prelaunch against the exact selection used by buildCmd. Re-resolving
	// here could warm a different model if a profile changed during startup.
	if routed == nil {
		err = ensurePrelaunchFn(r.shutdownCtx, task, cfg, preflight)
	}
	if err == nil {
		r.mu.Lock()
		launchesClosed := r.launchesClosed
		r.mu.Unlock()
		if launchesClosed {
			err = context.Canceled
		} else {
			err = r.shutdownCtx.Err()
		}
	}
	if err != nil {
		slog.Error("runner.Start: prelaunch aborted", "task", task.ID, "err", err)
		if sandboxCleanup != nil {
			sandboxCleanup()
		}
		fail()
		return nil, err
	}
	slog.Info("runner.Start", "cmd", cmd.Args, "dir", cmd.Dir)

	sess, err := StartSession(task.ID, cmd, rows, cols)
	if err != nil {
		slog.Error("runner.Start: StartSession failed", "task", task.ID, "err", err)
		if sandboxCleanup != nil {
			sandboxCleanup()
		}
		fail()
		return nil, err
	}

	finishRoute(true)
	slog.Info("runner.Start: OK", "task", task.ID, "pid", sess.PID())

	r.mu.Lock()
	if r.launchesClosed {
		delete(r.sessions, task.ID)
		r.mu.Unlock()
		_ = sess.Stop()
		if sandboxCleanup != nil {
			sandboxCleanup()
		}
		return nil, context.Canceled
	}
	r.sessions[task.ID] = sess
	onRestartStarted := r.onRestartStarted
	if restart != nil {
		// The successor's exit belongs to it even if it happens immediately.
		delete(r.pendingRestart, task.ID)
	}
	r.mu.Unlock()

	if restart != nil && onRestartStarted != nil {
		onRestartStarted(task.ID, restart.outgoingPID, sess.PID())
	}
	events.Emit(model.EventTypeSessionStarted, task.ID, map[string]any{
		"pid":    sess.PID(),
		"resume": resume,
	})

	// Watch for process exit. The onFinish callback is fired while the
	// session is still in the map so consumers (e.g., daemon exit info
	// cache) are populated before the session becomes invisible to Get().
	// The callback runs OUTSIDE the lock to avoid deadlocking if it
	// re-enters the runner (e.g., HasSession).
	go func() {
		<-sess.Done()
		slog.Info("runner: process exited", "task", task.ID, "pid", sess.PID())
		// Clean up sandbox config temp file
		if sandboxCleanup != nil {
			sandboxCleanup()
		}
		// Capture last output before removing the session so callers
		// can display error messages after the session is gone.
		// sess.Done() blocks on readLoop draining, so the ring buffer
		// is guaranteed to hold every byte the PTY produced.
		lastOutput := sess.RecentOutput()
		exitErr := sess.Err()

		r.mu.Lock()
		wasStopped := r.stopped[task.ID]
		delete(r.stopped, task.ID)
		r.mu.Unlock()

		slog.Info("runner: exit details", "task", task.ID, "err", exitErr, "stopped", wasStopped, "lastOutputBytes", len(lastOutput))

		// Fire callback while session is still in the map. The daemon's
		// onFinish checks HasPendingRestart and skips the DB transition to
		// InReview when a kick-restart is in flight, so the row stays
		// InProgress through the restart.
		if r.onFinish != nil {
			r.onFinish(task.ID, exitErr, wasStopped, lastOutput)
		}

		// The pending entry reserves the slot until Start publishes a successor
		// or this outgoing process has reported the launch failure.
		r.mu.Lock()
		pending := r.pendingRestart[task.ID]
		// A late legacy StopScoped may have marked the dead session
		// during onFinish. The replacement must own a clean stop state.
		delete(r.stopped, task.ID)
		delete(r.sessions, task.ID)
		r.mu.Unlock()

		if pending != nil {
			slog.Info("runner: restarting after kick", "task", task.ID, "cols", pending.cols, "rows", pending.rows, "resume", pending.resume)
			_, rerr := r.start(pending.task, pending.cfg, pending.rows, pending.cols, pending.resume, pending)
			if rerr != nil {
				r.mu.Lock()
				// Keep admission closed while publishing the failure, while
				// reporting that the owner no longer has a pending launch.
				pending.finalizing = true
				r.mu.Unlock()
				// Restart failed. The daemon's onFinish skipped the DB
				// transition expecting a successful resume; without recovery
				// the row stays InProgress with no live session. Re-fire
				// onFinish — pendingRestart is now cleared so the daemon
				// runs the normal exit path (DB transition to InReview).
				slog.Error("runner: restart after kick failed, falling back to exit transition", "task", task.ID, "err", rerr)
				if r.onFinish != nil {
					r.onFinish(task.ID, rerr, true, lastOutput)
				}
				r.mu.Lock()
				delete(r.pendingRestart, task.ID)
				r.mu.Unlock()
			}
		}
	}()

	return sess, nil
}

// StartOrReattach returns the live session for task.ID if one already exists,
// otherwise behaves like Start. The reattached bool reports whether the
// returned handle is an existing live session (true) or a newly spawned one
// (false).
//
// Callers should treat reattached=true as a signal that the persisted task
// status drifted out of sync with the runner (e.g. a row was flipped to
// Pending while the daemon kept the PTY alive) and re-sync any state they
// own. Without this, calling Start directly on a desynced task returns
// "session already exists for task X".
func (r *Runner) StartOrReattach(task *model.Task, cfg config.Config, rows, cols uint16, resume bool) (SessionHandle, bool, error) {
	if sess, err := r.attachableSession(task.ID); err != nil || sess != nil {
		return sess, sess != nil, err
	}
	h, err := r.Start(task, cfg, rows, cols, resume)
	return h, false, err
}

func (r *Runner) attachableSession(taskID string) (SessionHandle, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	sess, reserved := r.sessions[taskID]
	if r.pendingRestart[taskID] != nil || (reserved && (sess == nil || r.stopped[taskID] || !sess.Alive())) {
		return nil, ErrSessionStarting
	}
	if sess == nil {
		return nil, nil
	}
	return sess, nil
}

// Get returns the session for a task, or nil if not found.
// Returns nil for reserved-but-not-yet-started slots (nil sentinel).
func (r *Runner) Get(taskID string) SessionHandle {
	r.mu.Lock()
	defer r.mu.Unlock()
	sess := r.sessions[taskID]
	if sess == nil {
		return nil
	}
	return sess
}

// StartRegistrationWait bounds GetStarting's wait for an in-flight start to
// publish its session. It MUST stay below the daemon client's rpcTimeout (2s):
// a server-side wait that outlasts the client deadline yields ErrRPCTimeout
// plus a leaked server goroutine, and the next input batch can race it.
// daemon/client pins this relationship in a test.
const StartRegistrationWait = 1500 * time.Millisecond

// GetStarting is Get that rides out the start gap: while a Start is reserved
// (nil sentinel) or a kick-restart is queued (pendingRestart) but the session
// is not yet published, it waits (bounded by StartRegistrationWait) instead of
// reporting "no session". Runner.Start execs the process before registering it,
// so input or a resize landing in that window would otherwise be dropped.
// Returns nil when no start is in flight or the wait elapses.
func (r *Runner) GetStarting(taskID string) SessionHandle {
	deadline := time.Now().Add(StartRegistrationWait)
	for {
		r.mu.Lock()
		sess, reserved := r.sessions[taskID]
		starting := reserved || r.pendingRestart[taskID] != nil
		r.mu.Unlock()
		if sess != nil {
			return sess
		}
		if !starting || time.Now().After(deadline) {
			return nil
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Attach connects stdin/stdout to a running session's PTY.
// Blocks until detach or process exit.
func (r *Runner) Attach(taskID string, stdin io.Reader, stdout io.Writer) error {
	sess := r.getSession(taskID)
	if sess == nil {
		return ErrSessionNotFound
	}
	return sess.Attach(stdin, stdout)
}

// Detach disconnects from a running session without stopping it.
func (r *Runner) Detach(taskID string) {
	if sess := r.getSession(taskID); sess != nil {
		sess.Detach()
	}
}

// getSession returns the concrete *Session for internal use (e.g., Attach/Detach).
func (r *Runner) getSession(taskID string) *Session {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sessions[taskID]
}

// KickRerender stops a live session and queues a restart at the supplied
// dimensions. The restart fires from the exit goroutine in Start once the
// stopped session's process actually exits, with resume=true so the agent
// re-emits the entire conversation at the new PTY width via --session-id.
//
// The caller is responsible for evaluating the predicate (idle, has session
// ID, width delta exceeds margin) — KickRerender itself only enforces:
//   - a live session exists for the task
//   - no kick is already pending for this task
//   - the backend's recorded conversation has a resumable transcript
//
// Returns ErrSessionNotFound if no live session, or an error if a kick is
// already pending. Stop failures propagate as-is.
func (r *Runner) KickRerender(task *model.Task, cfg config.Config, rows, cols uint16) error {
	return r.kickRerender(task, cfg, rows, cols, false, StopAgentOnly, 0)
}

// KickRevive is an explicit operator recovery, allowed to restart an unsaved
// live session fresh. Automatic width repair never selects this path.
func KickRevive(r SessionRunner, task *model.Task, cfg config.Config, rows, cols uint16) error {
	if revive, ok := r.(interface {
		Revive(*model.Task, config.Config, uint16, uint16) error
	}); ok {
		return revive.Revive(task, cfg, rows, cols)
	}
	return r.KickRerender(task, cfg, rows, cols)
}

func (r *Runner) Revive(task *model.Task, cfg config.Config, rows, cols uint16) error {
	return r.kickRerender(task, cfg, rows, cols, true, StopAgentOnly, 0)
}

// KickWidthRerender is only for guarded width repair; session switches and
// revive keep KickRerender's non-escalating shutdown contract.
func (r *Runner) KickWidthRerender(task *model.Task, cfg config.Config, rows, cols uint16) error {
	return r.kickRerender(task, cfg, rows, cols, false, StopRerender, 0)
}

// KickWidthRerenderForPID requests width repair for a specific process. The
// session owner checks its PID when it claims the PTY for restart.
func KickWidthRerenderForPID(r SessionRunner, task *model.Task, cfg config.Config, rows, cols uint16, expectedPID int) error {
	if owner, ok := r.(interface {
		KickWidthRerenderForPID(*model.Task, config.Config, uint16, uint16, int) error
	}); ok && expectedPID > 0 {
		return owner.KickWidthRerenderForPID(task, cfg, rows, cols, expectedPID)
	}
	return ErrSessionCoordinationUnsupported
}

func (r *Runner) KickWidthRerenderForPID(task *model.Task, cfg config.Config, rows, cols uint16, expectedPID int) error {
	if expectedPID <= 0 {
		return ErrSessionNotFound
	}
	return r.kickRerender(task, cfg, rows, cols, false, StopRerender, expectedPID)
}

func (r *Runner) kickRerender(task *model.Task, cfg config.Config, rows, cols uint16, revive bool, scope StopScope, expectedPID int) error {
	if task == nil {
		return fmt.Errorf("nil task")
	}
	if _, err := residentWorkerPreflight(task, cfg, r.residentWorker); err != nil {
		return err
	}
	if r.Get(task.ID) == nil {
		return ErrSessionNotFound
	}
	restartTask := *task
	resume := true
	if revive {
		resume, _ = prepareResume(&restartTask, cfg, true)
	} else if available, err := ResumableSessionAvailable(task, cfg); err != nil || !available {
		uxlog.Log("[rerender] deferred task=%s session=%s: transcript unavailable err=%v", task.ID, task.SessionID, err)
		slog.Warn("[rerender] deferred: transcript unavailable", "task", task.ID, "session", task.SessionID, "error", err)
		return fmt.Errorf("rerender deferred: %w", ErrResumeUnavailable)
	}
	r.mu.Lock()
	sess := r.sessions[task.ID]
	if sess == nil || (expectedPID > 0 && sess.PID() != expectedPID) {
		r.mu.Unlock()
		return ErrSessionNotFound
	}
	if _, exists := r.pendingRestart[task.ID]; exists {
		r.mu.Unlock()
		if expectedPID > 0 {
			return ErrSessionStarting
		}
		return fmt.Errorf("kick already pending for task %s", task.ID)
	}
	if r.stopped[task.ID] || !sess.Alive() {
		r.mu.Unlock()
		if expectedPID > 0 {
			return ErrSessionStarting
		}
		return ErrSessionNotFound
	}
	oldID := task.SessionID
	// Publish a recovered ID only after reserving the pending restart.
	task.SessionID = restartTask.SessionID
	r.pendingRestart[task.ID] = &pendingRestart{
		task:        task,
		cfg:         cfg,
		rows:        rows,
		cols:        cols,
		resume:      resume,
		outgoingPID: sess.PID(),
	}
	r.stopped[task.ID] = true
	r.mu.Unlock()

	slog.Info("runner.KickRerender", "task", task.ID, "cols", cols, "rows", rows)
	if err := sess.StopScoped(scope); err != nil {
		// Stop failed — back out the pending entry so a future kick can run.
		r.mu.Lock()
		delete(r.pendingRestart, task.ID)
		delete(r.stopped, task.ID)
		task.SessionID = oldID
		r.mu.Unlock()
		return err
	}
	return nil
}

// Recycle stops a live session and queues a same-task restart with
// resume=false — a fresh, empty-context session rather than a re-emitted
// conversation, unlike KickRerender's resume=true. Used by recycle_coord
// (add-coordinator-context-management D5) for both the self-service and
// human-forced trigger paths; callers own the idle-wait gating (see
// hera.RecycleCoord) — once called, Recycle itself acts immediately, mirroring
// KickRerender's unconditional-once-invoked contract.
//
// The caller MUST clear task.SessionID (and persist that clear) before
// calling Recycle: BuildCmd's non-resume branch pins any non-empty SessionID
// via --session-id, and a stale (already-used) UUID there would collide
// rather than mint a fresh session. The caller is also responsible for
// setting task.Prompt to the desired seed prompt (see
// hera.BuildRecycleSeedPrompt) — BuildCmd feeds task.Prompt as the new
// session's opening message.
//
// Returns ErrSessionNotFound if no live session exists for the task, or an
// error if a kick/recycle is already pending. Stop failures propagate as-is.
func (r *Runner) Recycle(task *model.Task, cfg config.Config, rows, cols uint16) error {
	if task == nil {
		return fmt.Errorf("nil task")
	}
	if _, err := residentWorkerPreflight(task, cfg, r.residentWorker); err != nil {
		return err
	}
	r.mu.Lock()
	sess := r.sessions[task.ID]
	if sess == nil {
		r.mu.Unlock()
		return ErrSessionNotFound
	}
	if _, exists := r.pendingRestart[task.ID]; exists {
		r.mu.Unlock()
		return fmt.Errorf("restart already pending for task %s", task.ID)
	}
	if r.stopped[task.ID] || !sess.Alive() {
		r.mu.Unlock()
		return ErrSessionNotFound
	}
	r.pendingRestart[task.ID] = &pendingRestart{
		task:        task,
		cfg:         cfg,
		rows:        rows,
		cols:        cols,
		outgoingPID: sess.PID(),
	}
	r.stopped[task.ID] = true
	r.mu.Unlock()

	slog.Info("runner.Recycle", "task", task.ID)
	if err := sess.StopScoped(StopAgentOnly); err != nil {
		// Stop failed — back out the pending entry so a future recycle can run.
		r.mu.Lock()
		delete(r.pendingRestart, task.ID)
		delete(r.stopped, task.ID)
		r.mu.Unlock()
		return err
	}
	return nil
}

// HasPendingRestart reports whether a kick-restart is queued for the task.
// Callers (notably the daemon's onFinish) use this to decide whether to skip
// terminal-status transitions while a session is being restarted in place.
func (r *Runner) HasPendingRestart(taskID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	restart := r.pendingRestart[taskID]
	return restart != nil && !restart.finalizing
}

// ObserveSessionLaunch snapshots the owner slot and its launch state together.
// A failed restart still fences admission while reporting a retired process.
func (r *Runner) ObserveSessionLaunch(taskID string) (sess *Session, starting bool, predecessor int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	sess, reserved := r.sessions[taskID]
	if restart := r.pendingRestart[taskID]; sess == nil && restart != nil {
		return nil, !restart.finalizing, restart.outgoingPID
	}
	return sess, reserved && sess == nil, 0
}

// SetSessionForTest injects a live *Session into the runner's map without
// going through Start (which needs a backend command + worktree). Tests use it
// to drive watcher / notify paths against a real PTY session (e.g. exec sleep)
// whose WriteInput / LastInput / LastUserInput timestamps they control.
func (r *Runner) SetSessionForTest(taskID string, sess *Session) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sessions[taskID] = sess
}

// SetPendingRestartForTest injects a pendingRestart entry without going
// through the full Stop+exit-goroutine dance. Tests use this to exercise code
// paths that consult HasPendingRestart / PendingRestartIDs without depending
// on real PTY timing.
func (r *Runner) SetPendingRestartForTest(taskID string, pending bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if pending {
		r.pendingRestart[taskID] = &pendingRestart{}
	} else {
		delete(r.pendingRestart, taskID)
	}
}

// PendingRestartIDs returns the task IDs that have a queued kick-restart but
// no live session in the runner. Used by the daemon's ListSessions RPC to
// surface synthetic "alive" entries during the kick gap so daemon-client
// reconcilers don't false-Complete the task.
func (r *Runner) PendingRestartIDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pendingRestartIDsLocked()
}

func (r *Runner) pendingRestartIDsLocked() []string {
	out := make([]string, 0, len(r.pendingRestart))
	for id := range r.pendingRestart {
		if sess := r.sessions[id]; sess == nil || !sess.Alive() {
			out = append(out, id)
		}
	}
	return out
}

// Stop is StopScoped(taskID, StopTree).
func (r *Runner) Stop(taskID string) error { return r.StopScoped(taskID, StopTree) }

// StopScoped stops a running session with the given scope (see StopScope).
func (r *Runner) StopScoped(taskID string, scope StopScope) error {
	return r.stopScoped(taskID, scope, false, 0)
}

func (r *Runner) StopSettled(taskID string) error {
	return r.stopScoped(taskID, StopTree, true, 0)
}

// StopTreeForPID claims a settled session for reclaim while checking its PID.
func (r *Runner) StopTreeForPID(taskID string, expectedPID int) error {
	if expectedPID <= 0 {
		return ErrSessionNotFound
	}
	return r.stopScoped(taskID, StopTree, true, expectedPID)
}

// CheckReclaimSessionRetired verifies that the task has no PTY or reserved slot.
func (r *Runner) CheckReclaimSessionRetired(taskID string) error {
	sess, err := r.attachableSession(taskID)
	if err == nil && sess != nil {
		return ErrSessionStarting
	}
	return err
}

func (r *Runner) stopScoped(taskID string, scope StopScope, settled bool, expectedPID int) error {
	r.mu.Lock()
	sess, reserved := r.sessions[taskID]
	if settled && (r.pendingRestart[taskID] != nil || (reserved && sess == nil)) {
		r.mu.Unlock()
		return ErrSessionStarting
	}
	if sess == nil || (settled && !sess.Alive()) {
		r.mu.Unlock()
		return ErrSessionNotFound
	}
	if expectedPID > 0 {
		if sess.PID() != expectedPID {
			r.mu.Unlock()
			return ErrSessionNotFound
		}
		if r.stopped[taskID] {
			r.mu.Unlock()
			return ErrSessionStarting
		}
	}
	r.stopped[taskID] = true
	r.mu.Unlock()
	slog.Info("runner.Stop", "task", taskID, "pid", sess.PID(), "scope", scope.String())
	err := sess.stopScoped(scope, expectedPID == 0)
	if err != nil {
		r.mu.Lock()
		if r.sessions[taskID] == sess && r.pendingRestart[taskID] == nil {
			delete(r.stopped, taskID)
		}
		r.mu.Unlock()
	}
	if expectedPID == 0 {
		// Ordinary stops also clean up detached Claude sessions in the worktree.
		// A PID-scoped stop cannot certify ownership of these sessions.
		go reapOrphanedClaudeSessions(taskID, sess.WorkDir(), sess.claudeConfigDir())
	}
	return err
}

// CancelPendingStarts closes launch admission for daemon teardown and
// cancels prelaunch before the daemon drains asynchronous callers.
func (r *Runner) CancelPendingStarts() {
	r.mu.Lock()
	r.launchesClosed = true
	r.mu.Unlock()
	r.shutdownCancel()
}

// StopAll terminates all running sessions.
func (r *Runner) StopAll() {
	r.shutdownCancel()

	r.mu.Lock()
	ids := make([]string, 0, len(r.sessions))
	for id := range r.sessions {
		ids = append(ids, id)
	}
	r.mu.Unlock()

	slog.Info("runner.StopAll", "sessions", len(ids))
	for _, id := range ids {
		r.Stop(id)
	}
}

// Running returns the task IDs of all active sessions, including tasks whose
// session is between exit and a queued kick-restart (HasPendingRestart). Skips
// nil-sentinel entries (reserved-but-not-yet-started slots). The
// pending-restart inclusion keeps the API's idle reporting consistent with
// SessionStatus.Alive during the kick gap — without it, the SPA would treat
// the task as idle and skip reattaching to the new session.
func (r *Runner) Running() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]string, 0, len(r.sessions)+len(r.pendingRestart))
	for id, sess := range r.sessions {
		if sess != nil {
			ids = append(ids, id)
		}
	}
	for id := range r.pendingRestart {
		if r.sessions[id] == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// Idle returns the task IDs of sessions that are alive but waiting for input.
// Pending-restart tasks are NOT idle — they are mid-restart and the new agent
// is about to start emitting output. Skips nil-sentinel entries.
func (r *Runner) Idle() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var ids []string
	for id, sess := range r.sessions {
		if sess != nil && sess.IsIdle() && r.pendingRestart[id] == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// WorkDir returns the effective working directory for a task's session.
// Returns empty string if no session exists.
func (r *Runner) WorkDir(taskID string) string {
	if sess := r.Get(taskID); sess != nil {
		return sess.WorkDir()
	}
	return ""
}

// Sessions returns a snapshot of all active sessions keyed by task ID.
// Used by the daemon's ListSessions RPC to avoid per-session Get() calls.
// Skips nil-sentinel entries (reserved-but-not-yet-started slots).
func (r *Runner) Sessions() map[string]*Session {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sessionsLocked()
}

// SessionsAndPendingLaunches snapshots handles and launch reservations at
// once so a successor publishing mid-listing cannot disappear from both.
func (r *Runner) SessionsAndPendingLaunches() (map[string]*Session, map[string]int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	sessions := r.sessionsLocked()
	pending := make(map[string]int)
	for _, id := range r.pendingRestartIDsLocked() {
		delete(sessions, id)
		pending[id] = r.pendingRestart[id].outgoingPID
	}
	for id, sess := range r.sessions {
		if sess == nil && r.pendingRestart[id] == nil {
			pending[id] = 0
		}
	}
	return sessions, pending
}

func (r *Runner) sessionsLocked() map[string]*Session {
	out := make(map[string]*Session, len(r.sessions))
	for id, sess := range r.sessions {
		if sess != nil {
			out[id] = sess
		}
	}
	return out
}

// RunningAndIdle returns the task IDs of all active sessions and of idle
// sessions in a single pass under one lock acquisition. Tasks with a queued
// kick-restart (HasPendingRestart) are reported as running but never idle —
// keeps the SPA's reattach gate (`status==='in_progress' && !task.idle`) live
// across the kick gap so it picks up the resumed session.
func (r *Runner) RunningAndIdle() (running, idle []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	running = make([]string, 0, len(r.sessions)+len(r.pendingRestart))
	for id, sess := range r.sessions {
		if sess == nil {
			continue
		}
		running = append(running, id)
		if sess.IsIdle() && r.pendingRestart[id] == nil {
			idle = append(idle, id)
		}
	}
	for id := range r.pendingRestart {
		if r.sessions[id] == nil {
			running = append(running, id)
		}
	}
	return running, idle
}

// SetNeedsInputIDs replaces the runner's needs-input set with ids. Called by
// the daemon's idle/needs-input watcher each tick; the set is the
// daemon-authoritative source for /api/tasks' per-task needs_input flag, so
// the signal is correct with no TUI attached. Passing an empty/nil slice
// clears the set.
func (r *Runner) SetNeedsInputIDs(ids []string) {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	r.mu.Lock()
	r.needsInput = set
	r.mu.Unlock()
}

// NeedsInput reports whether the watcher last flagged taskID as blocked
// waiting on user input.
func (r *Runner) NeedsInput(taskID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.needsInput[taskID]
}

// NeedsInputIDs returns a snapshot of the task IDs currently flagged as
// blocked waiting on user input.
func (r *Runner) NeedsInputIDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.needsInput))
	for id := range r.needsInput {
		out = append(out, id)
	}
	return out
}

// HasSession returns true if a session exists for the task.
func (r *Runner) HasSession(taskID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.sessions[taskID]
	return ok
}
