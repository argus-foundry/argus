package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/apiclient"
	"github.com/argus-foundry/argus/internal/app/agentview"
	"github.com/argus-foundry/argus/internal/bridge"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/argus/internal/tui/hera"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/argus-foundry/argus/internal/uxlog"
)

// nowRig drives the on-demand re-render with ui.auto_rerender_on_resize OFF
// (the default): the hotkey must work independent of the automatic path.
type nowRig struct {
	app  *App
	task *model.Task
	log  string
	sess *fakeKickSession
}

func newNowRig(t *testing.T, id string, initCols int) *nowRig {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	logPath := filepath.Join(t.TempDir(), "ux.log")
	uxlog.Close()
	testutil.NoError(t, uxlog.Init(logPath))
	t.Cleanup(uxlog.Close)
	app := New(testDB(t), agent.NewRunner(nil), false)
	_, stop := wireApp(t, app)
	t.Cleanup(stop)
	task := &model.Task{Name: id, SessionID: "saved", Worktree: t.TempDir()}
	testutil.NoError(t, app.db.(interface{ Add(*model.Task) error }).Add(task))
	seedTUITranscript(t, os.Getenv("HOME"), task.Worktree, task.SessionID, time.Time{})
	sess := &fakeKickSession{pid: 31, alive: true, idle: true, initCols: initCols}
	app.runner = getRunner{Runner: agent.NewRunner(nil), sess: sess}
	return &nowRig{app: app, task: task, log: logPath, sess: sess}
}

func (r *nowRig) logged() string { b, _ := os.ReadFile(r.log); return string(b) }

func (r *nowRig) press(t *testing.T, cols uint16, scrolled func() bool, onDeferred func(), want string) {
	t.Helper()
	readUI(t, r.app.tapp, func() { r.app.rerenderNow(r.task.ID, cols, scrolled, onDeferred) })
	waitRerender(t, func() bool { return strings.Contains(r.logged(), "outcome="+want) })
}

func TestRerenderNow_IdleDrift_Kicks_SettingOff(t *testing.T) {
	r := newNowRig(t, "hk-kick", 20)
	testutil.False(t, r.app.db.Config().UI.AutoRerenderOnResize)
	r.press(t, 100, nil, nil, "kicked")
	waitRerender(t, r.sess.stopCalled.Load)
	testutil.Equal(t, agent.StopScope(r.sess.stopScope.Load()), agent.StopRerender)
	readUI(t, r.app.tapp, func() { testutil.True(t, r.app.hasPendingRerenderRestart(r.task.ID)) })
}

func TestRerenderNow_NoDrift_Kicks(t *testing.T) {
	r := newNowRig(t, "hk-noop", 100)
	r.press(t, 100, nil, nil, "kicked")
	waitRerender(t, r.sess.stopCalled.Load)
}

func TestRerenderNow_DoublePressOverridesSafetyGates(t *testing.T) {
	for _, gate := range []string{"busy", "prompt", "draft"} {
		for _, surface := range []string{"Tasks", "Hera"} {
			t.Run(gate+"/"+surface, func(t *testing.T) {
				r := newNowRig(t, "hk-confirm", 100)
				var deferred func()
				if surface == "Hera" {
					deferred = func() {}
				}
				switch gate {
				case "busy":
					r.sess.idle = false
				case "prompt":
					path := agent.SessionLogPath(r.task.ID)
					testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
					testutil.NoError(t, os.WriteFile(path, []byte("Do you want to proceed?\n❯ 1. Yes\n  2. No\n"), 0o644))
				case "draft":
					readUI(t, r.app.tapp, func() { r.app.bridgeStates = map[string]bridge.State{r.task.ID: {DraftAware: true, HasDraft: true}} })
				}
				r.press(t, 100, nil, deferred, "deferred-"+gate)
				testutil.False(t, r.sess.stopCalled.Load())
				readUI(t, r.app.tapp, func() { testutil.Contains(t, r.app.header.Notice(), "again to force") })
				r.press(t, 100, nil, deferred, "kicked")
				waitRerender(t, r.sess.stopCalled.Load)
				testutil.Contains(t, r.logged(), "safety override")
			})
		}
	}
}

