package daemon

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
)

// streamPendingRestartWaitInterval is how often handleStream checks whether
// a kick-restart's new session has appeared while waiting at the gap.
const streamPendingRestartWaitInterval = 50 * time.Millisecond

// streamPendingRestartMaxWait is the upper bound on how long handleStream
// will block waiting for a kick-restart's new session to appear before giving
// up. Tuned to comfortably cover sandboxed Claude/Codex cold starts (~1-3s)
// without making truly-dead sessions linger.
const streamPendingRestartMaxWait = 10 * time.Second

// exitInfoCacheMaxWait bounds how long handleStream waits, after observing
// sess.Done(), for the runner's exit goroutine to cache the ExitInfo before it
// returns (and the conn closes, signalling EOF to the stream client). See
// awaitExitInfoCached / the #707 race note in handleStream. Generous because
// onFinish runs promptly after Done(); the bound is only a liveness backstop.
const exitInfoCacheMaxWait = 5 * time.Second

// exitInfoCachePollInterval is how often awaitExitInfoCached re-checks the cache.
const exitInfoCachePollInterval = 2 * time.Millisecond

// Keep a short chain of retired processes while both stream hops reconnect.
// The age limit also covers a cold backend prelaunch before a managed restart.
const (
	retainedExitCount = 8
	retainedExitTTL   = 10 * time.Minute
)

// sessionCore is the reusable session-serving substrate: the agent.Runner, the
// per-task stream-conn registry, the brief exit-info cache, and the R/S stream
// handler + session-scoped JSON-RPC methods. It is the seam the daemon mounts
// today and the session-supervisor (P1) mounts tomorrow — see
// context/plans/session-supervisor.md. Both `*Daemon` and `*RPCService` embed
// a *sessionCore so every existing `d.runner`/`d.mu`/`d.streams`/`d.exitInfos`
// call site and every session RPC method (Daemon.StartSession, …) resolves via
// promotion, keeping behavior byte-identical.
//
// The mounting process injects the runner — so it owns the onFinish wiring (DB
// status flips, session-ID recapture, events for the daemon; just exit caching
// for the supervisor) — and the shutdown `done` channel. The core never touches
// the DB; it is pure PTY/session plumbing.
type sessionCore struct {
	// runner is the session backend, typed as the agent.SessionRunner interface
	// (not concrete *agent.Runner) so the SAME core serves two backends without
	// any handler knowing which: the daemon/supervisor mount an in-process
	// *agent.Runner (supervisor OFF, or the supervisor itself), while a daemon in
	// supervisor-ON mode mounts a supervisor-client *client.Client. Both satisfy
	// SessionRunner. Behavior under an in-process runner is byte-identical to
	// pre-P2 — interface dispatch resolves to the exact same methods.
	runner agent.SessionRunner
	cfgFn  func() config.Config
	done   <-chan struct{}
	// The daemon still owns DB status while its in-process exit callback runs.
	keepFinalizingInList bool

	mu      sync.Mutex
	streams map[string][]boundStream // taskID → connected stream clients
	// exitInfos is taskID → cached exit entry (brief). One struct per task keeps
	// the info, its producing session and its write generation in lockstep under
	// c.mu: an overwrite replaces all of them at once, so a stale owner can never
	// pair with a fresh ExitInfo.
	exitInfos map[string]exitEntry
	// PID-scoped readers can follow a restart even if its successor already
	// exited. Legacy readers still consume only the task's latest exit.
	recentExits map[string][]exitEntry
	exitGen     uint64 // bumped on every exit write; entries carry the value they were written at
}

type boundStream struct {
	conn net.Conn
	pid  int
}

// rawSessionLister is the in-process runner's listing surface: it returns live
// *agent.Session handles. *agent.Runner satisfies it; a supervisor-client does
// not (it has no local sessions to iterate).
type rawSessionLister interface {
	SessionsAndPendingLaunches() (map[string]*agent.Session, map[string]int)
}

// sessionInfoLister is the supervisor-client's listing surface: it relays the
// already-built SessionInfo (synthetic pending-restart entries included) from
// the supervisor, because the daemon cannot iterate the supervisor's in-process
// sessions. *client.Client satisfies it via ListSessionInfoChecked.
type sessionInfoLister interface {
	ListSessionInfoChecked() ([]SessionInfo, error)
}

// sessionProber is the supervisor-client's checked single-session probe.
// SessionHandle lookup (runner.Get) folds "the supervisor RPC failed" into nil,
// which SessionStatus would then publish as Alive=false — a false death
// verdict right after a daemon restart. *client.Client satisfies this via
// ProbeSession so a failed probe can surface as an error instead.
type sessionProber interface {
	ProbeSession(taskID string) (SessionInfo, error)
}

