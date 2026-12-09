package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/rpc"
	"net/rpc/jsonrpc"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/backendtier"
	"github.com/argus-foundry/argus/internal/bridge"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/daemon"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/usagebudget"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// rpcTimeout is the maximum time to wait for any single RPC call to the daemon.
// Prevents the TUI from hanging indefinitely if the daemon crashes.
// 2s is generous for a local Unix socket; anything slower indicates real trouble.
const rpcTimeout = 2 * time.Second

// BridgeStates reads the daemon's authority snapshot, never the PTY.
func (c *Client) BridgeStates() (map[string]bridge.State, error) {
	var states map[string]bridge.State
	err := c.call("Daemon.BridgeStates", &daemon.Empty{}, &states)
	return states, err
}

// piStartTimeout is the Pi family's Start budget; kept as a named alias for
// the tests that pin it.
const piStartTimeout = agent.PiStartTimeout

// startTimeoutFor resolves the RPC timeout Client.Start should use for a
// task, based on its resolved backend. Falls back to rpcTimeout when the
// backend can't be resolved from cfg. BuildCmd surfaces the resolution error
// on the session owner.
func startTimeoutFor(task *model.Task, cfg config.Config) time.Duration {
	backend, err := agent.ResolveBackend(task, cfg)
	if err != nil {
		return rpcTimeout
	}
	if d := agent.FamilyOf(backend.Command).StartTimeout; d > 0 {
		return d
	}
	return rpcTimeout
}

// ErrRPCTimeout is returned when an RPC call exceeds rpcTimeout.
var ErrRPCTimeout = errors.New("daemon RPC call timed out")

// ErrClientClosed is returned by callWithTimeout when the client has no usable
// rpc transport — a nil receiver or a nil c.rpc (the field is never set; it is
// NOT nilled on close, see Close). It exists so the detached dispatch goroutine
// never dereferences a nil rpc (an unrecoverable SIGSEGV from a background
// goroutine); callers already treat any error as an ordinary RPC failure (log +
// safe default; removeSession forces StreamLost, preserving #707).
var ErrClientClosed = errors.New("daemon client not connected")

// ErrTestBinary is returned by AutoStart when invoked from a Go test binary.
// AutoStart fork/execs os.Executable() with "daemon start" — under `go test`
// that re-runs the entire test package as an orphaned child process, which
// is both a fork bomb (each child re-hits the same test path) and trashes
// the user's real ~/.argus/argusd symlink. The backstop is intentionally at
// the AutoStart layer so any caller that accidentally reaches it from a test
// is refused, not just the one we know about.
var ErrTestBinary = errors.New("AutoStart refused: running under a Go test binary")

// isTestBinary mirrors agent.isTestBinary (unexported there). Go's test
// framework compiles binaries with a .test suffix or under a _test/ path.
// Keep in sync with internal/agent/cleanup.go and internal/api/selfupdate.go.
func isTestBinary() bool {
	return strings.HasSuffix(os.Args[0], ".test") ||
		strings.Contains(os.Args[0], "/_test/")
}

// Compile-time assertions. Client implements the narrow SessionProvider (its
// original role: the TUI's daemon client) AND the wider SessionRunner — the
// latter so the daemon can assign a supervisor-targeting Client to d.runner and
// drive every consumer (incl. the API server's resize/resume/needs-input paths)
// through it (session-supervisor P2).
var _ agent.SessionProvider = (*Client)(nil)
var _ agent.SessionRunner = (*Client)(nil)

// Client connects to the daemon and implements agent.SessionProvider.
type Client struct {
	rpc       *rpc.Client
	sockPath  string
	sessions  map[string]*RemoteSession
	mu        sync.Mutex
	mcpPort   int
	closed    chan struct{} // closed by Close(); stops connectStream retries
	closeOnce sync.Once     // makes Close idempotent + concurrency-safe
	closeErr  error         // result of the single rpc.Close, read after closeOnce

	// leakedCalls tracks goroutines from timed-out RPC calls that are still
	// blocked in rpc.Call. Logged for observability — drain goroutines
	// decrement the counter when the RPC eventually completes.
	leakedCalls int
	starts      map[string]startReceipt

	// listUnhealthy is set when the last Daemon.ListSessions read failed (last-writer-wins: concurrent RunningAndIdle callers can overwrite each other; the only consumer is the TUI tick, which calls it from one goroutine, and callers independently treat a nil list as unknown), so a
	// nil RunningAndIdle result means "unknown", not "no sessions". Zero value =
	// healthy. See SessionListHealthy.
	listUnhealthy atomic.Bool

	// onSessionExit is called when a session's stream EOF is detected.
	// Includes exit info (error, stopped flag, last output) from the daemon.
	onSessionExit func(taskID string, info daemon.ExitInfo)
	// onSessionExitOwned is onSessionExit plus the RemoteSession that exited. The
	// session is removed from c.sessions BEFORE the callback runs, so a receiver
	// that needs the exiting handle's identity (the daemon stamping its exit-info
	// cache) cannot recover it with Get. Fired instead of onSessionExit when set.
	onSessionExitOwned func(taskID string, info daemon.ExitInfo, owner agent.SessionHandle)
	// finalizing retains an exit in session listings while its callback applies
	// the authoritative status. Guarded by c.mu.
	finalizing map[string]*RemoteSession

	// needsInput holds the daemon-computed "waiting on the user" set. When this
	// Client is the daemon's supervisor-client (d.runner in supervisor mode), the
	// API server's idle watcher writes it here and reads it back — needs-input is
	// a daemon-side notion the supervisor does not track, so it lives locally
	// (no RPC). Guarded by c.mu.
	needsInput []string

	// peerProtocol is the supervisor's Hello ProtocolVersion (0 = never
	// handshaken, e.g. the TUI's daemon client). Guarded by c.mu.
	peerProtocol     int
	peerSpawnSurface int
	residentWorker   agent.ResidentWorkerIdentity
	launchRefresh    func()
}

// accountProtocolVersion is the first supervisor protocol that carries
// Task.Account on Start/Kick/Recycle.
const accountProtocolVersion = 8

// recycleSessionIDProtocolVersion is the first supervisor protocol that carries
// the fresh pinned SessionID on RecycleReq.
const recycleSessionIDProtocolVersion = 12

// managedRestartProtocolVersion identifies the outgoing and successor
// processes for a managed restart, including when the daemon reattaches.
const managedRestartProtocolVersion = 18

// CheckManagedRestartSupported checks the owner before preparing a restart.
func (c *Client) CheckManagedRestartSupported(taskID string) error {
	c.mu.Lock()
	peer := c.peerProtocol
	c.mu.Unlock()
	if peer == 0 || peer >= managedRestartProtocolVersion {
		return nil
	}
	uxlog.Log("[restart] owner cannot identify a successor task=%s protocol=v%d need=v%d", taskID, peer, managedRestartProtocolVersion)
	return fmt.Errorf("%w: supervisor protocol v%d cannot identify a managed successor", agent.ErrSessionCoordinationUnsupported, peer)
}

