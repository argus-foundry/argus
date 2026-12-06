package agent

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func hasEnv(env []string, want string) bool { return slices.Contains(env, want) }

func TestBuildCmd_SuppressTakkPlugin_EnvForEveryFamily(t *testing.T) {
	cfg := testConfig()
	cfg.Board.SuppressStandalonePlugin = nil // default: on
	for _, backend := range []string{"claude", "codex", "pi", "opencode", "bare"} {
		t.Run(backend, func(t *testing.T) {
			task := &model.Task{ID: "t", Name: "t", Backend: backend, Prompt: "go", Worktree: t.TempDir()}
			cmd, cleanup, err := BuildCmd(task, cfg, false)
			testutil.NoError(t, err)
			if cleanup != nil {
				t.Cleanup(cleanup)
			}
			testutil.True(t, hasEnv(cmd.Env, config.StandaloneTakkDisabledEnv+"=1"))
		})
	}
}

func TestBuildCmd_SuppressTakkPlugin_ClaudeArgsOnly(t *testing.T) {
	cfg := testConfig()
	cfg.Board.SuppressStandalonePlugin = nil
	for _, backend := range []string{"claude", "codex", "pi", "opencode", "bare"} {
		t.Run(backend, func(t *testing.T) {
			task := &model.Task{ID: "t", Name: "t", Backend: backend, Prompt: "go", Worktree: t.TempDir()}
			cmd, _, err := BuildCmd(task, cfg, false)
			testutil.NoError(t, err)
			st, ok := settingsArg(t, cmd.Args)
			if backend != "claude" {
				testutil.False(t, ok)
				return
			}
			testutil.True(t, ok)
			plugins, _ := st["enabledPlugins"].(map[string]any)
			testutil.DeepEqual(t, plugins, map[string]any{config.StandaloneTakkPluginID: false})
			// The prompt is positional: the flag must come first.
			line := cmd.Args[2]
			testutil.True(t, strings.Index(line, "--settings") < strings.Index(line, "'go'"))
		})
	}
}

func TestBuildCmd_SuppressTakkPlugin_OptOut(t *testing.T) {
	cfg := testConfig()
	off := false
	cfg.Board.SuppressStandalonePlugin = &off
	task := &model.Task{ID: "t", Name: "t", Backend: "claude", Prompt: "go", Worktree: t.TempDir()}
	cmd, _, err := BuildCmd(task, cfg, false)
	testutil.NoError(t, err)
	_, ok := settingsArg(t, cmd.Args)
	testutil.False(t, ok)
	for _, e := range cmd.Env {
		testutil.False(t, strings.HasPrefix(e, config.StandaloneTakkDisabledEnv+"="))
	}
}

// A second --settings would silently replace the first (last wins), so a
// backend command that already carries one keeps it and only the env switch
// applies.
func TestBuildCmd_SuppressTakkPlugin_SkipsWhenCommandHasSettings(t *testing.T) {
	cfg := testConfig()
	cfg.Board.SuppressStandalonePlugin = nil
	cfg.Backends["claude"] = config.Backend{Command: `claude --settings '{"model":"haiku"}'`}
	task := &model.Task{ID: "t", Name: "t", Backend: "claude", Prompt: "go", Worktree: t.TempDir()}
	cmd, _, err := BuildCmd(task, cfg, false)
	testutil.NoError(t, err)
	testutil.Equal(t, strings.Count(cmd.Args[2], "--settings"), 1)
	testutil.False(t, strings.Contains(cmd.Args[2], "enabledPlugins"))
	testutil.True(t, hasEnv(cmd.Env, config.StandaloneTakkDisabledEnv+"=1"))
}

// The resident already owns a --settings JSON: the plugin disable merges into
// it rather than adding a second flag.
func TestBuildCmd_SuppressTakkPlugin_MergesIntoResidentSettings(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	testutil.NoError(t, os.MkdirAll(db.ResidentWorkDir(), 0o755))
	cfg := residentCfg()
	cfg.Board.SuppressStandalonePlugin = nil
	task := &model.Task{ID: "r", Name: "resident", Kind: model.KindResident, Worktree: db.ResidentWorkDir(), Prompt: "hi"}
	cmd, cleanup, err := BuildCmd(task, cfg, false)
	testutil.NoError(t, err)
	if cleanup != nil {
		t.Cleanup(cleanup)
	}
	testutil.Equal(t, strings.Count(strings.Join(cmd.Args, " "), "--settings"), 1)
	st, ok := settingsArg(t, cmd.Args)
	testutil.True(t, ok)
	plugins, _ := st["enabledPlugins"].(map[string]any)
	testutil.DeepEqual(t, plugins, map[string]any{config.StandaloneTakkPluginID: false})
	if _, ok := st["permissions"].(map[string]any); !ok {
		t.Fatalf("resident permissions lost in merge: %v", st)
	}
	testutil.True(t, hasEnv(cmd.Env, config.StandaloneTakkDisabledEnv+"=1"))
}

func TestClaudeLaunchSettingsFlag(t *testing.T) {
	testutil.Equal(t, claudeLaunchSettingsFlag(LaunchSettings{}), "")
	testutil.Equal(t, claudeLaunchSettingsFlag(LaunchSettings{DisablePlugins: []string{"a@b", "c@d"}}), ` --settings '{"enabledPlugins":{"a@b":false,"c@d":false}}'`)
	cfg := config.BoardConfig{}
	testutil.True(t, cfg.SuppressStandalonePluginEnabled())
}