// newSessionCore wires a runner, a config accessor, and a shutdown channel into
// the session-serving substrate. The maps are owned here; the caller retains
// ownership of the runner (so it controls onFinish) and the done channel.
func newSessionCore(runner agent.SessionRunner, cfgFn func() config.Config, done <-chan struct{}) *sessionCore {
	return &sessionCore{
		runner:      runner,
		cfgFn:       cfgFn,
		done:        done,
		streams:     make(map[string][]boundStream),
		exitInfos:   make(map[string]exitEntry),
		recentExits: make(map[string][]exitEntry),
	}
}

// exitEntry is one cached ExitInfo plus the identity needed to tell whose it is.
type exitEntry struct {
	info ExitInfo
	// owner is the session that produced the entry, when the producer knew it.
	// nil = unknown (relay-sourced without a handle, or a restart-failure
	// re-fire after the session left the runner's map).
	owner agent.SessionHandle
	// gen is the exitGen value the entry was written at.
	gen uint64
	// consumed marks an entry already handed out to a legacy reader.
	consumed bool
}

// recordExitLocked records the exit for both legacy and PID-scoped readers.
// The caller must hold c.mu.
func (c *sessionCore) recordExitLocked(taskID string, ei ExitInfo, owner agent.SessionHandle) {
	c.exitInfos[taskID] = c.cacheExitLocked(taskID, ei, owner)
}

func (c *sessionCore) cacheExitLocked(taskID string, ei ExitInfo, owner agent.SessionHandle) exitEntry {
	c.exitGen++
	entry := exitEntry{info: ei, owner: owner, gen: c.exitGen}
	if ei.PID > 0 {
		history := slices.DeleteFunc(c.recentExits[taskID], func(older exitEntry) bool {
			return older.info.PID == ei.PID
		})
		if len(history) == retainedExitCount {
			history = slices.Delete(history, 0, 1)
		}
		c.recentExits[taskID] = append(history, exitEntry{info: ei, gen: entry.gen})
	}
	gen := entry.gen
	time.AfterFunc(retainedExitTTL, func() { c.expireExit(taskID, gen) })
	return entry
}

func (c *sessionCore) expireExit(taskID string, generation uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if latest := c.exitInfos[taskID]; latest.gen == generation {
		// Keep the latest PID for owner validation without retaining its
		// output or handle after stream readers have settled.
		c.exitInfos[taskID] = exitEntry{
			info: ExitInfo{PID: latest.info.PID, StreamLost: latest.info.StreamLost},
			gen:  generation, consumed: true,
		}
	}
	history := slices.DeleteFunc(c.recentExits[taskID], func(entry exitEntry) bool {
		return entry.gen == generation
	})
	if len(history) == 0 {
		delete(c.recentExits, taskID)
	} else {
		c.recentExits[taskID] = history
	}
}

// linkRestart updates the existing predecessor without changing which process
// exited last. A failed prelaunch replaces that same PID's record instead.
func (c *sessionCore) linkRestart(taskID string, outgoingPID, successorPID int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, entry := range c.recentExits[taskID] {
		if entry.info.PID == outgoingPID && entry.info.PendingRestart {
			entry.info.RestartSuccessorPID = successorPID
			c.recentExits[taskID][i] = entry
			if latest := c.exitInfos[taskID]; latest.gen == entry.gen {
				latest.info.RestartSuccessorPID = successorPID
				c.exitInfos[taskID] = latest
			}
			return true
		}
	}
	return false
}

