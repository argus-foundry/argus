package client

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/daemon"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

// These tests wire the REAL stack end-to-end: an in-process daemon.Supervisor
// over a temp socket, a daemon-client (*Client) pointed at it, and a daemon.Daemon
// that mounts that client as its runner (UseSupervisorRunner). They prove the
// supervisor→daemon boundary actually DELIVERS the right ExitInfo so the #707
// flip lands, and that output tees supervisor→daemon→TUI. The deterministic
// matrix at the daemon's handleSessionExit sink lives in internal/daemon.
//
// Test names are deliberately short — t.TempDir() embeds the test name in the
// Unix socket path and macOS caps sun_path at 104 bytes.

// supE2E spins a Supervisor + a connected supervisor-client + a Daemon that uses
// that client. Returns (daemon, supervisor-client, db). The daemon does NOT Serve
// (not needed for the exit relay); the TEE test starts its own daemon listener.
func supE2E(t *testing.T) (*daemon.Daemon, *Client, *db.DB) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { database.Close() }) //nolint:errcheck

	supSock := filepath.Join(t.TempDir(), "s.sock")
	sup := daemon.NewSupervisor(database.Config) // cfgFn = DB config (P1 path)
	serveTestServer(t, sup, supSock)
	waitFile(t, supSock)

	sc, err := Connect(supSock)
	testutil.NoError(t, err)
	t.Cleanup(func() { sc.Close() }) //nolint:errcheck

	d := daemon.New(database)
	d.UseSupervisorRunner(sc) // d.runner = sc; sc.OnSessionExit → d.handleSessionExit
	return d, sc, database
}

func TestSupSignRPC(t *testing.T) {
	_, client, _ := supE2E(t)
	req := daemon.GitSignReq{Token: "test", Namespace: "git", Data: []byte("commit")}
	client.peerProtocol = daemon.GitSignProtocolVersion - 1
	_, err := client.SignGit(context.Background(), req)
	testutil.Contains(t, err.Error(), "lacks agent signing support")

	hello, err := client.Hello()
	testutil.NoError(t, err)
	testutil.True(t, hello.ProtocolVersion >= daemon.GitSignProtocolVersion)
	reply, err := client.SignGit(context.Background(), req)
	testutil.NoError(t, err)
	testutil.Contains(t, reply.Failure, "supervisor auth: local master token unavailable")
	testutil.Equal(t, len(reply.Signature), 0)
}

// A pi-backend StartSession gets piStartTimeout at both RPC hops (the
// per-backend override in startTimeoutFor, not a flat bump for every
// backend). This test crosses TUI→daemon→supervisor and waits beyond the
// ordinary short default deadline before the launch completes, proving the
// override reaches the daemon→supervisor hop too — both hops go through the
// same Client.Start. Passes the real database.Config() (not an empty
// config.Config{}) so startTimeoutFor can actually resolve "slow-pi" to the
// pi backend, matching how cfg is populated in production (a.db.Config() /
// d.db.Config()), not a test shortcut.
func TestSupSlowStart(t *testing.T) {
	d, _, database := supE2E(t)
	cmdPath := filepath.Join(t.TempDir(), "pi")
	testutil.NoError(t, os.WriteFile(cmdPath, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755))
	testutil.NoError(t, database.SetBackend("slow-pi", config.Backend{Command: cmdPath}))
	restore := agent.SetPrelaunchForTest(func(ctx context.Context, _ *model.Task, _ config.Config) error {
		timer := time.NewTimer(rpcTimeout + 100*time.Millisecond)
		defer timer.Stop()
		select {
		case <-timer.C:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	t.Cleanup(restore)

	sockPath := filepath.Join(t.TempDir(), "d.sock")
	serveTestServer(t, d, sockPath)
	waitFile(t, sockPath)
	c, err := Connect(sockPath)
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	task := &model.Task{ID: "slow-start", Backend: "slow-pi", Worktree: t.TempDir()}
	start := time.Now()
	sess, err := c.Start(task, database.Config(), 24, 80, false)
	testutil.NoError(t, err)
	testutil.True(t, time.Since(start) > rpcTimeout)
	testutil.True(t, sess.PID() > 0)
	testutil.NoError(t, c.Stop(task.ID))
}

// TestSupInnerAmbiguous pins the fix for the daemon->supervisor hop losing
// the ambiguous-timeout signal: sessionCore.StartSession used to flatten
// ANY c.runner.Start error (including one already wrapping
// agent.ErrStartAmbiguous from the daemon's own inner RPC hop to the
// supervisor) into a plain resp.Error string, so the outer TUI->daemon
// Client.Start would see resp.Error != "" and return a definitive-looking
// error that CreateAndStart would unwind on — exactly the case this whole
// fix exists to prevent, just one hop further out.
//
// Deterministic by construction rather than by racing two timers: the INNER
// hop (daemon->supervisor) resolves the default short rpcTimeout for this
// backend (registered in the shared DB under a non-pi command), while the
// OUTER hop (this test's own c.Start call) is given a fabricated cfg — never
// sent over the wire, only used to pick c's OWN local timeout — that
// resolves the SAME backend name to a pi command, giving it piStartTimeout.
// The mocked prelaunch sleeps longer than the inner default but well under
// piStartTimeout, so the inner hop times out first and the daemon replies
// to the outer hop with an ordinary (non-timeout) RPC response carrying
// resp.Ambiguous — never racing the outer hop's own deadline at all.
//
// After asserting the ambiguous error, the test polls sc (the direct
// supervisor client) until the session it left running in the background
// actually appears — proving the point of the whole fix (the daemon-side
// start really did keep going past the client's abandoned wait) AND
// avoiding a real data race: agent.SetPrelaunchForTest's restore mutates a
// package-level var, which must not happen while the supervisor's own
// still-in-flight goroutine is still reading it.
func TestSupInnerAmbiguous(t *testing.T) {
	d, sc, database := supE2E(t)
	cmdPath := filepath.Join(t.TempDir(), "notpi")
	testutil.NoError(t, os.WriteFile(cmdPath, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755))
	// The DB (and so the daemon's own cfgFn, used for the inner daemon->supervisor
	// hop) resolves "mixed" to a non-pi command -> default rpcTimeout inside.
	testutil.NoError(t, database.SetBackend("mixed", config.Backend{Command: cmdPath}))
	restore := agent.SetPrelaunchForTest(func(ctx context.Context, _ *model.Task, _ config.Config) error {
		timer := time.NewTimer(rpcTimeout + 500*time.Millisecond)
		defer timer.Stop()
		select {
		case <-timer.C:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})

	sockPath := filepath.Join(t.TempDir(), "d.sock")
	serveTestServer(t, d, sockPath)
	waitFile(t, sockPath)
	c, err := Connect(sockPath)
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })

	// The OUTER cfg is fabricated and never sent to the daemon — it only
	// steers THIS client's own startTimeoutFor call to resolve "mixed" as pi,
	// giving the outer hop piStartTimeout while the daemon internally
	// resolves the same backend NAME to the real non-pi command above.
	outerCfg := config.Config{Backends: map[string]config.Backend{
		"mixed": {Command: "pi"},
	}}
	task := &model.Task{ID: "inner-ambiguous", Backend: "mixed", Worktree: t.TempDir()}
	_, err = c.Start(task, outerCfg, 24, 80, false)
	testutil.Error(t, err)
	testutil.True(t, errors.Is(err, agent.ErrStartAmbiguous))
	testutil.False(t, errors.Is(err, ErrRPCTimeout)) // this hop's OWN call never timed out

	// Wait for the supervisor's background start (the one the ambiguous
	// error above didn't wait for) to actually land before restoring the
	// mocked prelaunch — restoring while that goroutine is still running it
	// would race the package-level var.
	deadline := time.Now().Add(5 * time.Second)
	for {
		info, probeErr := sc.ProbeSession(task.ID)
		testutil.NoError(t, probeErr)
		if info.Alive && info.PID > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the reserved launch did not publish a PID")
		}
		time.Sleep(20 * time.Millisecond)
	}
	restore()
	testutil.NoError(t, sc.Stop(task.ID))
}

func waitFile(t *testing.T, path string) {
	t.Helper()
	// Every caller supplies a test-owned Unix socket. Bind creates its file
	// before listen completes, so Stat alone races a following Connect.
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		conn, err := net.DialTimeout("unix", path, 100*time.Millisecond)
		if err == nil {
			testutil.NoError(t, conn.Close())
			return
		}
		select {
		case <-deadline.C:
			t.Fatalf("socket %s did not accept connections", path)
		case <-tick.C:
		}
	}
}