func TestRerenderNow_ConfirmationExpires(t *testing.T) {
	r := newNowRig(t, "hk-expired", 20)
	r.sess.idle = false
	r.press(t, 100, nil, nil, "deferred-busy")
	readUI(t, r.app.tapp, func() { r.app.rerenderPress.at = time.Now().Add(-rerenderForceWindow - time.Second) })
	readUI(t, r.app.tapp, func() { r.app.rerenderNow(r.task.ID, 100, nil, nil) })
	waitRerender(t, func() bool { return strings.Count(r.logged(), "outcome=deferred-busy") == 2 })
	testutil.False(t, r.sess.stopCalled.Load())
	r.press(t, 100, nil, nil, "kicked")
	waitRerender(t, r.sess.stopCalled.Load)
}

func TestRerenderNow_ConfirmationCannotMoveAcrossPanesOrProcesses(t *testing.T) {
	for _, change := range []string{"pane", "process"} {
		t.Run(change, func(t *testing.T) {
			r := newNowRig(t, "hk-target", 20)
			r.sess.idle = false
			r.press(t, 100, nil, nil, "deferred-busy")
			var deferred func()
			if change == "pane" {
				deferred = func() {}
			} else {
				r.sess.pid++
			}
			readUI(t, r.app.tapp, func() { r.app.rerenderNow(r.task.ID, 100, nil, deferred) })
			waitRerender(t, func() bool { return strings.Count(r.logged(), "outcome=deferred-busy") == 2 })
			testutil.False(t, r.sess.stopCalled.Load())
		})
	}
}

func TestRerenderNow_RetryNeverConfirmsForce(t *testing.T) {
	r := newNowRig(t, "hk-safe-retry", 20)
	r.sess.idle = false
	r.press(t, 100, nil, nil, "deferred-busy")
	readUI(t, r.app.tapp, func() {
		r.app.mode = modeAgent
		r.app.agentState.Reset(r.task.ID, r.task.Name)
		r.app.agentPane.SetTaskID(r.task.ID)
		r.app.retryForcedRerenders()
	})
	waitRerender(t, func() bool { return strings.Count(r.logged(), "outcome=deferred-busy") == 2 })
	testutil.False(t, r.sess.stopCalled.Load())
	r.press(t, 100, nil, nil, "kicked")
	waitRerender(t, r.sess.stopCalled.Load)
}

func TestRerenderNow_QueuedRequestDoesNotFollowReplacementProcess(t *testing.T) {
	r := newNowRig(t, "hk-replaced-queue", 100)
	r.sess.idle = false
	r.press(t, 100, nil, nil, "deferred-busy")
	r.sess.pid++
	r.sess.idle = true
	readUI(t, r.app.tapp, func() {
		r.app.mode = modeAgent
		r.app.agentState.Reset(r.task.ID, r.task.Name)
		r.app.agentPane.SetTaskID(r.task.ID)
		r.app.committedColsPID[r.task.ID] = r.sess.pid // another attach already observed the replacement
		r.app.retryForcedRerenders()
		_, queued := r.app.kickForced[r.task.ID]
		testutil.False(t, queued)
	})
	testutil.False(t, r.sess.stopCalled.Load())
	testutil.Contains(t, r.logged(), "queued request dropped")
}

func TestRerenderNow_ConfirmedForceKeepsHardGuards(t *testing.T) {
	for _, guard := range []string{"transcript", "operation lock", "in flight", "unsupported"} {
		t.Run(guard, func(t *testing.T) {
			r := newNowRig(t, "hk-hard", 100)
			r.sess.idle = false
			r.press(t, 100, nil, nil, "deferred-busy")
			outcome := "error"
			switch guard {
			case "transcript":
				testutil.NoError(t, os.RemoveAll(filepath.Join(os.Getenv("HOME"), ".claude", "projects")))
			case "operation lock":
				readUI(t, r.app.tapp, func() { r.app.runner = stoppingRerenderRunner{getRunner{Runner: agent.NewRunner(nil), sess: r.sess}} })
			case "in flight":
				outcome = "in-flight"
				readUI(t, r.app.tapp, func() { r.app.pendingRerenderRestart[r.task.ID] = 1 })
			case "unsupported":
				outcome = "unsupported"
				stored, err := r.app.db.Get(r.task.ID)
				testutil.NoError(t, err)
				stored.SessionID = ""
				testutil.NoError(t, r.app.db.(*db.DB).Update(stored))
			}
			r.press(t, 100, nil, nil, outcome)
			testutil.False(t, r.sess.stopCalled.Load())
		})
	}
}

