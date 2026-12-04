package api

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/apiclient"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

type forceKickSession struct {
	keepKickSession
	idle bool
}

func (s forceKickSession) IsIdle() bool { return s.idle }

type forceKickRunner struct {
	*keepKickRunner
	current forceKickSession
	pending bool
}

func (r *forceKickRunner) Get(string) agent.SessionHandle { return r.current }
func (r *forceKickRunner) HasPendingRestart(string) bool  { return r.pending }

func TestResizeConfirmedForce(t *testing.T) {
	for _, gate := range []string{"busy", "prompt", "draft"} {
		t.Run(gate, func(t *testing.T) {
			var tail []byte
			if gate == "draft" {
				tail = composerTail("unsent text")
			}
			if gate == "prompt" {
				tail = []byte("Do you want to proceed?\n❯ 1. Yes\n  2. No\n")
			}
			srv, task, base, _ := keepPlaceServer(t, tail)
			runner := &forceKickRunner{keepKickRunner: base, current: forceKickSession{keepKickSession: base.sess, idle: gate != "busy"}}
			srv.runner = runner
			httpServer := httptest.NewServer(srv.routes())
			defer httpServer.Close()
			client := apiclient.New(httpServer.URL, "test-token", apiclient.WithHTTPClient(httpServer.Client()))
			options := apiclient.RerenderResizeOptions{ExpectedPID: base.sess.PID(), RerenderNow: true}
			first, err := client.ResizeForRerender(t.Context(), task.ID, 24, 80, options)
			testutil.NoError(t, err)
			testutil.False(t, first.Rerendered)
			testutil.Equal(t, first.Deferred, gate)
			options.RerenderForce = true
			second, err := client.ResizeForRerender(t.Context(), task.ID, 24, 80, options)
			testutil.NoError(t, err)
			testutil.True(t, second.Rerendered)
			testutil.Equal(t, base.kicks, 1)
		})
	}
}

func TestResizeConfirmedForceKeepsHardGuards(t *testing.T) {
	for _, guard := range []string{"process", "operation lock", "transcript", "graduation", "in flight", "unsupported"} {
		t.Run(guard, func(t *testing.T) {
			srv, task, base, _ := keepPlaceServer(t, composerTail("unsent text"))
			runner := &forceKickRunner{keepKickRunner: base, current: forceKickSession{keepKickSession: base.sess, idle: false}}
			srv.runner = runner
			cs := kickClientState{ExpectedPID: base.sess.PID(), RerenderNow: true, RerenderForce: true}
			want := ""
			switch guard {
			case "process":
				cs.ExpectedPID++
				want = "stale_session"
			case "operation lock":
				release, acquired, err := srv.db.TryLockSessionMutation(task.ID)
				testutil.NoError(t, err)
				testutil.True(t, acquired)
				t.Cleanup(release)
				want = "restarting"
			case "transcript":
				testutil.NoError(t, os.RemoveAll(filepath.Join(os.Getenv("HOME"), ".claude", "projects")))
				want = "transcript"
			case "graduation":
				testutil.NoError(t, srv.db.SetMeta(task.ID, db.HeraMetaNamespace, db.HeraMetaKeyGraduationPendingRestart, "true"))
				want = "graduation"
			case "in flight":
				runner.pending = true
				want = "restarting"
			case "unsupported":
				task.SessionID = ""
				testutil.NoError(t, srv.db.Update(task))
				want = "unsupported"
			}
			kicked, reason := srv.evalKickRerender(task.ID, 24, 80, cs)
			testutil.False(t, kicked)
			testutil.Equal(t, reason, want)
			testutil.Equal(t, base.kicks, 0)
		})
	}
}

func TestResizeForceRequiresExplicitProcessIdentity(t *testing.T) {
	srv, task, runner, _ := keepPlaceServer(t, nil)
	httpServer := httptest.NewServer(srv.routes())
	defer httpServer.Close()
	client := apiclient.New(httpServer.URL, "test-token", apiclient.WithHTTPClient(httpServer.Client()))
	for _, tc := range []struct {
		name    string
		options apiclient.RerenderResizeOptions
	}{
		{"missing identity", apiclient.RerenderResizeOptions{RerenderForce: true, RerenderNow: true}},
		{"missing explicit action", apiclient.RerenderResizeOptions{ExpectedPID: runner.sess.PID(), RerenderForce: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response, err := client.ResizeForRerender(t.Context(), task.ID, 24, 80, tc.options)
			testutil.Error(t, err)
			testutil.Nil(t, response)
		})
	}
	testutil.Equal(t, runner.kicks, 0)
}