// RecycleCarriesSessionID implements agent.RecycleIDCapable from the cached
// handshake version (no round trip). An unhandshaken peer (0) is assumed
// capable, mirroring checkAccountSupported.
func (c *Client) RecycleCarriesSessionID() bool {
	c.mu.Lock()
	peer := c.peerProtocol
	c.mu.Unlock()
	return peer == 0 || peer >= recycleSessionIDProtocolVersion
}

// checkAccountSupported refuses to hand an explicit-account task to a
// handshaken supervisor too old to carry the account: it would silently spawn
// the session under the default login instead.
func (c *Client) checkAccountSupported(task *model.Task) error {
	if task.Account == "" || task.Account == config.DefaultAccountName {
		return nil
	}
	c.mu.Lock()
	peer := c.peerProtocol
	c.mu.Unlock()
	if peer == 0 || peer >= accountProtocolVersion {
		return nil
	}
	uxlog.Log("[account] refusing task=%s account=%q: supervisor protocol v%d < v%d", task.ID, task.Account, peer, accountProtocolVersion)
	return fmt.Errorf("session supervisor is running an older Argus (protocol v%d) that cannot honor account %q; restart the supervisor (argus doctor) and retry", peer, task.Account)
}

// SetLaunchRefresh is installed on the daemon-to-supervisor connection only.
func (c *Client) SetLaunchRefresh(refresh func()) { c.launchRefresh = refresh }

func (c *Client) prepareLaunchPolicy(task *model.Task, cfg config.Config, freshen bool) error {
	if !agent.UsesLaunchPolicy(task, cfg) || task.Model != "" {
		return nil
	}
	c.mu.Lock()
	peer := c.peerProtocol
	c.mu.Unlock()
	if peer == 0 {
		var resp daemon.PongResp
		if err := c.call("Daemon.SupportsLaunchRouting", &daemon.Empty{}, &resp); err != nil || !resp.OK {
			return fmt.Errorf("session daemon cannot enforce launch routing; restart the daemon and retry")
		}
	} else if peer < daemon.LaunchRoutingProtocolVersion {
		return fmt.Errorf("session supervisor cannot enforce launch routing; restart the supervisor and retry")
	}
	if freshen && c.launchRefresh != nil {
		c.launchRefresh()
	}
	return nil
}

// SetMCPPort updates the listener port sent with future supervisor launches.
func (c *Client) SetMCPPort(port int) {
	c.mu.Lock()
	c.mcpPort = port
	c.mu.Unlock()
}

func (c *Client) currentMCPPort() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mcpPort
}

// Connect dials the daemon socket and returns a Client.
func Connect(sockPath string) (*Client, error) {
	conn, err := net.Dial("unix", sockPath)
	if err != nil {
		return nil, fmt.Errorf("connect to daemon: %w", err)
	}

	// Send RPC prefix byte.
	if _, err := conn.Write([]byte("R")); err != nil {
		conn.Close()
		return nil, err
	}

	c := &Client{
		rpc:      jsonrpc.NewClient(conn),
		sockPath: sockPath,
		sessions: make(map[string]*RemoteSession),
		closed:   make(chan struct{}),
	}

	// Eagerly verify daemon is alive before returning the client.
	c.Ping() //nolint:errcheck // best-effort; health check will retry

	return c, nil
}

// OnSessionExit registers a callback invoked when a session's stream reports EOF.
// The callback receives exit info (error string, stopped flag, last output) from the daemon.
func (c *Client) OnSessionExit(fn func(taskID string, info daemon.ExitInfo)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onSessionExit = fn
}

// OnSessionExitOwned is OnSessionExit that also receives the exiting session
// handle (nil if the client held none). It takes precedence over OnSessionExit.
func (c *Client) OnSessionExitOwned(fn func(taskID string, info daemon.ExitInfo, owner agent.SessionHandle)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onSessionExitOwned = fn
}

// fireSessionExit invokes the registered exit callback, preferring the owned form.
func (c *Client) fireSessionExit(fn func(string, daemon.ExitInfo), owned func(string, daemon.ExitInfo, agent.SessionHandle), taskID string, info daemon.ExitInfo, rs *RemoteSession) {
	if owned != nil {
		var owner agent.SessionHandle
		if rs != nil {
			owner = rs
		}
		owned(taskID, info, owner)
		return
	}
	if fn != nil {
		fn(taskID, info)
	}
}

// Close shuts down the client and all stream connections.
// Signals all connectStream goroutines to stop retrying via the closed channel.
//
// Idempotent + concurrency-safe via closeOnce: in supervisor mode the daemon's
// cleanup() closes this client (it is d.supClient) on the Serve goroutine, while
// another path — a test's t.Cleanup, or restartDaemon swapping the client — may
// close the same instance concurrently. The old `select{<-closed: default:
// close(closed)}` was a non-atomic check-then-close: two racers both took the
// default and double-closed the channel → "close of closed channel" panic
// (caught under Linux CI's parallel -race load in TestSupTee).
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		// Signal all goroutines to stop before closing individual sessions.
		close(c.closed)

		c.mu.Lock()
		sessions := make(map[string]*RemoteSession, len(c.sessions))
		for k, v := range c.sessions {
			sessions[k] = v
		}
		c.mu.Unlock()

		for _, rs := range sessions {
			rs.close()
		}
		// Symmetry with callWithTimeout's guard: a partially-constructed client
		// (rpc never set) must not panic here either. The normal Connect'd path
		// always has a non-nil rpc, so this is unchanged in production.
		if c.rpc != nil {
			c.closeErr = c.rpc.Close()
		}
	})
	return c.closeErr
}

// residentProtocolVersion is the first supervisor protocol that carries
// Task.Kind on Start/Kick/Recycle.
const residentProtocolVersion = 13

// checkResidentSupported refuses to hand the resident to a handshaken
// supervisor too old to carry Task.Kind: it would rebuild the task as a plain
// one and spawn the resident without its forced permission mode and tool rules.
func (c *Client) checkResidentSupported(task *model.Task) error {
	if !task.IsResident() {
		return nil
	}
	c.mu.Lock()
	peer := c.peerProtocol
	c.mu.Unlock()
	if peer == 0 || peer >= residentProtocolVersion {
		return nil
	}
	uxlog.Log("[resident] refusing task=%s: supervisor protocol v%d < v%d", task.ID, peer, residentProtocolVersion)
	return fmt.Errorf("session supervisor is running an older Argus (protocol v%d) that cannot protect the resident agent; restart the supervisor (argus doctor) and retry", peer)
}