// finishedPID identifies the producing session. On a restart failure the
// runner has removed the old handle and keeps the slot reserved while it
// reports the failure for the same outgoing process.
func (c *sessionCore) finishedPID(taskID string, owner agent.SessionHandle) int {
	if owner != nil {
		return owner.PID()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.exitInfos[taskID].info.PID
}

// Ping verifies the session server is responsive.
func (c *sessionCore) Ping(_ *Empty, resp *PongResp) error {
	resp.OK = true
	return nil
}

// SupportsLaunchRouting lets clients fail closed before calling an older daemon.
func (c *sessionCore) SupportsLaunchRouting(_ *Empty, resp *PongResp) error {
	resp.OK = true
	return nil
}

// StartSession starts a new agent session.
func (c *sessionCore) StartSession(req *StartReq, resp *StartResp) error {
	slog.Info("rpc.StartSession", "task", req.TaskID, "session", req.SessionID, "project", req.Project, "resume", req.Resume, "cols", req.Cols, "rows", req.Rows, "worktree", req.Worktree)

	task := &model.Task{
		ID:              req.TaskID,
		SessionID:       req.SessionID,
		ResumeOnly:      req.ResumeOnly,
		Prompt:          req.Prompt,
		Project:         req.Project,
		Backend:         req.Backend,
		Model:           req.Model,
		Archetype:       req.Archetype,
		Profile:         req.Profile,
		Worktree:        req.Worktree,
		Branch:          req.Branch,
		Account:         req.Account,
		Kind:            req.Kind,
		SandboxOverride: req.SandboxOverride,
	}

	cfg := c.cfgFn()
	cfg.MCPPort = req.MCPPort
	sess, err := c.runner.Start(task, cfg, req.Rows, req.Cols, req.Resume)
	if err != nil {
		slog.Error("rpc.StartSession failed", "task", req.TaskID, "err", err)
		resp.Error = err.Error()
		// c.runner can itself be a *client.Client making a second RPC hop to
		// the supervisor (P4 supervisor mode) — in that case err may already
		// carry agent.ErrStartAmbiguous from THAT inner timeout. Preserve the
		// distinction explicitly on the wire rather than relying on the outer
		// hop's own timeout coincidentally firing first (it usually does,
		// since the outer clock starts before the inner one, but that's an
		// implicit timing property, not a contract).
		resp.Ambiguous = errors.Is(err, agent.ErrStartAmbiguous)
		resp.ResumeUnavailable = errors.Is(err, agent.ErrResumeUnavailable)
		resp.SessionStarting = errors.Is(err, agent.ErrSessionStarting)
		return nil
	}
	resp.PID = sess.PID()
	resp.SessionID = task.SessionID
	slog.Info("rpc.StartSession ok", "task", req.TaskID, "pid", resp.PID)
	return nil
}

// AttachableSession consults the session owner instead of cached stream
// liveness. Legacy readers can keep observing a PTY while it retires.
func (c *sessionCore) AttachableSession(req *TaskIDReq, resp *AttachableSessionResp) error {
	sess, err := agent.AttachableSession(c.runner, req.TaskID)
	if errors.Is(err, agent.ErrSessionStarting) {
		resp.Pending = true
		return nil
	}
	if errors.Is(err, agent.ErrSessionCoordinationUnsupported) {
		resp.Unsupported = true
		return nil
	}
	if sess != nil {
		resp.PID = sess.PID()
	}
	return err
}

// StopSession stops a running session.
func (c *sessionCore) StopSession(req *StopReq, resp *StatusResp) error {
	slog.Info("rpc.StopSession", "task", req.TaskID, "scope", req.Scope.String())
	if err := c.runner.StopScoped(req.TaskID, req.Scope); err != nil {
		slog.Error("rpc.StopSession failed", "task", req.TaskID, "err", err)
		resp.Error = err.Error()
		return nil
	}
	slog.Info("rpc.StopSession ok", "task", req.TaskID)
	resp.OK = true
	return nil
}

// StopSettledSession rejects the operation if a launch or a restart is in
// flight. The runner makes that decision before it claims the stop target.
func (c *sessionCore) StopSettledSession(req *TaskIDReq, resp *StatusResp) error {
	stopper, ok := c.runner.(agent.SettledSessionStopper)
	if !ok {
		resp.Error = "settled session stop is unavailable"
		return nil
	}
	if err := stopper.StopSettled(req.TaskID); err != nil {
		resp.Error = err.Error()
		return nil
	}
	resp.OK = true
	return nil
}

// StopRerender is a separate capability so older peers reject the request
// instead of treating its unknown scope as StopTree. Callers must pass the
// resumable-transcript guard before requesting this stop.
func (c *sessionCore) StopRerender(req *TaskIDReq, resp *StatusResp) error {
	return c.StopSession(&StopReq{TaskID: req.TaskID, Scope: agent.StopRerender}, resp)
}

// StopRerenderForPID limits the stop to the process observed before repair.
func (c *sessionCore) StopRerenderForPID(req *StopReq, resp *StatusResp) error {
	if req.ExpectedPID <= 0 {
		resp.Error = "rerender stop requires a positive expected PID"
		return nil
	}
	if err := agent.StopRerenderForPID(c.runner, req.TaskID, req.ExpectedPID); err != nil {
		resp.Error = err.Error()
		return nil
	}
	resp.OK = true
	return nil
}

// StopTreeForPID stops exactly the process named by the caller. A zero PID
// requests a read-only check that the owner has no active or pending session.
func (c *sessionCore) StopTreeForPID(req *StopReq, resp *StatusResp) error {
	owner, ok := c.runner.(agent.HeraReclaimSessionOwner)
	if !ok {
		resp.Error = agent.ErrSessionCoordinationUnsupported.Error()
		return nil
	}
	var err error
	if req.ExpectedPID == 0 {
		err = owner.CheckReclaimSessionRetired(req.TaskID)
	} else {
		err = owner.StopTreeForPID(req.TaskID, req.ExpectedPID)
	}
	if errors.Is(err, agent.ErrSessionStopUnconfirmed) {
		slog.Warn("rpc.StopTreeForPID: stop outcome unconfirmed", "task", req.TaskID, "pid", req.ExpectedPID, "err", err)
		resp.Error = agent.ErrSessionStopUnconfirmed.Error()
		return nil
	}
	if err != nil {
		resp.Error = err.Error()
		return nil
	}
	resp.OK = true
	return nil
}

// StopAll stops all running sessions.
func (c *sessionCore) StopAll(_ *Empty, resp *StatusResp) error {
	slog.Info("rpc.StopAll")
	c.runner.StopAll()
	slog.Info("rpc.StopAll ok")
	resp.OK = true
	return nil
}

// SessionStatus returns info about a single session.
func (c *sessionCore) SessionStatus(req *TaskIDReq, resp *SessionInfo) error {
	var sess agent.SessionHandle
	if runner, ok := c.runner.(*agent.Runner); ok {
		// Hold the exit cache across the owner observation so an exit
		// from the observed reservation cannot become its baseline.
		c.mu.Lock()
		local, starting, predecessor := runner.ObserveSessionLaunch(req.TaskID)
		resp.LastExitPID = c.latestExitPIDLocked(req.TaskID)
		c.mu.Unlock()
		if local == nil {
			resp.TaskID, resp.Alive, resp.RestartFromPID = req.TaskID, starting, predecessor
			return nil
		}
		sess = local
	} else {
		defer func() {
			if resp.LastExitPID == 0 {
				c.mu.Lock()
				resp.LastExitPID = c.latestExitPIDLocked(req.TaskID)
				c.mu.Unlock()
			}
		}()
		sess = c.runner.Get(req.TaskID)
	}
	if sess == nil {
		resp.TaskID = req.TaskID
		// Supervisor mode: a nil handle may only mean the probe to the
		// supervisor failed (e.g. mid-reconnect right after a daemon bounce).
		// Answer with an error — callers treat that as "daemon unreachable"
		// (stream lost, status unchanged) — instead of a false Alive=false.
		if p, ok := c.runner.(sessionProber); ok {
			info, err := p.ProbeSession(req.TaskID)
			if err != nil {
				slog.Warn("rpc.SessionStatus: supervisor probe failed, not reporting death", "task", req.TaskID, "err", err)
				return err
			}
			if info.Alive || info.PID != 0 || info.LastExitPID != 0 {
				// Get missed on a transient failure but the supervisor does
				// hold the session: report what it says, not a false death.
				*resp = info
				resp.TaskID = req.TaskID
				return nil
			}
		}
		// During the brief gap between a kick-restart's old-session exit and
		// the new session's slot being filled, report Alive=true so stream
		// clients retry the connection instead of giving up and tearing down
		// their local UI state. The actual liveness will be reported once
		// the new session is in place.
		if c.runner.HasPendingRestart(req.TaskID) {
			resp.Alive = true
		}
		return nil
	}
	// Supervisor mode: a cached handle reads dead when its client was DETACHED
	// (the old daemon's cleanup() closes the supervisor client, which closes
	// every RemoteSession's done channel) or its stream gave up — neither is
	// the process exiting, and the daemon keeps serving open TUI connections
	// during that teardown. Only the supervisor knows; ask it, and say
	// "unknown" (an error) when it cannot be asked (root cause of the
	// post-restart SessionStatus false negative).
	if p, ok := c.runner.(sessionProber); ok && !sess.Alive() {
		info, err := p.ProbeSession(req.TaskID)
		if err != nil {
			slog.Warn("rpc.SessionStatus: cached handle is closed and the supervisor cannot be asked, not reporting death", "task", req.TaskID, "err", err)
			return err
		}
		if info.Alive || info.PID != 0 || info.LastExitPID != 0 {
			*resp = info
			resp.TaskID = req.TaskID
			return nil
		}
	}
	cols, rows := sess.PTYSize()
	initCols, initRows := sess.InitialPTYSize()
	resp.TaskID = req.TaskID
	resp.Alive = sess.Alive()
	resp.Idle = sess.IsIdle()
	resp.PID = sess.PID()
	resp.Cols = cols
	resp.Rows = rows
	resp.InitialCols = initCols
	resp.InitialRows = initRows
	resp.BridgeGeneration = agent.SessionBridgeGeneration(sess)
	resp.WorkDir = sess.WorkDir()
	resp.TotalWritten = sess.TotalWritten()
	return nil
}

func (c *sessionCore) latestExitPIDLocked(taskID string) int {
	if latest := c.exitInfos[taskID].info; !latest.StreamLost {
		return latest.PID
	}
	return 0
}

// ListSessions returns info about all running sessions, plus synthetic
// Alive=true entries for tasks with a queued kick-restart but no current
// session (the brief gap between exit and Start). Without these synthetic
// entries, daemon-client reconcilers (TUI tick) see InProgress + not-running
// → mark Complete after recentStartGrace, racing the imminent restart.
func (c *sessionCore) ListSessions(_ *Empty, resp *ListResp) error {
	// Supervisor-client backend (daemon in ON mode): relay the supervisor's
	// already-built SessionInfo. The daemon holds no local *agent.Session set to
	// iterate, so the in-process path below cannot apply.
	if lister, ok := c.runner.(sessionInfoLister); ok {
		var err error
		resp.Sessions, err = lister.ListSessionInfoChecked()
		return err
	}

	// In-process runner backend (OFF / the supervisor itself): build SessionInfo
	// from one snapshot of handles and synthetic pending-restart entries.
	rl, ok := c.runner.(rawSessionLister)
	if !ok {
		return nil
	}
	c.mu.Lock()
	sessions, pending := rl.SessionsAndPendingLaunches()
	resp.Sessions = make([]SessionInfo, 0, len(sessions)+len(pending))
	for id, predecessor := range pending {
		resp.Sessions = append(resp.Sessions, SessionInfo{
			TaskID:         id,
			Alive:          true,
			RestartFromPID: predecessor,
			LastExitPID:    c.latestExitPIDLocked(id),
		})
	}
	c.mu.Unlock()
	for id, sess := range sessions {
		cols, rows := sess.PTYSize()
		initCols, initRows := sess.InitialPTYSize()
		alive := sess.Alive()
		resp.Sessions = append(resp.Sessions, SessionInfo{
			BridgeGeneration: agent.SessionBridgeGeneration(sess),
			TaskID:           id,
			Alive:            alive || c.keepFinalizingInList,
			Idle:             alive && sess.IsIdle(),
			PID:              sess.PID(),
			Cols:             cols,
			Rows:             rows,
			InitialCols:      initCols,
			InitialRows:      initRows,
			WorkDir:          sess.WorkDir(),
			TotalWritten:     sess.TotalWritten(),
		})
	}
	return nil
}

// HasPendingRestart reports whether the runner has a kick-restart queued
// for this task. The TUI consults this from handleSessionExitUI so it knows
// to skip the InProgress→InReview transition while the daemon is mid-restart.
func (c *sessionCore) HasPendingRestart(req *TaskIDReq, resp *PendingRestartResp) error {
	resp.Pending = c.runner.HasPendingRestart(req.TaskID)
	return nil
}

// getStarting is Get that waits out an in-flight start when the runner can
// report one (the in-process agent.Runner; other SessionRunners fall back to
// plain Get), so input/resize right after a kick restart isn't dropped.
func (c *sessionCore) getStarting(taskID string) agent.SessionHandle {
	if r, ok := c.runner.(interface {
		GetStarting(string) agent.SessionHandle
	}); ok {
		return r.GetStarting(taskID)
	}
	return c.runner.Get(taskID)
}

// WriteInput sends data to a session's PTY stdin. req.Origin (zero value
// agentview.OriginUser) carries through to the underlying session unchanged
// — see WriteReq's doc comment for the wire-compatibility rationale.
func (c *sessionCore) WriteInput(req *WriteReq, resp *StatusResp) error {
	sess := c.getStarting(req.TaskID)
	if sess == nil {
		resp.Error = "session not found"
		return nil
	}
	if _, err := sess.WriteInput(req.Data, req.Origin); err != nil {
		resp.Error = err.Error()
		return nil
	}
	resp.OK = true
	return nil
}

// Resize changes a session's PTY dimensions.
func (c *sessionCore) Resize(req *ResizeReq, resp *StatusResp) error {
	return resizeSession(c.getStarting(req.TaskID), req, resp, 0)
}

// ResizeForPID resizes only the requested process, including when the daemon
// relays the request to its supervisor.
func (c *sessionCore) ResizeForPID(req *ResizeReq, resp *StatusResp) error {
	if req.ExpectedPID <= 0 {
		resp.Error = "resize requires a positive expected PID"
		return nil
	}
	return resizeSession(c.runner.Get(req.TaskID), req, resp, req.ExpectedPID)
}

func resizeSession(sess agent.SessionHandle, req *ResizeReq, resp *StatusResp, expectedPID int) error {
	if sess == nil {
		resp.Error = agent.ErrSessionNotFound.Error()
		return nil
	}
	if err := agent.ResizeSessionForPID(sess, req.Rows, req.Cols, expectedPID); err != nil {
		resp.Error = err.Error()
		return nil
	}
	resp.OK = true
	return nil
}

// KickRerender stops a session and queues an in-place restart at new dimensions
// (protocol v2). The supervisor serves this so the daemon's API resize path can
// drive a rerender through the supervisor's runner — the pendingRestart
// bookkeeping that keeps the intervening exit from flipping task status MUST run
// where the session lives. cfg is resolved here via cfgFn (not shipped on the
// wire). Promoted onto both *Daemon and *Supervisor; only the supervisor's is
// actually invoked in ON mode (the daemon's API client targets supervisor.sock),
// but keeping it uniform on the core means a future direct caller works too.
func (c *sessionCore) KickRerender(req *KickReq, resp *StatusResp) error {
	return c.kickRerender(req, resp, false, 0)
}

func (c *sessionCore) KickWidthRerender(req *KickReq, resp *StatusResp) error {
	return c.kickRerender(req, resp, true, 0)
}

// KickWidthRerenderForPID provides a separate capability so an older owner
// cannot ignore the PID and kick a replacement through its existing RPC.
func (c *sessionCore) KickWidthRerenderForPID(req *KickReq, resp *StatusResp) error {
	if req.ExpectedPID <= 0 {
		resp.Error = agent.ErrSessionNotFound.Error()
		return nil
	}
	return c.kickRerender(req, resp, true, req.ExpectedPID)
}

func (c *sessionCore) kickRerender(req *KickReq, resp *StatusResp, widthRepair bool, expectedPID int) error {
	slog.Info("rpc.KickRerender", "task", req.TaskID, "cols", req.Cols, "rows", req.Rows, "width_repair", widthRepair)
	task := &model.Task{
		ID:              req.TaskID,
		SessionID:       req.SessionID,
		Prompt:          req.Prompt,
		Project:         req.Project,
		Backend:         req.Backend,
		Model:           req.Model,
		Archetype:       req.Archetype,
		Profile:         req.Profile,
		Worktree:        req.Worktree,
		Branch:          req.Branch,
		Account:         req.Account,
		Kind:            req.Kind,
		SandboxOverride: req.SandboxOverride,
	}
	cfg := c.cfgFn()
	cfg.MCPPort = req.MCPPort
	kick := c.runner.KickRerender
	if expectedPID > 0 {
		kick = func(task *model.Task, cfg config.Config, rows, cols uint16) error {
			return agent.KickWidthRerenderForPID(c.runner, task, cfg, rows, cols, expectedPID)
		}
	} else if widthRepair {
		kick = func(task *model.Task, cfg config.Config, rows, cols uint16) error {
			return agent.KickWidthRerender(c.runner, task, cfg, rows, cols)
		}
	} else if req.Revive {
		kick = func(task *model.Task, cfg config.Config, rows, cols uint16) error {
			return agent.KickRevive(c.runner, task, cfg, rows, cols)
		}
	}
	if err := kick(task, cfg, req.Rows, req.Cols); err != nil {
		slog.Error("rpc.KickRerender failed", "task", req.TaskID, "err", err, "width_repair", widthRepair)
		resp.Error = err.Error()
		if expectedPID > 0 && errors.Is(err, agent.ErrResumeUnavailable) {
			resp.Error = agent.ErrResumeUnavailable.Error()
		}
		return nil
	}
	resp.OK = true
	resp.SessionID = task.SessionID
	return nil
}

// Recycle stops a coordinator's session and queues an in-place restart with a
// fresh (empty) context (add-coordinator-context-management D5), mirroring
// KickRerender's wire/promotion contract exactly except resume is always
// false. req.Prompt already carries the assembled seed prompt and
// req.SessionID the freshly minted pinned ID (empty for capture-style
// families) — a recycle never resumes.
func (c *sessionCore) Recycle(req *RecycleReq, resp *StatusResp) error {
	slog.Info("rpc.Recycle", "task", req.TaskID, "session", req.SessionID)
	task := &model.Task{
		ID:              req.TaskID,
		SessionID:       req.SessionID,
		Prompt:          req.Prompt,
		Project:         req.Project,
		Backend:         req.Backend,
		Model:           req.Model,
		Archetype:       req.Archetype,
		Profile:         req.Profile,
		Worktree:        req.Worktree,
		Branch:          req.Branch,
		Account:         req.Account,
		Kind:            req.Kind,
		SandboxOverride: req.SandboxOverride,
	}
	cfg := c.cfgFn()
	cfg.MCPPort = req.MCPPort
	if err := c.runner.Recycle(task, cfg, req.Rows, req.Cols); err != nil {
		slog.Error("rpc.Recycle failed", "task", req.TaskID, "err", err)
		resp.Error = err.Error()
		return nil
	}
	resp.OK = true
	return nil
}

// GetExitInfo returns cached exit info for a finished session.
//
// When there is NO recorded exit for this reader — the session never exited
// (a client's post-restart SessionStatus probe can wrongly say it did), the
// entry expired, or another reader already consumed it — it answers
// StreamLost=true, never a zero ExitInfo: a zero value reads CleanExit()==true
// and would mark a still-live task complete (fix-bounce-false-complete). The
// StreamLost verdict leaves task status unchanged on every consumer.
func (c *sessionCore) GetExitInfo(req *TaskIDReq, resp *ExitInfo) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.exitInfos[req.TaskID]
	if req.ExpectedPID > 0 {
		for _, entry := range c.recentExits[req.TaskID] {
			if entry.info.PID == req.ExpectedPID {
				*resp = entry.info
				return nil
			}
		}
	} else if req.ExpectedPID == 0 && ok && !e.consumed {
		*resp = e.info
		e.consumed = true
		c.exitInfos[req.TaskID] = e
		return nil
	}
	*resp = ExitInfo{StreamLost: true}
	slog.Info("rpc.GetExitInfo: no recorded exit, reporting stream-lost (status unchanged)", "task", req.TaskID, "expected_pid", req.ExpectedPID)
	return nil
}