type confirmedRemoteSession struct {
	*fakeKickSession
	options chan apiclient.RerenderResizeOptions
}

func (s *confirmedRemoteSession) ResizeForRerender(_, _ uint16, options apiclient.RerenderResizeOptions) (*apiclient.ResizeResp, error) {
	s.options <- options
	return &apiclient.ResizeResp{Rerendered: true}, nil
}

func TestRerenderNow_ConfirmedForceReachesRemoteOwner(t *testing.T) {
	r := newNowRig(t, "hk-remote-force", 100)
	r.sess.idle = false
	remote := &confirmedRemoteSession{fakeKickSession: r.sess, options: make(chan apiclient.RerenderResizeOptions, 1)}
	readUI(t, r.app.tapp, func() { r.app.runner = getRunner{Runner: agent.NewRunner(nil), sess: remote} })
	r.press(t, 100, nil, nil, "deferred-busy")
	r.press(t, 100, nil, nil, "kicked")
	select {
	case options := <-remote.options:
		testutil.True(t, options.RerenderNow)
		testutil.True(t, options.RerenderForce)
		testutil.Equal(t, options.ExpectedPID, r.sess.pid)
	default:
		t.Fatal("confirmed request never reached the remote owner")
	}
	testutil.False(t, r.sess.stopCalled.Load())
}

func TestRerenderNow_ConfirmedStopFencesDeferredRestart(t *testing.T) {
	r := newNowRig(t, "hk-stop", 20)
	d := r.app.db.(*db.DB)
	r.press(t, 100, nil, nil, "kicked")
	readUI(t, r.app.tapp, func() {
		testutil.True(t, r.app.hasPendingRerenderRestart(r.task.ID))
		r.app.mode = modeAgent
		r.app.agentState.Reset(r.task.ID, r.task.Name)
		r.app.agentPane.SetSession(r.sess)
	})

	testutil.NoError(t, d.RecordSessionStop(r.task.ID))
	runner := &recordStartRunner{Runner: agent.NewRunner(nil), started: make(chan *model.Task, 1)}
	readUI(t, r.app.tapp, func() {
		r.app.runner = runner
		r.app.handleSessionExitUI(r.task.ID, false, false)
		testutil.False(t, r.app.hasPendingRerenderRestart(r.task.ID))
		testutil.Nil(t, r.app.agentPane.Session())
	})
	testutil.Equal(t, len(runner.started), 0)
	stored, err := d.Get(r.task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, stored.Status, model.StatusInReview)
}

func TestRerenderNow_ConfirmedStopPreventsKickOfDrainingSession(t *testing.T) {
	for _, tc := range []struct {
		name         string
		recordedStop bool
	}{
		{name: "persisted stop", recordedStop: true},
		{name: "owner-only stop"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newNowRig(t, "hk-stopping", 20)
			if tc.recordedStop {
				d := r.app.db.(*db.DB)
				testutil.NoError(t, d.RecordSessionStop(r.task.ID))
			}
			readUI(t, r.app.tapp, func() {
				r.app.runner = stoppingRerenderRunner{getRunner{Runner: agent.NewRunner(nil), sess: r.sess}}
			})
			r.press(t, 100, nil, nil, "error")
			testutil.False(t, r.sess.stopCalled.Load())
			readUI(t, r.app.tapp, func() {
				testutil.False(t, r.app.hasPendingRerenderRestart(r.task.ID))
			})
		})
	}
}

type stoppingRerenderRunner struct {
	getRunner
}