// Start requests the daemon to start a session and opens a stream for its output.
func (c *Client) Start(task *model.Task, cfg config.Config, rows, cols uint16, resume bool) (agent.SessionHandle, error) {
	if c.isClosed() {
		return nil, ErrClientClosed
	}
	if task.ResumeOnly {
		c.mu.Lock()
		peer := c.peerProtocol
		c.mu.Unlock()
		if peer < 14 {
			return nil, fmt.Errorf("supervisor protocol %d requires restart for resume-only launches", peer)
		}
	}
	if err := c.checkResidentWorkerSupported(task, cfg); err != nil {
		return nil, err
	}
	// A non-resume-only request can become a fresh launch at the PTY owner.
	if !resume || !task.ResumeOnly {
		if err := c.prepareLaunchPolicy(task, cfg, !resume); err != nil {
			return nil, err
		}
	}
	uxlog.Log("client.Start: task=%s session=%s resume=%v", task.ID, task.SessionID, resume)
	if err := c.checkAccountSupported(task); err != nil {
		return nil, err
	}
	if err := c.checkResidentSupported(task); err != nil {
		return nil, err
	}
	req := &daemon.StartReq{
		MCPPort:         c.currentMCPPort(),
		TaskID:          task.ID,
		SessionID:       task.SessionID,
		Prompt:          task.Prompt,
		Project:         task.Project,
		Backend:         task.Backend,
		Model:           task.Model,
		Archetype:       task.Archetype,
		Profile:         task.Profile,
		Worktree:        task.Worktree,
		Account:         task.Account,
		Kind:            task.Kind,
		SandboxOverride: task.SandboxOverride,
		Branch:          task.Branch,
		Rows:            rows,
		Cols:            cols,
		Resume:          resume,
		ResumeOnly:      task.ResumeOnly,
	}

	var resp daemon.StartResp
	c.mu.Lock()
	if c.starts == nil {
		c.starts = map[string]startReceipt{}
	}
	sequence := c.starts[task.ID].sequence + 1
	c.starts[task.ID] = startReceipt{sequence: sequence, pending: true}
	c.mu.Unlock()
	task.StartSequence = sequence
	recovery := task.ResumeOnly
	if err := c.callWithCompletion("Daemon.StartSession", req, &resp, startTimeoutFor(task, cfg), func(err error) {
		accepted := false
		c.mu.Lock()
		if c.starts[task.ID].sequence == sequence {
			r := startReceipt{sequence: sequence}
			if err == nil && resp.Error == "" && resp.PID > 0 {
				r.pid = resp.PID
			}
			c.starts[task.ID] = r
			accepted = true
		}
		c.mu.Unlock()
		if recovery {
			slog.Info("[bounce-recovery] start RPC completed", "task", task.ID, "sequence", sequence, "pid", resp.PID, "receipt_current", accepted, "transport_error", err, "launch_error", resp.Error)
			uxlog.Log("[bounce-recovery] start RPC completed task=%s sequence=%d pid=%d receipt_current=%t transport_error=%v launch_error=%s", task.ID, sequence, resp.PID, accepted, err, resp.Error)
		}
	}); err != nil {
		uxlog.Log("client.Start: RPC FAILED task=%s err=%v", task.ID, err)
		// A timeout or interrupted connection can lose the reply after the
		// supervisor received the request. Preserve the task and worktree
		// because the supervisor can still finish the launch.
		var transportErr *net.OpError
		if errors.Is(err, ErrRPCTimeout) || errors.Is(err, io.ErrUnexpectedEOF) ||
			errors.Is(err, io.ErrClosedPipe) || errors.As(err, &transportErr) ||
			(errors.Is(err, rpc.ErrShutdown) && c.isClosed()) {
			return nil, fmt.Errorf("%w: %w", agent.ErrStartAmbiguous, err)
		}
		return nil, err
	}
	if resp.Error != "" {
		uxlog.Log("client.Start: daemon error task=%s err=%s", task.ID, resp.Error)
		if resp.ResumeUnavailable {
			return nil, fmt.Errorf("%w: %s", agent.ErrResumeUnavailable, resp.Error)
		}
		if resp.SessionStarting {
			return nil, agent.ErrSessionStarting
		}
		// resp.Ambiguous means the daemon's OWN Start call was itself an
		// ambiguous RPC timeout (e.g. its second hop to the supervisor in P4
		// supervisor mode) rather than a definitive failure. Re-wrap here so
		// a caller two hops away from the actual timeout still sees
		// ErrStartAmbiguous, even in the (normally timing-improbable) case
		// where this outer hop's own callWithTimeout didn't time out first.
		if resp.Ambiguous {
			return nil, fmt.Errorf("%w: daemon: %s", agent.ErrStartAmbiguous, resp.Error)
		}
		return nil, fmt.Errorf("daemon: %s", resp.Error)
	}

	uxlog.Log("client.Start: success task=%s pid=%d", task.ID, resp.PID)
	if resp.SessionID != "" {
		task.SessionID = resp.SessionID
	}
	return c.sessionForStart(task.ID, resp.PID), nil
}

func (c *Client) isClosed() bool {
	select {
	case <-c.closed:
		return true
	default:
		return false
	}
}

// Get returns a SessionHandle for the task, or nil if not found.
func (c *Client) Get(taskID string) agent.SessionHandle {
	c.mu.Lock()
	rs, ok := c.sessions[taskID]
	c.mu.Unlock()
	if ok {
		return rs
	}

	// Check with daemon if session exists.
	var info daemon.SessionInfo
	if err := c.call("Daemon.SessionStatus", &daemon.TaskIDReq{TaskID: taskID}, &info); err != nil {
		return nil
	}
	if !info.Alive {
		return nil
	}
	info.TaskID = taskID
	return c.AttachObservedSession(info)
}

// AttachObservedSession starts a process relay directly from an authoritative
// listing, including when that process settles before another probe could run.
func (c *Client) AttachObservedSession(info daemon.SessionInfo) agent.SessionHandle {
	c.mu.Lock()
	defer c.mu.Unlock()
	if rs := c.sessions[info.TaskID]; rs != nil {
		return rs
	}
	return c.newSessionLocked(info.TaskID, info)
}

// ProbeSession asks the server about one session and surfaces an RPC failure
// as an error (Get folds it into nil). The daemon's SessionStatus uses it so a
// supervisor probe that failed right after a daemon restart is never published
// as "session is dead" (fix-bounce-false-complete).
func (c *Client) ProbeSession(taskID string) (daemon.SessionInfo, error) {
	var info daemon.SessionInfo
	err := c.call("Daemon.SessionStatus", &daemon.TaskIDReq{TaskID: taskID}, &info)
	return info, err
}

// Stop stops a session via RPC (full tree stop).
func (c *Client) Stop(taskID string) error { return c.StopScoped(taskID, agent.StopTree) }

func (c *Client) StopSettled(taskID string) error {
	var resp daemon.StatusResp
	if err := c.call("Daemon.StopSettledSession", &daemon.TaskIDReq{TaskID: taskID}, &resp); err != nil {
		if strings.Contains(err.Error(), "can't find method Daemon.StopSettledSession") {
			return agent.ErrSessionCoordinationUnsupported
		}
		return err
	}
	return stopReplyError(resp)
}

