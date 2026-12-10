package client

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/daemon"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestSupPi(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", "")
	testutil.NoError(t, os.MkdirAll(filepath.Join(home, ".pi", "agent"), 0o700))
	defer agent.SetPrelaunchForTest(func(context.Context, *model.Task, config.Config) error { return errors.New("legacy Ollama prelaunch") })()
	database, err := db.OpenInMemory()
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, database.Close()) })
	bin := filepath.Join(t.TempDir(), "pi")
	testutil.NoError(t, os.WriteFile(bin, []byte(`#!/bin/sh
case " $* " in
  *" --list-models "*) echo 'openai-codex gpt-6.2-sol';;
  *" auth check "*) echo '{"status":"ready","provider":"openai-codex","authType":"oauth"}';;
  *) printf '%s\n' "$@"; exec /bin/sleep 5;;
esac
`), 0o700))
	cfg := config.Config{Backends: map[string]config.Backend{"pi": {Command: bin}}, LaunchRouting: config.LaunchRoutingConfig{Policies: []config.LaunchPolicy{{Backend: "pi", Targets: []config.LaunchTarget{{Model: "openai-codex/gpt-6.2-sol", OAuthAccount: "default", WeeklyBelow: 100, AllowUnknown: true}}}}}}
	sock := filepath.Join(t.TempDir(), "s.sock")
	sup := daemon.NewSupervisor(func() config.Config { return cfg })
	sup.SetLaunchRoutingStore(database)
	serveTestServer(t, sup, sock)
	waitFile(t, sock)
	c, err := Connect(sock)
	testutil.NoError(t, err)
	t.Cleanup(func() { testutil.NoError(t, c.Close()) })
	task := &model.Task{Name: "routed", Backend: "pi", Worktree: t.TempDir(), Prompt: "prompt"}
	testutil.NoError(t, database.Add(task))
	c.mu.Lock()
	c.peerProtocol = daemon.ProtocolVersion - 1
	c.mu.Unlock()
	_, err = c.Start(task, cfg, 24, 80, false)
	testutil.Contains(t, err.Error(), "cannot enforce launch routing")
	_, err = c.Start(task, cfg, 24, 80, true)
	testutil.Contains(t, err.Error(), "cannot enforce launch routing") // resume may fall back to fresh
	_, err = c.Hello()
	testutil.NoError(t, err)
	sess, err := c.Start(task, cfg, 24, 80, false)
	testutil.NoError(t, err)
	projection, err := database.LaunchDecision(task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, projection.State, "applied")
	testutil.Equal(t, projection.Decision.Target.Model, "openai-codex/gpt-6.2-sol")
	// PTY output may arrive in multiple chunks; the first chunk need not
	// contain the model argument. Wait for that complete argv entry.
	const modelArg = "--model\nopenai-codex/gpt-6.2-sol\n"
	readOutput := func() string { return strings.ReplaceAll(string(sess.RecentOutputTail(2048)), "\r\n", "\n") }
	deadline := time.Now().Add(3 * time.Second)
	output := readOutput()
	for !strings.Contains(output, modelArg) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		output = readOutput()
	}
	testutil.Contains(t, output, modelArg)
	testutil.NoError(t, c.Stop(task.ID))
	// Wait for the owner and relay to finish writing session state before the
	// supervisor shuts down and the test HOME is removed.
	select {
	case <-sess.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("routed Pi session did not finish after stop")
	}
}