func (stoppingRerenderRunner) AttachableSession(string) (agent.SessionHandle, error) {
	return nil, agent.ErrSessionStarting
}

func TestRerenderNow_DrainingResidentDoesNotRestart(t *testing.T) {
	r := newNowRig(t, "hk-resident", 20)
	d := r.app.db.(*db.DB)
	resident, _, err := d.EnsureResidentTask(r.task.Worktree)
	testutil.NoError(t, err)
	_, err = d.SetSessionIDIfEmpty(resident.ID, r.task.SessionID)
	testutil.NoError(t, err)
	testutil.NoError(t, d.RecordSessionStop(resident.ID))
	r.task = resident
	readUI(t, r.app.tapp, func() {
		r.app.runner = stoppingRerenderRunner{getRunner{Runner: agent.NewRunner(nil), sess: r.sess}}
	})

	r.press(t, 100, nil, nil, "error")

	testutil.False(t, r.sess.stopCalled.Load())
	readUI(t, r.app.tapp, func() {
		testutil.False(t, r.app.hasPendingRerenderRestart(resident.ID))
	})
	stored, err := d.Get(resident.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, stored.Status, model.StatusInProgress)
}

func TestRerenderNow_OldExitDoesNotClobberManualResume(t *testing.T) {
	r := newNowRig(t, "hk-resumed", 20)
	d := r.app.db.(*db.DB)
	r.press(t, 100, nil, nil, "kicked")
	testutil.NoError(t, d.RecordSessionStop(r.task.ID))
	replacement := &fakeKickSession{pid: 32, alive: true, initCols: 100}
	testutil.NoError(t, d.RecordResumedSession(r.task.ID, replacement.pid, r.task.SessionID, r.task.SessionID))

	readUI(t, r.app.tapp, func() {
		r.app.runner = getRunner{Runner: agent.NewRunner(nil), sess: replacement}
		r.app.mode = modeAgent
		r.app.agentState.Reset(r.task.ID, r.task.Name)
		r.app.agentPane.SetTaskID(r.task.ID)
		r.app.handleSessionExitUI(r.task.ID, false, false)
		testutil.False(t, r.app.hasPendingRerenderRestart(r.task.ID))
		testutil.True(t, r.app.agentPane.Session() == replacement)
	})
	stored, err := d.Get(r.task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, stored.Status, model.StatusInProgress)
	testutil.Equal(t, stored.AgentPID, replacement.pid)
}

// The hotkey bypasses the attach cache and scroll hold, but retains work-loss
// protections for prompts, busy sessions and unsent drafts.
func TestRerenderNow_PromptBlocked_Defers(t *testing.T) {
	r := newNowRig(t, "hk-prompt", 20)
	logPath := agent.SessionLogPath(r.task.ID)
	testutil.NoError(t, os.MkdirAll(filepath.Dir(logPath), 0o755))
	testutil.NoError(t, os.WriteFile(logPath, []byte("Do you want to proceed?\n❯ 1. Yes\n  2. No\n"), 0o644))
	r.press(t, 100, nil, nil, "deferred-prompt")
	testutil.False(t, r.sess.stopCalled.Load())
	readUI(t, r.app.tapp, func() {
		_, forced := r.app.kickForced[r.task.ID]
		testutil.True(t, forced) // Tasks view arms the retry
	})
}

func TestRerenderNow_Busy_Defers(t *testing.T) {
	r := newNowRig(t, "hk-busy", 20)
	r.sess.idle = false
	r.press(t, 100, nil, nil, "deferred-busy")
	testutil.False(t, r.sess.stopCalled.Load())
}

func TestRerenderNow_ScrolledUp_KicksImmediately(t *testing.T) {
	for _, heraPane := range []bool{false, true} {
		t.Run(map[bool]string{false: "Tasks", true: "Hera"}[heraPane], func(t *testing.T) {
			r := newNowRig(t, "hk-scroll", 20)
			var onDeferred func()
			if heraPane {
				onDeferred = func() { t.Error("forced scroll repair deferred") }
			}
			readUI(t, r.app.tapp, func() {
				r.app.kickRetryAfter[r.task.ID] = time.Now().Add(time.Hour)
			})
			r.press(t, 100, func() bool { return true }, onDeferred, "kicked")
			waitRerender(t, r.sess.stopCalled.Load)
		})
	}
}