// registerStream registers a stream connection for a task.
func (c *sessionCore) registerStream(taskID string, conn net.Conn, pid int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.streams[taskID] = append(c.streams[taskID], boundStream{conn, pid})
}

// unregisterStream removes a stream connection for a task.
func (c *sessionCore) unregisterStream(taskID string, conn net.Conn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	conns := c.streams[taskID]
	for i, stream := range conns {
		if stream.conn == conn {
			conns = slices.Delete(conns, i, i+1)
			if len(conns) == 0 {
				delete(c.streams, taskID)
			} else {
				c.streams[taskID] = conns
			}
			break
		}
	}
}

// takeExitedStreamsLocked removes only streams bound to the exiting process.
// Unknown-PID records cannot close any process-scoped stream.
func (c *sessionCore) takeExitedStreamsLocked(taskID string, pid int) []net.Conn {
	var exited []net.Conn
	conns := c.streams[taskID]
	conns = slices.DeleteFunc(conns, func(stream boundStream) bool {
		if stream.pid != pid {
			return false
		}
		exited = append(exited, stream.conn)
		return true
	})
	if len(conns) == 0 {
		delete(c.streams, taskID)
	} else {
		c.streams[taskID] = conns
	}
	return exited
}

// handleStream processes a stream connection. The client sends a JSON
// StreamHeader, then the daemon registers the connection as a writer on
// the session. Output flows as raw bytes until the session exits or the
// client disconnects.
func (c *sessionCore) handleStream(conn net.Conn) {
	var header StreamHeader
	dec := json.NewDecoder(conn)
	if err := dec.Decode(&header); err != nil {
		slog.Error("stream header decode error", "err", err)
		return
	}

	sess := c.runner.Get(header.TaskID)
	// If a kick-restart is in flight (between the old session's exit and the
	// new session's slot being filled), wait briefly for the new session to
	// land instead of rejecting the client immediately. Without this, TUI
	// clients reconnecting during a kick gap exhaust their retry budget
	// (3×500ms = 1.5s) and tear down the local handle. The wait is bounded
	// and short-circuits as soon as the new session appears or the kick is
	// no longer in flight.
	if sess == nil && c.runner.HasPendingRestart(header.TaskID) {
		deadline := time.Now().Add(streamPendingRestartMaxWait)
	wait:
		for time.Now().Before(deadline) {
			select {
			case <-c.done:
				return // daemon shutting down — abandon the wait
			case <-time.After(streamPendingRestartWaitInterval):
			}
			sess = c.runner.Get(header.TaskID)
			if sess != nil {
				slog.Info("stream: attached to resumed session after kick gap", "task", header.TaskID)
				break wait
			}
			if !c.runner.HasPendingRestart(header.TaskID) {
				break wait // restart abandoned (failed Start) — no new session coming
			}
		}
	}
	if sess == nil {
		slog.Warn("stream: session not found", "task", header.TaskID)
		return
	}
	pid := sess.PID()
	if header.ExpectedPID > 0 && pid != header.ExpectedPID {
		slog.Info("stream: process changed before attachment", "task", header.TaskID, "expected_pid", header.ExpectedPID, "pid", pid)
		return
	}

	slog.Info("stream connected", "task", header.TaskID, "since", header.Since)
	attachGen := c.dropStaleExitInfo(header.TaskID, sess)
	c.registerStream(header.TaskID, conn, pid)
	defer c.unregisterStream(header.TaskID, conn)

	// AddWriterFromTolerant replays only [Since, currentTotal) before attaching
	// live — reconnects whose client ring already contains bytes ≤ Since don't
	// see the daemon ring replayed on top. Tolerant variant: conn.Write may
	// block on kernel socket flow control, so the replay runs outside the
	// session mutex (accepting a tiny gap rather than stalling readLoop).
	if scoped, ok := sess.(interface {
		AddWriterFromPIDTolerant(io.Writer, uint64, int) bool
	}); ok && pid > 0 {
		if !scoped.AddWriterFromPIDTolerant(conn, header.Since, pid) {
			return
		}
	} else {
		sess.AddWriterFromTolerant(conn, header.Since)
	}
	defer sess.RemoveWriter(conn)
	done := sess.Done()
	if scoped, ok := sess.(interface{ ProcessDone(int) <-chan struct{} }); ok && pid > 0 {
		done = scoped.ProcessDone(pid)
	}

	// Block until the session exits or the client disconnects.
	// We detect client disconnect by trying to read from the connection.
	// The client doesn't send anything on the stream after the header,
	// so a read will block until the connection is closed.
	select {
	case <-done:
		// The process exited. Two things race off sess.Done(): (1) THIS select
		// returns → handleConn's deferred conn.Close fires → the stream client sees
		// EOF and fetches GetExitInfo; (2) the runner's exit goroutine runs onFinish,
		// which caches the ExitInfo (Err/Stopped) and then closes the registered
		// conns. sess.Done() closes in waitLoop BEFORE onFinish runs, so if (1) wins,
		// the client's GetExitInfo reads "not found" → a zero-value ExitInfo →
		// CleanExit()==true → a crashed task wrongly flips Complete (#707). The
		// GetExitInfo-RPC-failure backstop does NOT cover this: the RPC succeeds, it
		// just returns empty. So wait (bounded) for the ExitInfo to be cached before
		// returning, guaranteeing the EOF the client observes is always post-cache.
		// This applies in both modes (daemon→TUI and supervisor→daemon) — the relay
		// fetch races the cache identically.
		c.awaitExitInfoCached(header.TaskID, sess, pid, attachGen, exitInfoCacheMaxWait)
		slog.Info("stream: session exited", "task", header.TaskID)
	case <-c.done:
		slog.Info("stream: daemon shutting down", "task", header.TaskID)
	case <-waitForClose(conn):
		slog.Info("stream: client disconnected", "task", header.TaskID)
	}
}