// StopRerenderForPID claims the bounded stop only for the identified PTY.
func (c *Client) StopRerenderForPID(taskID string, expectedPID int) error {
	if expectedPID <= 0 {
		return agent.ErrSessionNotFound
	}
	return c.stopForPID("Daemon.StopRerenderForPID", taskID, agent.StopRerender, expectedPID)
}

func (c *Client) StopTreeForPID(taskID string, expectedPID int) error {
	if expectedPID <= 0 {
		return agent.ErrSessionNotFound
	}
	return c.stopForPID("Daemon.StopTreeForPID", taskID, agent.StopTree, expectedPID)
}

func (c *Client) CheckReclaimSessionRetired(taskID string) error {
	return c.stopForPID("Daemon.StopTreeForPID", taskID, agent.StopTree, 0)
}

func (c *Client) stopForPID(method, taskID string, scope agent.StopScope, expectedPID int) error {
	var resp daemon.StatusResp
	req := &daemon.StopReq{TaskID: taskID, Scope: scope, ExpectedPID: expectedPID}
	if err := c.call(method, req, &resp); err != nil {
		if strings.Contains(err.Error(), "can't find method "+method) {
			return agent.ErrSessionCoordinationUnsupported
		}
		if scope == agent.StopTree && expectedPID > 0 {
			return fmt.Errorf("%w: %w", agent.ErrSessionStopUnconfirmed, err)
		}
		return err
	}
	if resp.Error == "" && !resp.OK {
		return agent.ErrSessionCoordinationUnsupported
	}
	return stopReplyError(resp)
}

// StopScoped stops a session via RPC with the given scope.
func (c *Client) StopScoped(taskID string, scope agent.StopScope) error {
	var resp daemon.StatusResp
	method := "Daemon.StopSession"
	if scope == agent.StopRerender {
		// Older peers treat unknown StopSession scopes as a tree stop.
		// A distinct verb fails closed on either stale RPC hop instead.
		method = "Daemon.StopRerender"
	}
	if err := c.call(method, &daemon.StopReq{TaskID: taskID, Scope: scope}, &resp); err != nil {
		if scope == agent.StopRerender && strings.Contains(err.Error(), "can't find method Daemon.StopRerender") {
			uxlog.Log("[rerender] peer lacks bounded stop task=%s; using non-escalating agent-only stop", taskID)
			slog.Info("[rerender] peer lacks bounded stop; using non-escalating agent-only stop", "task", taskID)
			return c.StopScoped(taskID, agent.StopAgentOnly)
		}
		return err
	}
	return stopReplyError(resp)
}

func stopReplyError(resp daemon.StatusResp) error {
	switch resp.Error {
	case "":
		return nil
	case agent.ErrSessionNotFound.Error():
		return agent.ErrSessionNotFound
	case agent.ErrSessionStarting.Error():
		return agent.ErrSessionStarting
	case agent.ErrSessionCoordinationUnsupported.Error():
		return agent.ErrSessionCoordinationUnsupported
	case agent.ErrSessionStopUnconfirmed.Error():
		return agent.ErrSessionStopUnconfirmed
	default:
		return fmt.Errorf("%s", resp.Error)
	}
}

// StopAll stops all sessions via RPC. Errors are silently ignored since
// StopAll is typically called during shutdown where there's no recovery path.
func (c *Client) StopAll() {
	var resp daemon.StatusResp
	_ = c.call("Daemon.StopAll", &daemon.Empty{}, &resp)
}

// Shutdown asks the daemon to shut down gracefully.
func (c *Client) Shutdown() error {
	var resp daemon.StatusResp
	err := c.call("Daemon.Shutdown", &daemon.Empty{}, &resp)
	if err != nil {
		return err
	}
	if resp.Error != "" {
		return fmt.Errorf("%s", resp.Error)
	}
	return nil
}

// updateSelfTimeout caps `go install ./...` runs. Generous to cover cold
// module downloads on a fresh GOPATH; the daemon will return sooner on
// success or compile failure.
const updateSelfTimeout = 10 * time.Minute

// UpdateSelf runs `go install ./...` against the configured Argus source path.
// Returns the combined command output and any error. The daemon is not
// restarted by this call — callers chain restartDaemon() afterward. Uses a
// long timeout because real builds can take 30s+; the default 2s rpcTimeout
// would always trip even though the daemon-side install completes.
func (c *Client) UpdateSelf() (string, error) {
	var resp daemon.UpdateSelfResp
	if err := c.callWithTimeout("Daemon.UpdateSelf", &daemon.Empty{}, &resp, updateSelfTimeout); err != nil {
		return "", err
	}
	if resp.Error != "" {
		return resp.Output, fmt.Errorf("%s", resp.Error)
	}
	return resp.Output, nil
}

// ClipboardGet fetches any agent-staged text for a task. Returns empty
// string and ok=false when nothing is staged or RPC fails.
func (c *Client) ClipboardGet(taskID string) (string, bool) {
	var resp daemon.ClipboardGetResp
	if err := c.call("Daemon.ClipboardGet", &daemon.ClipboardGetReq{TaskID: taskID}, &resp); err != nil {
		return "", false
	}
	if !resp.OK {
		return "", false
	}
	return resp.Text, true
}

// ClipboardClear removes any agent-staged text for a task.
func (c *Client) ClipboardClear(taskID string) error {
	var resp daemon.StatusResp
	if err := c.call("Daemon.ClipboardClear", &daemon.ClipboardClearReq{TaskID: taskID}, &resp); err != nil {
		return err
	}
	if resp.Error != "" {
		return fmt.Errorf("%s", resp.Error)
	}
	return nil
}

// Running returns task IDs of running sessions (nil on an RPC error — use
// RunningChecked when "no sessions" and "could not ask" must differ).
func (c *Client) Running() []string {
	ids, _ := c.RunningChecked()
	return ids
}

// RunningChecked is Running that reports the RPC error instead of folding it
// into an empty list.
func (c *Client) RunningChecked() ([]string, error) {
	var resp daemon.ListResp
	if err := c.call("Daemon.ListSessions", &daemon.Empty{}, &resp); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(resp.Sessions))
	for _, s := range resp.Sessions {
		if s.Alive {
			ids = append(ids, s.TaskID)
		}
	}
	return ids, nil
}

// Idle returns task IDs of idle sessions.
func (c *Client) Idle() []string {
	var resp daemon.ListResp
	if err := c.call("Daemon.ListSessions", &daemon.Empty{}, &resp); err != nil {
		return nil
	}
	var ids []string
	for _, s := range resp.Sessions {
		if s.Idle {
			ids = append(ids, s.TaskID)
		}
	}
	return ids
}