func waitStatus(t *testing.T, database *db.DB, taskID string, want model.Status) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		got, err := database.Get(taskID)
		testutil.NoError(t, err)
		if got.Status == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	got, _ := database.Get(taskID)
	t.Fatalf("task %s: status %v, want %v", taskID, got.Status, want)
}

// startE2E adds an InProgress task with the given backend command and starts it
// through the supervisor-client (which RPCs StartSession to the supervisor).
func startE2E(t *testing.T, d *daemon.Daemon, sc *Client, database *db.DB, id, cmd string) *model.Task {
	t.Helper()
	bk := "be-" + id
	testutil.NoError(t, database.SetBackend(bk, config.Backend{Command: cmd}))
	task := &model.Task{ID: id, Name: id, Status: model.StatusInProgress, Backend: bk, Worktree: t.TempDir()}
	testutil.NoError(t, database.Add(task))
	// cfg arg is ignored on the wire — the supervisor resolves config via its cfgFn.
	_, err := sc.Start(task, config.Config{}, 24, 80, false)
	testutil.NoError(t, err)
	return task
}

// TestSupColdStart exercises the cold-start ordering the daemon performs in
// supervisor mode (the P4 default): no daemon, no supervisor → first launch must
// (1) fail to Connect to an absent supervisor socket, (2) take the auto-start
// path — which under `go test` the fork-bomb backstop REFUSES (ErrTestBinary)
// rather than re-exec the test binary as `session-supervisor start`; in
// production it Setsid-forks the real binary — and (3) once a supervisor is up,
// Connect succeeds, the daemon mounts it (supervisor mode ACTIVE), and a session
// round-trips through it. We never fork a real supervisor: after asserting the
// backstop we stand up an in-process Supervisor on the same socket to stand in
// for the just-started process.
func TestSupColdStart(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { database.Close() }) //nolint:errcheck

	supSock := filepath.Join(t.TempDir(), "s.sock")

	// 1. Cold: nothing is listening — Connect fails (no live supervisor).
	if _, cerr := Connect(supSock); cerr == nil {
		t.Fatal("Connect to an absent supervisor socket must fail")
	}

	// 2. The cold-start path then auto-starts one. The *.test fork-bomb backstop
	//    must refuse here — proving a test run never spawns a real supervisor.
	if _, aerr := AutoStartSupervisor(supSock); !errors.Is(aerr, ErrTestBinary) {
		t.Fatalf("AutoStartSupervisor under test = %v, want ErrTestBinary", aerr)
	}

	// 3. Stand in for the just-started supervisor: a real in-process Supervisor on
	//    the same socket. Connect now succeeds and the version handshake matches.
	sup := daemon.NewSupervisor(database.Config)
	serveTestServer(t, sup, supSock)
	waitFile(t, supSock)

	sc, err := Connect(supSock)
	testutil.NoError(t, err)
	t.Cleanup(func() { sc.Close() }) //nolint:errcheck

	hello, herr := sc.Hello()
	testutil.NoError(t, herr)
	testutil.Equal(t, daemon.SupervisorProtocolMatch(hello), true)

	// 4. Mount it: supervisor mode is now active — the daemon drives agents
	//    through the supervisor-client, not an in-process runner.
	d := daemon.New(database)
	d.UseSupervisorRunner(sc)
	testutil.Equal(t, d.Runner() == agent.SessionRunner(sc), true)

	// 5. A session started cold round-trips supervisor→daemon to Complete.
	task := startE2E(t, d, sc, database, "cold", "sh -c 'sleep 0.2; echo bye'")
	waitStatus(t, database, task.ID, model.StatusComplete)
}