// dropStaleExitInfo discards a cached ExitInfo that belongs to a previous
// incarnation of taskID when a stream attaches to sess, and returns the exit
// generation at attach time (for awaitExitInfoCached). A kick/recycle restart
// caches the old incarnation's ExitInfo (PendingRestart=true), but clients treat
// the restart gap as alive and reconnect without fetching it, so it lingers.
// Left in place it would satisfy awaitExitInfoCached for the replacement's real
// exit, letting the stream EOF beat the fresh ExitInfo to the cache so the relay
// consumes the stale entry and the exit-time status flip is skipped (task stuck
// in_progress).
//
// Staleness is identity-based: an entry stamped with an owner other than sess is
// stale even if sess has already exited; one stamped with sess is its own
// (#707: a session that exited before the attach keeps its entry). An unowned
// entry cannot be attributed, so it falls back to timing: onFinish runs only
// after Done closes, so one seen while Done is still open (checked AFTER the
// read, under the lock) cannot be sess's. Only called with a live-in-runner
// sess, so an unowned restart-failure re-fire for a task with no session is
// never touched.
func (c *sessionCore) dropStaleExitInfo(taskID string, sess agent.SessionHandle) (gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	gen = c.exitGen
	e, ok := c.exitInfos[taskID]
	if !ok {
		return gen
	}
	if e.info.PID > 0 {
		// The previous process may still be fetching its scoped record after
		// the replacement attaches. Hide it from unscoped readers only.
		if e.info.PID != sess.PID() {
			e.consumed = true
			c.exitInfos[taskID] = e
		}
		return gen
	}
	if e.consumed && e.owner != sess {
		// A consumed tombstone carries no payload, so dropping it loses nothing.
		// Keeping one the attaching session does not own would let await settle on
		// it and the relay read a ZERO ExitInfo (CleanExit()==true), marking a
		// crashed task Complete (#707).
		delete(c.exitInfos, taskID)
		return gen
	}
	if e.owner != nil {
		if e.owner == sess {
			return gen
		}
	} else {
		select {
		case <-sess.Done():
			return gen // exiting now: the entry may be this session's own
		default:
		}
	}
	delete(c.exitInfos, taskID)
	slog.Info("stream: dropped stale exit info from a previous incarnation", "task", taskID, "pending", e.info.PendingRestart, "stopped", e.info.Stopped)
	return gen
}