func TestRerenderNow_Draft_Defers(t *testing.T) {
	r := newNowRig(t, "hk-draft", 20)
	readUI(t, r.app.tapp, func() {
		r.app.bridgeStates = map[string]bridge.State{r.task.ID: {DraftAware: true, HasDraft: true}}
	})
	r.press(t, 100, nil, nil, "deferred-draft")
	testutil.False(t, r.sess.stopCalled.Load())
}

// A Hera-pane request enters the shared forced queue, independently of the
// automatic Tasks-view keep-place retry.
func TestRerenderNow_HeraCaller_QueuesRetry(t *testing.T) {
	r := newNowRig(t, "hk-hera", 20)
	r.sess.idle = false
	r.press(t, 100, nil, func() {}, "deferred-busy")
	readUI(t, r.app.tapp, func() {
		_, forced := r.app.kickForced[r.task.ID]
		_, waiting := r.app.kickWait[r.task.ID]
		testutil.True(t, forced)
		testutil.False(t, waiting)
	})
}

func TestRerenderNow_QueueKeepsOriginalDeadline(t *testing.T) {
	r := newNowRig(t, "hk-deadline", 20)
	requested := time.Now().Add(-time.Minute)
	readUI(t, r.app.tapp, func() {
		r.app.kickForced[r.task.ID] = forcedRerender{at: requested}
	})
	r.sess.idle = false
	r.press(t, 100, nil, nil, "deferred-busy")
	readUI(t, r.app.tapp, func() {
		testutil.Equal(t, r.app.kickForced[r.task.ID].at, requested)
		testutil.Contains(t, r.app.header.Notice(), "Redraw queued")
	})
}

func TestRerenderNow_AutomaticBusyEvaluationKeepsQueuedRequest(t *testing.T) {
	r := newNowRig(t, "hk-auto-queue", 20)
	r.sess.idle = false
	r.press(t, 100, nil, nil, "deferred-busy")
	readUI(t, r.app.tapp, func() {
		r.app.maybeKickRerenderAtWidth(r.task, r.sess, 120, nil)
	})
	waitRerender(t, func() bool { return strings.Contains(r.logged(), "panel=120") })
	readUI(t, r.app.tapp, func() {
		_, queued := r.app.kickForced[r.task.ID]
		testutil.True(t, queued)
	})
}

func TestRerenderNow_AutomaticNoDriftKeepsQueuedRequest(t *testing.T) {
	r := newNowRig(t, "hk-auto-no-drift", 100)
	r.sess.idle = false
	r.press(t, 100, nil, nil, "deferred-busy")
	readUI(t, r.app.tapp, func() { r.app.maybeKickRerenderAtWidth(r.task, r.sess, 100, nil) })
	waitRerender(t, func() bool { return strings.Contains(r.logged(), "automatic no-op preserves queued request") })
	readUI(t, r.app.tapp, func() {
		_, queued := r.app.kickForced[r.task.ID]
		testutil.True(t, queued)
	})
	testutil.False(t, r.sess.stopCalled.Load())
}

func TestRerenderNow_QueuedRetryWaitsForVisibleUnreservedPane(t *testing.T) {
	for _, inFlight := range []bool{false, true} {
		t.Run(map[bool]string{false: "hidden", true: "restart in flight"}[inFlight], func(t *testing.T) {
			r := newNowRig(t, "hk-held", 20)
			readUI(t, r.app.tapp, func() {
				r.app.kickForced[r.task.ID] = forcedRerender{at: time.Now()}
				if inFlight {
					r.app.mode = modeAgent
					r.app.agentState.Reset(r.task.ID, r.task.Name)
					r.app.agentPane.SetTaskID(r.task.ID)
					r.app.pendingRerenderRestart[r.task.ID] = 1
				}
				r.app.retryForcedRerenders()
				_, queued := r.app.kickForced[r.task.ID]
				testutil.True(t, queued)
			})
			testutil.False(t, r.sess.stopCalled.Load())
			testutil.False(t, strings.Contains(r.logged(), "retrying deferred hotkey"))
		})
	}
}