// TestSupClean: a clean (zero-exit) agent → the daemon flips the task Complete.
func TestSupClean(t *testing.T) {
	d, sc, database := supE2E(t)
	task := startE2E(t, d, sc, database, "clean", "sh -c 'sleep 0.3; echo bye'")
	waitStatus(t, database, task.ID, model.StatusComplete)
}

// TestSupCrash: a non-zero exit → the daemon flips the task InReview, never Complete.
func TestSupCrash(t *testing.T) {
	d, sc, database := supE2E(t)
	task := startE2E(t, d, sc, database, "crash", "sh -c 'sleep 0.3; exit 1'")
	waitStatus(t, database, task.ID, model.StatusInReview)
}

// TestSupCrashRelayErr is the relay-level #707 proof: a REAL non-zero exit
// through the supervisor must deliver an ExitInfo carrying the exit error
// (Err != "", CleanExit()==false), never an empty/clean one. P2's matrix tested
// handleSessionExit with SYNTHETIC ExitInfo, so it never exercised the
// supervisor→GetExitInfo fetch — which once raced the supervisor's exit-info
// cache write: if the stream EOF (handleConn's conn close on handleStream's
// sess.Done() return) beat onFinish's cache, GetExitInfo returned "not found" →
// a zero-value ExitInfo → CleanExit()==true → the crashed task wrongly flipped
// Complete. handleStream now waits for the cache before returning, so the EOF
// the client observes is always post-cache. We wire our OWN onSessionExit to
// capture the ExitInfo the relay actually delivered and assert it carries the
// crash error.
func TestSupCrashRelayErr(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { database.Close() }) //nolint:errcheck

	supSock := filepath.Join(t.TempDir(), "s.sock")
	sup := daemon.NewSupervisor(database.Config)
	serveTestServer(t, sup, supSock)
	waitFile(t, supSock)

	sc, err := Connect(supSock)
	testutil.NoError(t, err)
	t.Cleanup(func() { sc.Close() }) //nolint:errcheck

	got := make(chan daemon.ExitInfo, 1)
	sc.OnSessionExit(func(_ string, info daemon.ExitInfo) { got <- info })

	bk := "be-crashrelay"
	testutil.NoError(t, database.SetBackend(bk, config.Backend{Command: "sh -c 'exit 7'"}))
	task := &model.Task{ID: "crashrelay", Name: "crashrelay", Status: model.StatusInProgress, Backend: bk, Worktree: t.TempDir()}
	testutil.NoError(t, database.Add(task))
	_, err = sc.Start(task, config.Config{}, 24, 80, false)
	testutil.NoError(t, err)

	select {
	case info := <-got:
		if info.Err == "" {
			t.Fatalf("crash relay delivered empty Err (StreamLost=%v, CleanExit=%v) — #707 violation: a crashed task would flip Complete", info.StreamLost, info.CleanExit())
		}
		testutil.Equal(t, info.StreamLost, false)
		testutil.Equal(t, info.CleanExit(), false)
	case <-time.After(10 * time.Second):
		t.Fatal("no exit relay delivered within 10s")
	}
}

// TestSupRelayOwner: the relay hands the daemon the EXITING session handle even
// though the client drops it from its map first, so the daemon can stamp its
// exit-info cache with the producing session (identity-based staleness).
func TestSupRelayOwner(t *testing.T) {
	d, sc, database := supE2E(t)
	_ = d
	got := make(chan agent.SessionHandle, 1)
	sc.OnSessionExitOwned(func(_ string, _ daemon.ExitInfo, owner agent.SessionHandle) { got <- owner })
	bk := "be-relayowner"
	testutil.NoError(t, database.SetBackend(bk, config.Backend{Command: "sh -c 'sleep 30'"}))
	task := &model.Task{ID: "relayowner", Name: "relayowner", Status: model.StatusInProgress, Backend: bk, Worktree: t.TempDir()}
	testutil.NoError(t, database.Add(task))
	sess, err := sc.Start(task, config.Config{}, 24, 80, false)
	testutil.NoError(t, err)
	testutil.NoError(t, sc.Stop(task.ID))
	select {
	case owner := <-got:
		testutil.True(t, owner == sess)
	case <-time.After(10 * time.Second):
		t.Fatal("no exit relay delivered within 10s")
	}
}