// RunningAndIdle returns running and idle task IDs in a single RPC call.
func (c *Client) RunningAndIdle() (running, idle []string) {
	var resp daemon.ListResp
	if err := c.call("Daemon.ListSessions", &daemon.Empty{}, &resp); err != nil {
		c.listUnhealthy.Store(true)
		return nil, nil
	}
	c.listUnhealthy.Store(false)
	running = make([]string, 0, len(resp.Sessions))
	for _, s := range resp.Sessions {
		if s.Alive {
			running = append(running, s.TaskID)
		}
		if s.Idle {
			idle = append(idle, s.TaskID)
		}
	}
	return running, idle
}

// SessionListHealthy reports whether the most recent RunningAndIdle read
// succeeded. RunningAndIdle returns (nil, nil) on an RPC error, which is
// indistinguishable from "no sessions"; callers deriving a "not running" signal
// (agent.DisconnectedIDs) must fail open when this is false.
func (c *Client) SessionListHealthy() bool { return !c.listUnhealthy.Load() }

// HasSession returns true if a session exists for the task.
func (c *Client) HasSession(taskID string) bool {
	var info daemon.SessionInfo
	if err := c.call("Daemon.SessionStatus", &daemon.TaskIDReq{TaskID: taskID}, &info); err != nil {
		return false
	}
	return info.Alive || info.PID != 0
}

// HasPendingRestart proxies Runner.HasPendingRestart over RPC. The TUI's
// handleSessionExitUI consults this when an exit notification arrives so it
// can skip the InProgress→InReview transition while the daemon is mid
// kick-restart for this task.
func (c *Client) HasPendingRestart(taskID string) bool {
	pending, _ := c.hasPendingRestart(taskID)
	return pending
}

func (c *Client) hasPendingRestart(taskID string) (bool, error) {
	var resp daemon.PendingRestartResp
	if err := c.call("Daemon.HasPendingRestart", &daemon.TaskIDReq{TaskID: taskID}, &resp); err != nil {
		return false, err
	}
	return resp.Pending, nil
}

// AttachableSession asks the owner whether an existing session is ready to reuse.
// An older peer cannot certify that a live session is safe to reattach.
func (c *Client) AttachableSession(taskID string) (agent.SessionHandle, error) {
	var resp daemon.AttachableSessionResp
	if err := c.call("Daemon.AttachableSession", &daemon.TaskIDReq{TaskID: taskID}, &resp); err != nil {
		if !strings.Contains(err.Error(), "can't find method Daemon.AttachableSession") {
			return nil, err
		}
		info, err := c.ProbeSession(taskID)
		if err != nil {
			return nil, err
		}
		if info.Alive {
			return nil, agent.ErrSessionCoordinationUnsupported
		}
		return nil, nil
	}
	if resp.Unsupported {
		return nil, agent.ErrSessionCoordinationUnsupported
	}
	if resp.Pending {
		return nil, agent.ErrSessionStarting
	}
	if resp.PID == 0 {
		return nil, nil
	}
	if sess := c.Get(taskID); sess != nil && sess.Alive() && sess.PID() == resp.PID {
		return sess, nil
	}
	uxlog.Log("client.AttachableSession: owner PID does not match local stream task=%s owner_pid=%d", taskID, resp.PID)
	return nil, agent.ErrSessionStarting
}

// StartOrReattach attaches to a settled session or requests a fresh start.
func (c *Client) StartOrReattach(task *model.Task, cfg config.Config, rows, cols uint16, resume bool) (agent.SessionHandle, bool, error) {
	if existing, err := c.AttachableSession(task.ID); err != nil || existing != nil {
		return existing, existing != nil, err
	}
	sess, err := c.Start(task, cfg, rows, cols, resume)
	if err != nil {
		return nil, false, err
	}
	return sess, false, nil
}

// KickRerender drives a kick-rerender restart through the daemon/supervisor. cfg
// is intentionally NOT shipped — the server resolves it via its own cfgFn (the
// supervisor must not need the caller's config; design decision, see plan §P2).
// The runner's pendingRestart bookkeeping (which keeps the intervening exit from
// flipping task status) MUST run server-side, so this cannot be a client-side
// Stop+Start. Against a v1 supervisor the RPC method is absent and errors; the
// caller (api.maybeKickRerender) already treats a kick error as a non-fatal
// no-op, so an older supervisor degrades to "no rerender" rather than breaking.
func (c *Client) KickRerender(task *model.Task, cfg config.Config, rows, cols uint16) error {
	if err := c.checkResidentWorkerSupported(task, cfg); err != nil {
		return err
	}
	return c.kickRerender(task, rows, cols, false, "Daemon.KickRerender", 0)
}

func (c *Client) Revive(task *model.Task, cfg config.Config, rows, cols uint16) error {
	if err := c.checkResidentWorkerSupported(task, cfg); err != nil {
		return err
	}
	return c.kickRerender(task, rows, cols, true, "Daemon.KickRerender", 0)
}

func (c *Client) KickWidthRerender(task *model.Task, cfg config.Config, rows, cols uint16) error {
	if err := c.checkResidentWorkerSupported(task, cfg); err != nil {
		return err
	}
	return c.kickRerender(task, rows, cols, false, "Daemon.KickWidthRerender", 0)
}

// KickWidthRerenderForPID has no unscoped fallback. An older peer cannot
// guarantee that it is signaling the PTY verified by the caller.
func (c *Client) KickWidthRerenderForPID(task *model.Task, cfg config.Config, rows, cols uint16, expectedPID int) error {
	if expectedPID <= 0 {
		return agent.ErrSessionNotFound
	}
	if err := c.checkResidentWorkerSupported(task, cfg); err != nil {
		return err
	}
	return c.kickRerender(task, rows, cols, false, "Daemon.KickWidthRerenderForPID", expectedPID)
}

func (c *Client) kickRerender(task *model.Task, rows, cols uint16, revive bool, method string, expectedPID int) error {
	if err := c.checkAccountSupported(task); err != nil {
		return err
	}
	if err := c.checkResidentSupported(task); err != nil {
		return err
	}
	if err := c.CheckManagedRestartSupported(task.ID); err != nil {
		return err
	}
	var resp daemon.StatusResp
	if err := c.call(method, &daemon.KickReq{
		Revive:          revive,
		MCPPort:         c.currentMCPPort(),
		TaskID:          task.ID,
		SessionID:       task.SessionID,
		Prompt:          task.Prompt,
		Project:         task.Project,
		Backend:         task.Backend,
		Model:           task.Model,
		Archetype:       task.Archetype,
		Profile:         task.Profile,
		Worktree:        task.Worktree,
		Account:         task.Account,
		Kind:            task.Kind,
		SandboxOverride: task.SandboxOverride,
		Branch:          task.Branch,
		Rows:            rows,
		Cols:            cols,
		ExpectedPID:     expectedPID,
	}, &resp); err != nil {
		if method == "Daemon.KickWidthRerender" && strings.Contains(err.Error(), "can't find method Daemon.KickWidthRerender") {
			slog.Info("[rerender] peer lacks bounded kick; using ordinary kick", "task", task.ID)
			return c.kickRerender(task, rows, cols, false, "Daemon.KickRerender", 0)
		}
		if expectedPID > 0 && strings.Contains(err.Error(), "can't find method Daemon.KickWidthRerenderForPID") {
			return agent.ErrSessionCoordinationUnsupported
		}
		return err
	}
	if resp.Error != "" {
		if expectedPID > 0 {
			for _, sentinel := range []error{agent.ErrSessionNotFound, agent.ErrSessionStarting, agent.ErrResumeUnavailable, agent.ErrSessionCoordinationUnsupported} {
				if resp.Error == sentinel.Error() {
					return sentinel
				}
			}
		}
		return fmt.Errorf("%s", resp.Error)
	}
	if resp.SessionID != "" {
		task.SessionID = resp.SessionID
	}
	return nil
}

