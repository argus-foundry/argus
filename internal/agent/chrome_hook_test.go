package agent

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func stubChromeHook(t *testing.T) {
	t.Helper()
	old := chromeHookCommandFn
	chromeHookCommandFn = func() string { return "/bin/argus chrome-hook" }
	t.Cleanup(func() { chromeHookCommandFn = old })
}

func assertChromeHook(t *testing.T, st map[string]any) {
	t.Helper()
	hooks, _ := st["hooks"].(map[string]any)
	testutil.DeepEqual(t, hooks["PreToolUse"], any([]any{map[string]any{
		"matcher": "mcp__claude-in-chrome__.*",
		"hooks": []any{map[string]any{
			"type": "command", "command": "/bin/argus chrome-hook", "timeout": float64(10), "onFailure": "block",
		}},
	}}))
}

func TestBuildCmd_ChromeHook(t *testing.T) {
	stubChromeHook(t)
	off := false
	for _, tc := range []struct {
		name, backend  string
		redirect       *bool
		suppressPlugin *bool
		want           bool
	}{
		{name: "claude default", backend: "claude", want: true},
		{name: "without plugin disable", backend: "claude", suppressPlugin: &off, want: true},
		{name: "redirect off", backend: "claude", redirect: &off},
		{name: "codex", backend: "codex"},
		{name: "bare", backend: "bare"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testConfig()
			cfg.Chrome.Redirect = tc.redirect
			cfg.Board.SuppressStandalonePlugin = tc.suppressPlugin
			task := &model.Task{ID: "t", Name: "t", Backend: tc.backend, Prompt: "go", Worktree: t.TempDir()}
			cmd, _, err := BuildCmd(task, cfg, false)
			testutil.NoError(t, err)
			line := cmd.Args[2]
			testutil.Equal(t, strings.Contains(line, "chrome-hook"), tc.want)
			if !tc.want {
				return
			}
			testutil.Equal(t, strings.Count(line, "--settings"), 1)
			testutil.True(t, strings.Index(line, "--settings") < strings.Index(line, "'go'"))
			st, ok := settingsArg(t, cmd.Args)
			testutil.True(t, ok)
			assertChromeHook(t, st)
			_, hasPlugins := st["enabledPlugins"]
			testutil.Equal(t, hasPlugins, tc.suppressPlugin == nil)
		})
	}
}

func TestBuildCmd_ChromeHook_SkipsWhenCommandHasSettings(t *testing.T) {
	stubChromeHook(t)
	cfg := testConfig()
	cfg.Backends["claude"] = config.Backend{Command: `claude --settings '{"model":"haiku"}'`}
	task := &model.Task{ID: "t", Name: "t", Backend: "claude", Prompt: "go", Worktree: t.TempDir()}
	cmd, _, err := BuildCmd(task, cfg, false)
	testutil.NoError(t, err)
	testutil.Equal(t, strings.Count(cmd.Args[2], "--settings"), 1)
	testutil.False(t, strings.Contains(cmd.Args[2], "chrome-hook"))
}

func TestBuildCmd_ChromeHook_Resident(t *testing.T) {
	stubChromeHook(t)
	t.Setenv("HOME", t.TempDir())
	testutil.NoError(t, os.MkdirAll(db.ResidentWorkDir(), 0o755))
	task := &model.Task{ID: "r", Name: "resident", Kind: model.KindResident, Worktree: db.ResidentWorkDir(), Prompt: "hi"}
	cmd, cleanup, err := BuildCmd(task, residentCfg(), false)
	testutil.NoError(t, err)
	if cleanup != nil {
		t.Cleanup(cleanup)
	}
	testutil.Equal(t, strings.Count(strings.Join(cmd.Args, " "), "--settings"), 1)
	st, ok := settingsArg(t, cmd.Args)
	testutil.True(t, ok)
	assertChromeHook(t, st)
	hooks, _ := st["hooks"].(map[string]any)
	for _, event := range []string{"Stop", "PermissionRequest"} {
		if _, ok := hooks[event]; !ok {
			t.Fatalf("resident %s hook lost: %v", event, hooks)
		}
	}
}

func TestChromeHookCommand(t *testing.T) {
	testutil.Equal(t, chromeHookCommand("/usr/local/bin/argus", nil), "/usr/local/bin/argus chrome-hook")
	testutil.Equal(t, chromeHookCommand("/a b/argus", nil), "'/a b/argus' chrome-hook")
	testutil.Equal(t, chromeHookCommand("", errors.New("x")), "argus chrome-hook")
	testutil.Equal(t, chromeHookCommandFn(), "") // inert under go test
}