// TestSupStop: an explicit stop → the daemon flips the task InReview.
func TestSupStop(t *testing.T) {
	d, sc, database := supE2E(t)
	task := startE2E(t, d, sc, database, "stop", "sh -c 'sleep 30'")
	// Give the stream a moment to subscribe, then stop through the supervisor.
	time.Sleep(200 * time.Millisecond)
	testutil.NoError(t, sc.Stop(task.ID))
	waitStatus(t, database, task.ID, model.StatusInReview)
}

func TestSupLateExit(t *testing.T) {
	d, sc, database := supE2E(t)
	// Delay the real supervisor EOF relay at the scheduling boundary,
	// after the client received the supervisor's actual GetExitInfo reply.
	arrived, release, delivered := make(chan daemon.ExitInfo, 1), make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	sc.mu.Lock()
	relay := sc.onSessionExitOwned
	sc.mu.Unlock()
	first := true
	var relayMu sync.Mutex
	sc.OnSessionExitOwned(func(id string, info daemon.ExitInfo, owner agent.SessionHandle) {
		relayMu.Lock()
		delay := first
		first = false
		relayMu.Unlock()
		if delay {
			arrived <- info
			<-release
		}
		relay(id, info, owner)
		if delay {
			close(delivered)
		}
	})

	task := startE2E(t, d, sc, database, "late-exit", "printf 'ready\\n'; exec sleep 30")
	old := sc.Get(task.ID)
	oldPID := old.PID()
	testutil.NoError(t, database.RecordResumedSession(task.ID, oldPID, "", ""))
	deadline := time.Now().Add(3 * time.Second)
	for old.TotalWritten() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	testutil.Contains(t, string(old.RecentOutput()), "ready")
	testutil.NoError(t, sc.StopSettled(task.ID))
	testutil.NoError(t, database.RecordSessionStop(task.ID))
	select {
	case info := <-arrived:
		testutil.True(t, info.Stopped)
		testutil.False(t, info.StreamLost)
		testutil.Equal(t, info.PID, oldPID)
	case <-time.After(3 * time.Second):
		t.Fatal("outgoing supervisor exit was not delivered")
	}

	// The exit receipt is published before the supervisor retires its slot.
	// Keep the daemon relay delayed, but wait for that independent retirement
	// before starting the replacement whose state the late relay must preserve.
	retired := time.NewTicker(10 * time.Millisecond)
	defer retired.Stop()
	retireDeadline := time.NewTimer(3 * time.Second)
	defer retireDeadline.Stop()
	for err := sc.CheckReclaimSessionRetired(task.ID); err != nil; err = sc.CheckReclaimSessionRetired(task.ID) {
		if !errors.Is(err, agent.ErrSessionStarting) {
			t.Fatalf("checking outgoing session retirement: %v", err)
		}
		select {
		case <-retired.C:
		case <-retireDeadline.C:
			t.Fatal("supervisor did not retire the outgoing session slot")
		}
	}

	unlock, err := database.LockSessionMutation(t.Context(), task.ID)
	testutil.NoError(t, err)
	next, attached, err := sc.StartOrReattach(task, database.Config(), 24, 80, false)
	if err != nil {
		unlock()
		t.Fatalf("starting replacement session: %v", err)
	}
	testutil.False(t, attached)
	testutil.True(t, next.PID() != oldPID)
	testutil.NoError(t, database.RecordResumedSession(task.ID, next.PID(), "", ""))
	unlock()
	t.Cleanup(func() { _ = sc.Stop(task.ID) })
	testutil.NoError(t, d.Clipboard().Set(task.ID, "replacement output"))

	close(release)
	select {
	case <-delivered:
	case <-time.After(3 * time.Second):
		t.Fatal("outgoing relay did not finish")
	}
	current, err := database.Get(task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, current.AgentPID, next.PID())
	testutil.Equal(t, current.Status, model.StatusInProgress)
	info, err := sc.ProbeSession(task.ID)
	testutil.NoError(t, err)
	testutil.True(t, info.Alive)
	testutil.Equal(t, info.PID, next.PID())
	staged, ok := d.Clipboard().Get(task.ID)
	testutil.True(t, ok)
	testutil.Equal(t, staged, "replacement output")
}

func TestSupReclaim(t *testing.T) {
	d, sc, database := supE2E(t)
	for _, tc := range []struct {
		id        string
		pidOffset int
		want      model.Status
	}{
		{id: "reclaim-matching", want: model.StatusComplete},
		{id: "reclaim-stale", pidOffset: 1, want: model.StatusInReview},
	} {
		task := startE2E(t, d, sc, database, tc.id, "printf 'ready\\n'; exec sleep 30")
		sess := sc.Get(task.ID)
		testutil.NoError(t, database.RecordResumedSession(task.ID, sess.PID(), "", ""))
		testutil.NoError(t, database.SetArchived(task.ID, true))
		armed, err := database.ArmHeraReclaimStop(task.ID, sess.PID()+tc.pidOffset)
		testutil.NoError(t, err)
		testutil.True(t, armed)
		deadline := time.Now().Add(3 * time.Second)
		for sess.TotalWritten() == 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		testutil.Contains(t, string(sess.RecentOutput()), "ready")
		testutil.NoError(t, sc.StopSettled(task.ID))
		waitStatus(t, database, task.ID, tc.want)
	}
}