func TestRerenderNow_HeraQueuedRetryUsesPaneWidth(t *testing.T) {
	r := newNowRig(t, "hk-hera-retry", 20)
	d := r.app.db.(*db.DB)
	o, err := d.CreateHeraOrchestrator("rerender", "")
	testutil.NoError(t, err)
	_, _, err = d.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{OrchestratorID: o.ID, Name: "coord", Kind: db.HeraKindCoordinator}, r.task.ID, r.task.Worktree)
	testutil.NoError(t, err)
	readUI(t, r.app.tapp, func() {
		r.app.header.SetTab(widget.TabHera)
		r.app.heraPage.SetSessionResolver(func(string) agentview.TerminalAdapter { return r.sess })
		r.app.heraPage.Refresh()
		testutil.True(t, r.app.heraPage.SelectOrch(o.ID))
		r.app.heraPage.CoordPane().SetRect(0, 0, 102, 26)
		r.app.heraPage.CoordPane().Draw(r.app.screen)
		_, cols, ok := r.app.heraPage.PaneSizeForTask(r.task.ID)
		testutil.True(t, ok)
		testutil.Equal(t, cols, uint16(100))
	})
	r.sess.idle = false
	r.press(t, 100, nil, func() {}, "deferred-busy")
	r.sess.idle = true
	readUI(t, r.app.tapp, func() {
		r.app.kickRetryAfter[r.task.ID] = time.Now().Add(time.Hour)
		r.app.heraPage.Machine().SetRegion(hera.FocusAgent)
		r.app.heraPage.Machine().ToggleFullscreen()
		r.app.retryForcedRerenders()
		testutil.False(t, strings.Contains(r.logged(), "surface=hera"))
		r.app.heraPage.Machine().SetRegion(hera.FocusCoord)
		r.app.retryForcedRerenders()
	})
	waitRerender(t, r.sess.stopCalled.Load)
	testutil.Contains(t, r.logged(), "surface=hera")
	testutil.Contains(t, r.logged(), "cols=100 outcome=kicked")
}

// A deferred Tasks-view hotkey re-render is retried forced (automatic kick off)
// once the blocker clears, and gives up after forcedRetryCap.
func TestRerenderNow_DeferredRetryRunsForced(t *testing.T) {
	r := newNowRig(t, "hk-retry", 20)
	r.sess.idle = false
	r.press(t, 100, nil, nil, "deferred-busy")
	r.sess.idle = true
	readUI(t, r.app.tapp, func() {
		r.app.mode = modeAgent
		r.app.agentState.Reset(r.task.ID, r.task.Name)
		r.app.agentPane.SetTaskID(r.task.ID)
		r.app.kickWait[r.task.ID] = time.Now()
		r.app.kickRetryAfter[r.task.ID] = time.Now().Add(time.Hour)
		r.app.retryForcedRerenders()
	})
	waitRerender(t, func() bool { return strings.Contains(r.logged(), "retrying deferred hotkey re-render") })
	waitRerender(t, r.sess.stopCalled.Load)
	// Past the cap: dropped, never retried.
	readUI(t, r.app.tapp, func() {
		r.app.kickForced[r.task.ID] = forcedRerender{at: time.Now().Add(-2 * forcedRetryCap)}
		r.app.retryForcedRerenders()
		_, still := r.app.kickForced[r.task.ID]
		testutil.False(t, still)
	})
	testutil.Contains(t, r.logged(), "hotkey retry gave up")
}

func TestRerenderNow_NoSession(t *testing.T) {
	r := newNowRig(t, "hk-nosess", 20)
	r.sess.alive = false
	readUI(t, r.app.tapp, func() { r.app.rerenderNow(r.task.ID, 100, nil, nil) })
	testutil.Contains(t, r.logged(), "outcome=no-session")
}