// Recycle drives a same-task restart with a fresh (empty) context through the
// daemon/supervisor (add-coordinator-context-management D5). Mirrors
// KickRerender's wire contract exactly except resume is always false and
// the fresh task.SessionID (pinned families) rides along on RecycleReq — the
// caller (internal/daemon's RecycleRunner adapter) must already have persisted
// the fresh SessionID and task.Prompt=<seed prompt>
// before calling. Against a supervisor that predates this RPC method the call
// errors, which the caller (RecycleCoord) surfaces rather than silently
// no-ops — unlike a kick-rerender, a failed recycle must not look like
// success to the coordinator waiting on it.
func (c *Client) Recycle(task *model.Task, cfg config.Config, rows, cols uint16) error {
	if err := c.prepareLaunchPolicy(task, cfg, true); err != nil {
		return err
	}
	if err := c.checkResidentWorkerSupported(task, cfg); err != nil {
		return err
	}
	if err := c.checkAccountSupported(task); err != nil {
		return err
	}
	if err := c.checkResidentSupported(task); err != nil {
		return err
	}
	if err := c.CheckManagedRestartSupported(task.ID); err != nil {
		return err
	}
	var resp daemon.StatusResp
	if err := c.call("Daemon.Recycle", &daemon.RecycleReq{
		MCPPort:         c.currentMCPPort(),
		TaskID:          task.ID,
		SessionID:       task.SessionID,
		Prompt:          task.Prompt,
		Project:         task.Project,
		Backend:         task.Backend,
		Model:           task.Model,
		Archetype:       task.Archetype,
		Profile:         task.Profile,
		Worktree:        task.Worktree,
		Account:         task.Account,
		Kind:            task.Kind,
		SandboxOverride: task.SandboxOverride,
		Branch:          task.Branch,
		Rows:            rows,
		Cols:            cols,
	}, &resp); err != nil {
		return err
	}
	if resp.Error != "" {
		return fmt.Errorf("%s", resp.Error)
	}
	return nil
}

// NeedsInputIDs returns the locally-held needs-input set (see field doc).
func (c *Client) NeedsInputIDs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.needsInput...)
}

// SetNeedsInputIDs replaces the locally-held needs-input set.
func (c *Client) SetNeedsInputIDs(ids []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.needsInput = append([]string(nil), ids...)
}

// ListSessionInfo returns the full SessionInfo list reported by the server. The
// daemon's own sessionCore.ListSessions forwards through this when its runner is
// a supervisor-client (the daemon can't iterate the supervisor's in-process
// *agent.Session set, so it relays the supervisor's already-built SessionInfo —
// synthetic pending-restart entries included). Nil on RPC failure.
func (c *Client) ListSessionInfo() []daemon.SessionInfo {
	infos, _ := c.ListSessionInfoChecked()
	return infos
}

// ListSessionInfoChecked keeps a failed supervisor query distinct from an
// empty listing when the daemon relays it to a connected client.
func (c *Client) ListSessionInfoChecked() ([]daemon.SessionInfo, error) {
	var resp daemon.ListResp
	if err := c.call("Daemon.ListSessions", &daemon.Empty{}, &resp); err != nil {
		return nil, err
	}
	// A supervisor can list a retired process before its exit reaches the
	// daemon. Keep the task pending while the local reader is waiting for
	// that exit or its callback is applying the result.
	c.mu.Lock()
	defer c.mu.Unlock()
	listed := make(map[string]bool, len(resp.Sessions))
	for i, info := range resp.Sessions {
		if !info.Alive && (c.sessions[info.TaskID] != nil || c.finalizing[info.TaskID] != nil) {
			resp.Sessions[i] = daemon.SessionInfo{TaskID: info.TaskID, Alive: true}
		}
		listed[info.TaskID] = true
	}
	for _, sessions := range []map[string]*RemoteSession{c.sessions, c.finalizing} {
		for id := range sessions {
			if !listed[id] {
				resp.Sessions = append(resp.Sessions, daemon.SessionInfo{TaskID: id, Alive: true})
				listed[id] = true
			}
		}
	}
	return resp.Sessions, nil
}

// Hello performs the supervisor protocol handshake, returning its ProtocolVersion
// and boot identity. The daemon (P2) calls this once on connect to feature-detect
// before relying on any newer RPC/field, and to surface supervisor staleness —
// it never auto-restarts a live supervisor on version skew (design §4.4).
func (c *Client) Hello() (daemon.HelloResp, error) {
	var resp daemon.HelloResp
	if err := c.call("Daemon.Hello", &daemon.Empty{}, &resp); err != nil {
		return daemon.HelloResp{}, err
	}
	c.mu.Lock()
	c.peerProtocol = resp.ProtocolVersion
	c.peerSpawnSurface = resp.SpawnSurface
	c.mu.Unlock()
	return resp, nil
}

// WorkDir returns the working directory of a session.
func (c *Client) WorkDir(taskID string) string {
	var info daemon.SessionInfo
	if err := c.call("Daemon.SessionStatus", &daemon.TaskIDReq{TaskID: taskID}, &info); err != nil {
		return ""
	}
	return info.WorkDir
}

// call wraps c.rpc.Call with a timeout so the TUI never hangs indefinitely
// if the daemon crashes. On timeout, a background goroutine drains the
// channel when the RPC eventually completes, preventing goroutine leaks.
func (c *Client) call(method string, args, reply any) error {
	return c.callWithTimeout(method, args, reply, rpcTimeout)
}

// SignGit asks the long-lived supervisor for an SSHSIG. A cold supervisor
// may need two 1Password reads plus the service-account bootstrap.
func (c *Client) SignGit(_ context.Context, req daemon.GitSignReq) (daemon.GitSignResp, error) {
	c.mu.Lock()
	peer := c.peerProtocol
	c.mu.Unlock()
	if peer < daemon.GitSignProtocolVersion {
		return daemon.GitSignResp{}, fmt.Errorf("supervisor protocol: v%d lacks agent signing support; restart Session Supervisor from Settings", peer)
	}
	var reply daemon.GitSignResp
	err := c.callWithTimeout("Daemon.GitSign", &req, &reply, 50*time.Second)
	if errors.Is(err, ErrRPCTimeout) {
		return daemon.GitSignResp{}, errors.New("supervisor timeout: signing RPC did not answer within 50 seconds")
	}
	if err != nil {
		return daemon.GitSignResp{}, errors.New("supervisor connection: signing RPC failed or disconnected; check the session-supervisor")
	}
	return reply, nil
}