func TestSupKickFail(t *testing.T) {
	d, sc, database := supE2E(t)
	task := startE2E(t, d, sc, database, "kick-fail", "printf 'ready\\n'; exec sleep 30")
	sess := sc.Get(task.ID)
	oldPID := sess.PID()
	deadline := time.Now().Add(3 * time.Second)
	for sess.TotalWritten() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	testutil.Contains(t, string(sess.RecentOutput()), "ready")
	entered, finish := make(chan struct{}), make(chan struct{})
	restore := agent.SetPrelaunchForTest(func(ctx context.Context, _ *model.Task, _ config.Config) error {
		close(entered)
		select {
		case <-finish:
			return errors.New("test restart failure")
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	t.Cleanup(restore)

	testutil.NoError(t, sc.KickWidthRerenderForPID(task, database.Config(), 30, 105, oldPID))
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("restart did not begin")
	}
	observed, err := sc.ProbeSession(task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, observed.RestartFromPID, oldPID)
	close(finish)
	waitStatus(t, database, task.ID, model.StatusInReview)
	ended := sc.sessionExitInfo(sess.(*RemoteSession))
	testutil.Equal(t, ended.PID, oldPID)
	testutil.False(t, ended.PendingRestart)
	testutil.False(t, ended.StreamLost)
	testutil.Contains(t, ended.Err, "test restart failure")

	fresh, err := Connect(sc.sockPath)
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = fresh.Close() })
	relayed := make(chan daemon.ExitInfo, 1)
	fresh.OnSessionExit(func(_ string, info daemon.ExitInfo) { relayed <- info })
	fresh.AttachObservedSession(observed)
	select {
	case exit := <-relayed:
		testutil.Equal(t, exit.PID, oldPID)
		testutil.False(t, exit.StreamLost)
		testutil.False(t, exit.PendingRestart)
	case <-time.After(5 * time.Second):
		t.Fatal("startup relay dropped a completed restart failure")
	}
}

func TestSupKickFast(t *testing.T) {
	d, sc, database := supE2E(t)
	task := startE2E(t, d, sc, database, "fast", "printf 'ready\\n'; exec sleep 30")
	sess := sc.Get(task.ID)
	oldPID := sess.PID()
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(string(sess.RecentOutput()), "ready") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	testutil.Contains(t, string(sess.RecentOutput()), "ready")

	// Pause the existing reader at its outgoing exit callback until the
	// supervisor has observed that the replacement really exited.
	arrived, release := make(chan struct{}), make(chan struct{})
	sc.mu.Lock()
	relay := sc.onSessionExitOwned
	sc.mu.Unlock()
	var first sync.Once
	sc.OnSessionExitOwned(func(id string, info daemon.ExitInfo, owner agent.SessionHandle) {
		if info.PID == oldPID && info.PendingRestart {
			first.Do(func() {
				close(arrived)
				<-release
			})
		}
		relay(id, info, owner)
	})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	testutil.NoError(t, database.SetBackend(task.Backend, config.Backend{Command: "printf 'replacement failed\\n'; exit 7"}))
	testutil.NoError(t, sc.KickWidthRerenderForPID(task, database.Config(), 30, 105, oldPID))
	select {
	case <-arrived:
	case <-time.After(3 * time.Second):
		t.Fatal("the outgoing exit was lost after the replacement launched")
	}
	deadline = time.Now().Add(3 * time.Second)
	var successorPID int
	for time.Now().Before(deadline) {
		info, err := sc.ProbeSession(task.ID)
		testutil.NoError(t, err)
		if !info.Alive && info.LastExitPID != 0 && info.LastExitPID != oldPID {
			successorPID = info.LastExitPID
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if successorPID == 0 {
		t.Fatal("replacement did not launch and exit")
	}
	close(release)
	waitStatus(t, database, task.ID, model.StatusInReview)
	exit := sc.sessionExitInfo(sess.(*RemoteSession))
	testutil.Equal(t, exit.PID, successorPID)
	testutil.False(t, exit.PendingRestart)
	testutil.False(t, exit.StreamLost)
	testutil.Contains(t, exit.Err, "exit status 7")
	testutil.Contains(t, string(exit.LastOutput), "replacement failed")
}

func TestSupKicks(t *testing.T) {
	d, sc, database := supE2E(t)
	savedBackoff := streamBackoffPtr.Load()
	backoff := []time.Duration{30 * time.Millisecond, 100 * time.Millisecond, 250 * time.Millisecond}
	streamBackoffPtr.Store(&backoff)
	t.Cleanup(func() { streamBackoffPtr.Store(savedBackoff) })

	task := startE2E(t, d, sc, database, "kicks", "printf 'ready %s\\n' \"$$\"; exec sleep 30")
	sock := filepath.Join(t.TempDir(), "d.sock")
	serveTestServer(t, d, sock)
	waitFile(t, sock)
	c, err := Connect(sock)
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	sess := c.Get(task.ID)
	if sess == nil {
		t.Fatal("initial session did not attach")
	}
	t.Cleanup(func() { _ = sc.Stop(task.ID) })
	waitForProcess := func(previous int) int {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) && sess.Alive() {
			pid := sess.PID()
			if pid != previous && strings.Contains(string(sess.RecentOutput()), fmt.Sprintf("ready %d", pid)) {
				return pid
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("existing terminal stopped following the session after PID %d", previous)
		return 0
	}
	pid := waitForProcess(0)
	for range len(backoff) + 2 {
		testutil.NoError(t, c.KickWidthRerenderForPID(task, database.Config(), 30, 105, pid))
		pid = waitForProcess(pid)
		testutil.Equal(t, c.Get(task.ID), sess)
	}
}

func TestSupKickSlow(t *testing.T) {
	d, sc, database := supE2E(t)
	savedBackoff := streamBackoffPtr.Load()
	backoff := []time.Duration{15 * time.Millisecond, 30 * time.Millisecond}
	streamBackoffPtr.Store(&backoff)
	t.Cleanup(func() { streamBackoffPtr.Store(savedBackoff) })

	task := startE2E(t, d, sc, database, "slow-kick", "printf 'ready\\n'; exec sleep 30")
	sess := sc.Get(task.ID)
	pid := sess.PID()
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(string(sess.RecentOutput()), "ready") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	testutil.Contains(t, string(sess.RecentOutput()), "ready")

	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	resume := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(resume)
	restore := agent.SetPrelaunchForTest(func(ctx context.Context, _ *model.Task, _ config.Config) error {
		close(entered)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	t.Cleanup(restore)

	testutil.NoError(t, database.SetBackend(task.Backend, config.Backend{Command: "printf 'successor\\n'; exit 7"}))
	testutil.NoError(t, sc.KickWidthRerenderForPID(task, database.Config(), 30, 105, pid))
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("replacement did not enter prelaunch")
	}
	fresh, err := Connect(sc.sockPath)
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = fresh.Close() })
	freshSession := fresh.Get(task.ID)
	testutil.NotNil(t, freshSession)
	testutil.Equal(t, freshSession.PID(), 0)
	snapshots, err := fresh.ListSessionInfoChecked()
	testutil.NoError(t, err)
	testutil.Equal(t, len(snapshots), 1)
	testutil.Equal(t, snapshots[0].RestartFromPID, pid)
	freshExit := make(chan daemon.ExitInfo, 1)
	fresh.OnSessionExit(func(_ string, info daemon.ExitInfo) {
		if !info.PendingRestart {
			freshExit <- info
		}
	})
	// Keep the exact restart pending longer than the whole transport budget.
	time.Sleep(200 * time.Millisecond)
	testutil.True(t, sess.Alive())
	testutil.True(t, freshSession.Alive())
	testutil.DeepEqual(t, sc.Running(), []string{task.ID})
	resume()

	waitStatus(t, database, task.ID, model.StatusInReview)
	exit := sc.sessionExitInfo(sess.(*RemoteSession))
	testutil.True(t, exit.PID > 0 && exit.PID != pid)
	testutil.False(t, exit.StreamLost)
	testutil.Contains(t, exit.Err, "exit status 7")
	select {
	case relayed := <-freshExit:
		testutil.Equal(t, relayed.PID, exit.PID)
		testutil.False(t, relayed.StreamLost)
	case <-time.After(5 * time.Second):
		t.Fatal("fresh supervisor client did not relay the successor exit")
	}
	late, err := Connect(sc.sockPath)
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = late.Close() })
	lateExit := make(chan daemon.ExitInfo, 1)
	late.OnSessionExit(func(_ string, info daemon.ExitInfo) {
		if !info.PendingRestart {
			lateExit <- info
		}
	})
	late.AttachObservedSession(snapshots[0])
	select {
	case relayed := <-lateExit:
		testutil.Equal(t, relayed.PID, exit.PID)
		testutil.False(t, relayed.StreamLost)
	case <-time.After(5 * time.Second):
		t.Fatal("startup relay did not settle a successor retired since listing")
	}
}