// awaitExitInfoCached blocks until the task's ExitInfo has been recorded in the
// cache (by the runner's exit goroutine / onFinish) or the bound elapses or the
// core shuts down. Closes the #707 race in handleStream where the stream EOF
// could otherwise precede the cache write. A consumed entry (already fetched by
// the relay) or a bound timeout simply returns — the residual is rare and the
// fetch that consumed it already delivered the real ExitInfo.
func (c *sessionCore) awaitExitInfoCached(taskID string, sess agent.SessionHandle, pid int, attachGen uint64, max time.Duration) {
	deadline := time.Now().Add(max)
	for {
		c.mu.Lock()
		e, ok := c.exitInfos[taskID]
		// Legacy streams can settle on a newer write or their session's own
		// legacy record. A scoped stream waits for its PID even when another
		// process's record has already arrived.
		settled := ok && ((pid == 0 && e.gen > attachGen) ||
			(e.info.PID == 0 && (e.owner == sess || (e.owner == nil && !e.consumed))))
		if pid > 0 {
			for _, entry := range c.recentExits[taskID] {
				if entry.info.PID == pid {
					settled = true
					break
				}
			}
		}
		c.mu.Unlock()
		if settled || time.Now().After(deadline) {
			return
		}
		select {
		case <-c.done:
			return
		case <-time.After(exitInfoCachePollInterval):
		}
	}
}

// waitForClose returns a channel that closes when the connection is closed.
func waitForClose(conn net.Conn) <-chan struct{} {
	ch := make(chan struct{})
	go func() {
		buf := make([]byte, 1)
		conn.Read(buf) //nolint:errcheck // blocks until close; the error IS the close signal
		close(ch)
	}()
	return ch
}