// callWithTimeout is like call but lets the caller pick the deadline. Used
// for legitimately long-running RPCs (e.g. UpdateSelf, which shells out to
// `go install`).
func (c *Client) callWithTimeout(method string, args, reply any, timeout time.Duration) error {
	return c.callWithCompletion(method, args, reply, timeout, nil)
}

func (c *Client) callWithCompletion(method string, args, reply any, timeout time.Duration, completed func(error)) error {
	// Guard the dispatch goroutine below against a client with no usable rpc
	// transport. The normal Connect'd client always has a non-nil c.rpc, but a
	// partially-constructed client (rpc never set — e.g. a test scaffold or a
	// lingering background goroutine from a teardown race) would make the
	// DETACHED goroutine deref a nil c.rpc — an unrecoverable SIGSEGV that no
	// recover can catch, surfacing as an intermittent `panic: nil pointer
	// dereference` at this line that reds-out CI. Returning an error here keeps
	// the failure on the caller's goroutine where it's handled gracefully.
	// (`||` short-circuits, so c.rpc is only read when c is non-nil.)
	if c == nil || c.rpc == nil {
		if completed != nil {
			completed(ErrClientClosed)
		}
		return ErrClientClosed
	}
	rpc := c.rpc
	ch := make(chan error, 1)
	go func() {
		err := rpc.Call(method, args, reply)
		if completed != nil {
			completed(err)
		}
		ch <- err
	}()
	select {
	case err := <-ch:
		return err
	case <-time.After(timeout):
		// Drain the channel in the background so the RPC goroutine can
		// exit when it eventually completes (e.g., socket error on daemon crash).
		c.mu.Lock()
		c.leakedCalls++
		leaked := c.leakedCalls
		c.mu.Unlock()
		uxlog.Log("client.call: RPC TIMEOUT method=%s leaked=%d", method, leaked)
		go func() {
			<-ch // wait for RPC goroutine to finish
			c.mu.Lock()
			c.leakedCalls--
			c.mu.Unlock()
		}()
		return ErrRPCTimeout
	}
}

// sessionForStart binds an explicit launch to its own output history. An old
// reader keeps its handle long enough to deliver its own exit notification.
func (c *Client) sessionForStart(taskID string, pid int) *RemoteSession {
	c.mu.Lock()
	defer c.mu.Unlock()
	if rs := c.sessions[taskID]; rs != nil && rs.Alive() && rs.PID() == pid {
		return rs
	}
	return c.newSessionLocked(taskID, daemon.SessionInfo{PID: pid})
}

func (c *Client) newSessionLocked(taskID string, info daemon.SessionInfo) *RemoteSession {
	rs := newRemoteSession(taskID, c)
	rs.pid, rs.info = info.PID, info
	c.sessions[taskID] = rs

	// Open a stream connection in the background.
	go rs.connectStream(c.sockPath)

	return rs
}

// AutoStart launches the daemon as a background process and waits for it to
// be ready. Returns a connected client or an error.
//
// The body is delegated to autoStartFork (in autostart_fork.go) so the
// test-binary backstop is the only branch exercised under `go test`.
// autoStartFork is excluded from the coverage gate because exercising it
// would re-create the exact fork bomb ErrTestBinary exists to prevent.
func AutoStart(sockPath string) (*Client, error) {
	if isTestBinary() {
		return nil, ErrTestBinary
	}
	return autoStartFork(sockPath)
}

// AutoStartSupervisor launches the session-supervisor as a detached background
// process and returns a Client connected to its socket. Mirrors AutoStart (same
// Setsid detach + socket poll); the *.test backstop keeps `go test` from
// fork-bombing by re-running the test binary as `session-supervisor start`. The
// daemon calls this on startup in supervisor mode iff no live supervisor answers
// a Ping on supervisor.sock.
func AutoStartSupervisor(sockPath string) (*Client, error) {
	if isTestBinary() {
		return nil, ErrTestBinary
	}
	return autoStartSupervisorFork(sockPath)
}

// WaitForShutdown polls until the daemon socket is gone (up to timeout).
func WaitForShutdown(sockPath string, timeout time.Duration) {
	const pollInterval = 50 * time.Millisecond
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(sockPath); os.IsNotExist(err) {
			return
		}
		time.Sleep(pollInterval)
	}
}

// Ping verifies the daemon is responsive. Returns nil on success.
func (c *Client) Ping() error {
	var resp daemon.PongResp
	return c.call("Daemon.Ping", &daemon.Empty{}, &resp)
}

// BootInfo returns the daemon's boot-time identity (binary path, content hash, and mtime).
func (c *Client) BootInfo() (daemon.BootInfoResp, error) {
	var resp daemon.BootInfoResp
	if err := c.call("Daemon.BootInfo", &daemon.Empty{}, &resp); err != nil {
		return daemon.BootInfoResp{}, err
	}
	return resp, nil
}

// forgetSession removes only the handle that owned the outgoing stream.
func (c *Client) forgetSession(rs *RemoteSession, finalizing bool) (func(string, daemon.ExitInfo), func(string, daemon.ExitInfo, agent.SessionHandle)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sessions[rs.taskID] == rs {
		delete(c.sessions, rs.taskID)
		if finalizing {
			if c.finalizing == nil {
				c.finalizing = make(map[string]*RemoteSession)
			}
			c.finalizing[rs.taskID] = rs
		}
	}
	return c.onSessionExit, c.onSessionExitOwned
}

func (c *Client) removeSessionStreamLost(rs *RemoteSession) {
	uxlog.Log("client.removeSessionStreamLost: task=%s", rs.taskID)
	fn, owned := c.forgetSession(rs, false)
	c.fireSessionExit(fn, owned, rs.taskID, daemon.ExitInfo{StreamLost: true, PID: rs.PID()}, rs)
}

// removeSession relays the outgoing process's exit. An owner-managed restart
// keeps the handle in place so existing panes can follow it.
func (c *Client) removeSession(rs *RemoteSession) (daemon.ExitInfo, bool) {
	taskID := rs.taskID
	uxlog.Log("client.removeSession: task=%s", taskID)
	info := c.sessionExitInfo(rs)
	if info.StreamLost || !info.PendingRestart {
		c.finishSession(rs, info)
		return info, false
	}
	if !c.relayRestartExit(rs, info) {
		rs.close()
		return info, false
	}
	return info, true
}

func (c *Client) relayRestartExit(rs *RemoteSession, info daemon.ExitInfo) bool {
	c.mu.Lock()
	fn, owned := c.onSessionExit, c.onSessionExitOwned
	current := c.sessions[rs.taskID] == rs
	c.mu.Unlock()
	if current {
		c.fireSessionExit(fn, owned, rs.taskID, info, rs)
	}
	return current
}