func TestSupOldKick(t *testing.T) {
	d, sc, database := supE2E(t)
	task := startE2E(t, d, sc, database, "old-kick", "printf 'ready\\n'; exec sleep 30")
	pid := sc.Get(task.ID).PID()
	t.Cleanup(func() { _ = sc.Stop(task.ID) })
	cfg := database.Config()
	sc.mu.Lock()
	sc.peerProtocol = managedRestartProtocolVersion - 1
	sc.mu.Unlock()

	testutil.ErrorIs(t, sc.KickRerender(task, cfg, 30, 105), agent.ErrSessionCoordinationUnsupported)
	testutil.ErrorIs(t, sc.KickWidthRerender(task, cfg, 30, 105), agent.ErrSessionCoordinationUnsupported)
	testutil.ErrorIs(t, sc.KickWidthRerenderForPID(task, cfg, 30, 105, pid), agent.ErrSessionCoordinationUnsupported)
	testutil.ErrorIs(t, sc.Revive(task, cfg, 30, 105), agent.ErrSessionCoordinationUnsupported)
	testutil.ErrorIs(t, sc.Recycle(task, cfg, 30, 105), agent.ErrSessionCoordinationUnsupported)
	info, err := sc.ProbeSession(task.ID)
	testutil.NoError(t, err)
	testutil.True(t, info.Alive)
	testutil.Equal(t, info.PID, pid)
	testutil.False(t, sc.HasPendingRestart(task.ID))
}

func TestSupListExit(t *testing.T) {
	d, sc, database := supE2E(t)
	task := startE2E(t, d, sc, database, "list-exit", "printf 'ready\\n'; while [ ! -f finish ]; do sleep 0.02; done")
	t.Cleanup(func() { _ = sc.Stop(task.ID) })
	sess := sc.Get(task.ID)
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(string(sess.RecentOutput()), "ready") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	testutil.Contains(t, string(sess.RecentOutput()), "ready")

	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	allowExit := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(allowExit)
	sc.mu.Lock()
	relay := sc.onSessionExitOwned
	sc.mu.Unlock()
	sc.OnSessionExitOwned(func(id string, info daemon.ExitInfo, owner agent.SessionHandle) {
		close(entered)
		<-release
		relay(id, info, owner)
	})

	testutil.NoError(t, os.WriteFile(filepath.Join(task.Worktree, "finish"), nil, 0600))
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not receive the retiring process")
	}
	testutil.Equal(t, len(sc.Running()), 0)
	var reply daemon.ListResp
	testutil.NoError(t, d.ListSessions(&daemon.Empty{}, &reply))
	testutil.DeepEqual(t, reply.Sessions, []daemon.SessionInfo{{TaskID: task.ID, Alive: true}})

	allowExit()
	waitStatus(t, database, task.ID, model.StatusComplete)
	testutil.NoError(t, sc.Close())
	if err := d.ListSessions(&daemon.Empty{}, &reply); err == nil {
		t.Fatal("daemon reported an authoritative listing after losing the supervisor")
	}
}

func TestSupDrain(t *testing.T) {
	d, sc, database := supE2E(t)
	// The trap has to run in the session leader. BuildCmd wraps the backend
	// command in `sh -c`, and StopTree signals that process group: a trap
	// inside a child script does not keep the leader alive, so the slot
	// frees before the overlapping start is refused.
	const hold = "trap '' TERM; printf 'ready\\n'; while [ ! -f finish ]; do sleep 0.02; done"
	task := startE2E(t, d, sc, database, "drain", hold)
	t.Cleanup(func() { _ = os.WriteFile(filepath.Join(task.Worktree, "finish"), nil, 0600) })
	sock := filepath.Join(t.TempDir(), "d.sock")
	serveTestServer(t, d, sock)
	waitFile(t, sock)
	client, err := Connect(sock)
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })

	initial, reattached, err := client.StartOrReattach(task, database.Config(), 24, 80, false)
	testutil.NoError(t, err)
	testutil.True(t, reattached)
	deadline := time.Now().Add(4 * time.Second)
	for !strings.Contains(string(initial.RecentOutput()), "ready") && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	testutil.Contains(t, string(initial.RecentOutput()), "ready")
	stream := initial.(*RemoteSession)
	ownerPID := stream.PID()
	stream.mu.Lock()
	stream.pid = ownerPID + 1
	stream.mu.Unlock()
	session, err := client.AttachableSession(task.ID)
	testutil.ErrorIs(t, err, agent.ErrSessionStarting)
	testutil.True(t, session == nil)
	testutil.Equal(t, stream.PID(), ownerPID+1)
	stream.mu.Lock()
	stream.pid = ownerPID
	stream.mu.Unlock()

	testutil.NoError(t, client.StopSettled(task.ID))
	info, err := sc.ProbeSession(task.ID)
	testutil.NoError(t, err)
	testutil.True(t, info.Alive)

	session, reattached, err = client.StartOrReattach(task, database.Config(), 24, 80, false)
	testutil.ErrorIs(t, err, agent.ErrSessionStarting)
	testutil.False(t, reattached)
	testutil.True(t, session == nil)
	_, err = client.Start(task, database.Config(), 24, 80, false)
	testutil.ErrorIs(t, err, agent.ErrSessionStarting)

	testutil.NoError(t, os.WriteFile(filepath.Join(task.Worktree, "finish"), nil, 0600))
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		session, err := client.AttachableSession(task.ID)
		if err == nil && session == nil && !stream.Alive() {
			testutil.NoError(t, database.SetBackend(task.Backend, config.Backend{Command: "sleep 30"}))
			replacement, reattached, err := client.StartOrReattach(task, database.Config(), 24, 80, false)
			testutil.NoError(t, err)
			testutil.False(t, reattached)
			testutil.True(t, replacement.PID() > 0 && replacement.PID() != ownerPID)
			testutil.NoError(t, client.StopSettled(task.ID))
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("supervisor did not release the task slot after process retirement")
}

// TestSupTee proves the double-proxy: bytes flow supervisor → daemon-client ring
// → daemon.handleStream → a TUI stream conn. We start a session through the
// supervisor, run the daemon's own listener, connect a SECOND client to the
// DAEMON socket, and assert it receives the agent's output.
func TestSupTee(t *testing.T) {
	d, sc, database := supE2E(t)

	// The daemon serves its own socket so a TUI client can stream from it.
	daemonSock := filepath.Join(t.TempDir(), "d.sock")
	serveTestServer(t, d, daemonSock)
	waitFile(t, daemonSock)

	task := startE2E(t, d, sc, database, "tee", "sh -c 'sleep 0.5; echo TEE-MARKER'")

	// Connect a TUI-side client to the DAEMON and open a stream on the task.
	tui, err := Connect(daemonSock)
	testutil.NoError(t, err)
	t.Cleanup(func() { tui.Close() }) //nolint:errcheck

	sess := tui.Get(task.ID)
	if sess == nil {
		// Get is a SessionStatus probe; the daemon forwards to the supervisor.
		// Retry briefly in case the start RPC hasn't fully landed.
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) && sess == nil {
			time.Sleep(50 * time.Millisecond)
			sess = tui.Get(task.ID)
		}
	}
	if sess == nil {
		t.Fatal("TUI client could not resolve the session through the daemon")
	}

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(string(sess.RecentOutput()), "TEE-MARKER") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("TUI client never received teed output; got %q", string(sess.RecentOutput()))
}

// TestSupHello proves the version handshake round-trips against a real
// supervisor: the daemon learns the supervisor's ProtocolVersion + binary
// identity, which it uses to feature-detect and to log skew (never auto-restart).
func TestSupHello(t *testing.T) {
	_, sc, _ := supE2E(t)
	hello, err := sc.Hello()
	testutil.NoError(t, err)
	testutil.Equal(t, hello.ProtocolVersion, daemon.ProtocolVersion)
	testutil.True(t, daemon.SupervisorProtocolMatch(hello))
	if hello.BinaryPath == "" {
		t.Error("expected a non-empty supervisor binary path in the handshake")
	}
	// v3: the supervisor hashes its own resolved binary at boot, exactly like
	// the daemon does, so the handshake carries a content hash the daemon can
	// relay for skew detection.
	if hello.BinaryHash == "" {
		t.Error("expected a non-empty supervisor binary hash in the v3 handshake")
	}
}