func (c *Client) finishSession(rs *RemoteSession, info daemon.ExitInfo) {
	rs.close()
	fn, owned := c.forgetSession(rs, !info.StreamLost)
	c.fireSessionExit(fn, owned, rs.taskID, info, rs)
	c.mu.Lock()
	if c.finalizing[rs.taskID] == rs {
		delete(c.finalizing, rs.taskID)
	}
	c.mu.Unlock()
}

func (c *Client) sessionExitInfo(rs *RemoteSession) daemon.ExitInfo {
	return c.exitInfoForPID(rs.taskID, rs.PID())
}

// ObservedSessionExit returns the owner's retained exit record for pid.
func (c *Client) ObservedSessionExit(taskID string, pid int) (daemon.ExitInfo, error) {
	if pid <= 0 {
		return daemon.ExitInfo{StreamLost: true}, nil
	}
	return c.exitInfoForPIDChecked(taskID, pid)
}

func (c *Client) exitInfoForPID(taskID string, pid int) daemon.ExitInfo {
	info, _ := c.exitInfoForPIDChecked(taskID, pid)
	return info
}

func (c *Client) exitInfoForPIDChecked(taskID string, pid int) (daemon.ExitInfo, error) {
	var info daemon.ExitInfo
	err := c.call("Daemon.GetExitInfo", &daemon.TaskIDReq{TaskID: taskID, ExpectedPID: pid}, &info)
	if err != nil || info.NoEvidenceOfExit() || (pid > 0 && info.PID > 0 && info.PID != pid) {
		// A missing result or an exit from a different process cannot settle
		// this handle. Older peers may still return a zero-value reply.
		info = daemon.ExitInfo{StreamLost: true, PID: pid}
	}
	uxlog.Log("client.sessionExitInfo: task=%s pid=%d exitPID=%d err=%v rpcErr=%v stopped=%v streamLost=%v lastOutput=%d bytes",
		taskID, pid, info.PID, info.Err, err, info.Stopped, info.StreamLost, len(info.LastOutput))
	return info, err
}

// SetFocused notifies the daemon that the TUI has entered or left agent view
// for a task. Fire-and-forget in a goroutine: focus signals are best-effort
// and must never block the TUI main goroutine. Implements focusTrackerIface
// in internal/tui so the daemon client can be wired directly to App.SetFocusTracker.
func (c *Client) SetFocused(taskID string, focused bool) {
	go func() {
		var empty daemon.Empty
		if err := c.call("Daemon.SetFocused", &daemon.SetFocusedReq{TaskID: taskID, Focused: focused}, &empty); err != nil {
			uxlog.Log("client.SetFocused: task=%s focused=%v err=%v", taskID, focused, err)
		}
	}()
}

// AccountUsage reads the daemon's per-account usage readings.
func (c *Client) AccountUsage() (map[string]usagebudget.Reading, error) {
	var usage map[string]usagebudget.Reading
	err := c.call("Daemon.AccountUsage", &daemon.Empty{}, &usage)
	return usage, err
}

// ProviderUsage reads cached display windows and retries once after a daemon bounce.
func (c *Client) ProviderUsage() (model.ProviderUsage, error) {
	return resilient(c, func(conn *Client) (model.ProviderUsage, error) {
		var out model.ProviderUsage
		if err := conn.call("Daemon.ProviderUsage", &daemon.Empty{}, &out); err != nil {
			return model.ProviderUsage{}, err
		}
		return out, nil
	})
}

// RoutingUsage reads the daemon's tier-routing readings (Claude per account
// plus Codex).
func (c *Client) RoutingUsage() (backendtier.Usage, error) {
	var usage backendtier.Usage
	err := c.call("Daemon.RoutingUsage", &daemon.Empty{}, &usage)
	return usage, err
}

// RoutingUsageFresh asks the daemon to probe usage now (debounced) and returns
// the result. It can outlast the normal RPC deadline: a probe round may take
// several seconds (the daemon caps it at 5s).
func (c *Client) RoutingUsageFresh() (backendtier.Usage, error) {
	var usage backendtier.Usage
	err := c.callWithTimeout("Daemon.RoutingUsageFresh", &daemon.Empty{}, &usage, 15*time.Second)
	return usage, err
}

// RoutingUsageResilient is RoutingUsage that survives a daemon bounce. This
// client's connection is never re-dialed, so after the daemon restarts every
// call on it fails with "connection is shut down" and tier routing in the TUI
// silently saw every account as unknown (fail-open → the depleted default
// account). On failure it asks the socket once through a short-lived fresh
// connection; the original error is returned if that also fails.
func (c *Client) RoutingUsageResilient() (backendtier.Usage, error) {
	return c.resilientUsage((*Client).RoutingUsage)
}

// RoutingUsageFreshResilient is RoutingUsageFresh with the same
// reconnect-once behavior as RoutingUsageResilient.
func (c *Client) RoutingUsageFreshResilient() (backendtier.Usage, error) {
	return c.resilientUsage((*Client).RoutingUsageFresh)
}

func (c *Client) resilientUsage(call func(*Client) (backendtier.Usage, error)) (backendtier.Usage, error) {
	return resilient(c, call)
}

// AccountUsageResilient is AccountUsage with the same reconnect-once behavior
// as RoutingUsageResilient: AccountUsageSource is bound to the client dialed
// at TUI startup, which is dead after any daemon bounce.
func (c *Client) AccountUsageResilient() (map[string]usagebudget.Reading, error) {
	return resilient(c, (*Client).AccountUsage)
}

// resilient runs call on c, and on failure once more over a short-lived fresh
// connection to c's socket. The original error is returned if that also fails.
func resilient[T any](c *Client, call func(*Client) (T, error)) (T, error) {
	usage, err := call(c)
	if err == nil || c == nil || c.sockPath == "" {
		return usage, err
	}
	fresh, derr := Connect(c.sockPath)
	if derr != nil {
		uxlog.Log("[routing] usage RPC failed (%v) and fresh dial failed: %v", err, derr)
		return usage, err
	}
	defer func() { _ = fresh.Close() }()
	u2, ferr := call(fresh)
	if ferr != nil {
		uxlog.Log("[routing] usage RPC failed (%v) and fresh-connection retry failed: %v", err, ferr)
		return usage, err
	}
	uxlog.Log("[routing] usage RPC recovered over a fresh daemon connection after: %v", err)
	return u2, nil
}

// AccountUsageSource adapts AccountUsage for agent.SetAccountUsageSource. A
// failed read (an older daemon, a dropped socket) logs and reports every
// account unknown.
func (c *Client) AccountUsageSource() func(config.Config) map[string]usagebudget.Reading {
	return func(config.Config) map[string]usagebudget.Reading {
		usage, err := c.AccountUsageResilient()
		if err != nil {
			uxlog.Log("[account] usage read from daemon failed, treating every account as unknown: %v", err)
			return nil
		}
		return usage
	}
}