// TestSupKick proves the protocol-v2 KickRerender RPC reaches the supervisor's
// real runner end-to-end (the success path; TestCliKickErr covers the v1/absent
// degradation). The kick stops the live session and queues an in-place restart,
// so the daemon must NOT flip the task to a terminal status (pendingRestart).
func TestSupKick(t *testing.T) {
	d, sc, database := supE2E(t)
	task := startE2E(t, d, sc, database, "kick", "sh -c 'sleep 30'")
	time.Sleep(200 * time.Millisecond) // let the session + stream come up

	testutil.NoError(t, sc.KickRerender(task, config.Config{}, 40, 120))

	// The supervisor reports a pending restart across the kick gap, and the task
	// stays InProgress (the queued restart bridges it — no terminal flip).
	deadline := time.Now().Add(3 * time.Second)
	sawPending := false
	for time.Now().Before(deadline) {
		if sc.HasPendingRestart(task.ID) {
			sawPending = true
			break
		}
		// Or the restart already landed and the session is alive again.
		if s := sc.Get(task.ID); s != nil {
			sawPending = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	testutil.True(t, sawPending)
	got, err := database.Get(task.ID)
	testutil.NoError(t, err)
	if got.Status != model.StatusInProgress {
		t.Fatalf("kick must not flip status; got %v", got.Status)
	}
}

// TestSupListInfo proves ListSessions relays through the supervisor-client: with a
// live supervisor session, the daemon's runner (the client) reports it via
// ListSessionInfo (the sessionInfoLister path), not the in-process Sessions() path.
func TestSupListInfo(t *testing.T) {
	d, sc, database := supE2E(t)
	task := startE2E(t, d, sc, database, "list", "sh -c 'sleep 2'")
	time.Sleep(200 * time.Millisecond)

	infos := sc.ListSessionInfo()
	found := false
	for _, s := range infos {
		if s.TaskID == task.ID && s.Alive {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected live session %s in ListSessionInfo, got %+v", task.ID, infos)
	}
}

// TestSupArchModel is the regression test for the reported
// bug: a hera worker's diligence-profile model resolution (task.Archetype +
// the project's bound profile) was silently dropped when the session started
// through the daemon→supervisor RPC boundary. agent.ResolveModel/BuildCmd
// resolve correctly when handed a fully-populated *model.Task directly (see
// internal/agent/profile_resolve_test.go) — the loss happens one layer
// further out: StartReq (the wire message client.Start sends and
// sessionCore.StartSession decodes into a FRESH *model.Task) never carried
// Archetype/Profile, so the reconstructed task on the supervisor side always
// resolved as archetype-less, even though the DB row and the original task
// object were correct. Supervisor mode is the P4 default, so this was the
// live path for every real spawn.
//
// We prove it by running a REAL session through the full client→RPC→
// supervisor→BuildCmd→exec.Cmd chain (not calling ResolveModel/BuildCmd
// directly) with a fake "claude" binary that records its argv, and
// asserting the resolved model actually reached the invoked command line.
func TestSupArchModel(t *testing.T) {
	d, sc, database := supE2E(t)
	_ = d

	// Project "app" is bound to profile "lean" (mirrors the live repro: ARGUS
	// bound to "lean"); "lean" resolves archetype "docs" to model "haiku".
	testutil.NoError(t, database.SetProject("app", config.Project{Path: t.TempDir(), Profile: "lean"}))
	profDir := filepath.Join(db.DataDir(), "profiles")
	testutil.NoError(t, os.MkdirAll(profDir, 0o750))
	testutil.NoError(t, os.WriteFile(filepath.Join(profDir, "lean.toml"), []byte("[archetype.docs]\nmodels = { claude = \"haiku\" }\n"), 0o600))

	// Configure the fixture by path so a background Claude usage probe
	// cannot resolve it through PATH and overwrite the session's argv.
	claudePath := filepath.Join(t.TempDir(), "claude")
	argvFile := filepath.Join(t.TempDir(), "argv.txt")
	script := "#!/bin/sh\necho \"$@\" > " + argvFile + "\n"
	testutil.NoError(t, os.WriteFile(claudePath, []byte(script), 0o755))

	bk := "be-archrpc"
	testutil.NoError(t, database.SetBackend(bk, config.Backend{Command: claudePath}))
	task := &model.Task{
		ID: "archrpc", Name: "archrpc", Status: model.StatusInProgress,
		Backend: bk, Worktree: t.TempDir(),
		Project: "app", Archetype: "docs",
	}
	testutil.NoError(t, database.Add(task))

	// cfg arg is ignored on the wire — the supervisor resolves config (and
	// thus the project→profile binding) via its own cfgFn.
	_, err := sc.Start(task, config.Config{}, 24, 80, false)
	testutil.NoError(t, err)

	var argv string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if data, rerr := os.ReadFile(argvFile); rerr == nil {
			argv = string(data)
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if argv == "" {
		t.Fatal("fake claude binary never recorded its argv — session did not run")
	}
	if !strings.Contains(argv, "--model haiku") {
		t.Fatalf("resolved profile model did not reach the spawned process through the daemon→supervisor RPC boundary; argv = %q", argv)
	}
}
