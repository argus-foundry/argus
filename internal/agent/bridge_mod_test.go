package agent

import (
	"errors"
	"slices"
	"testing"

	"github.com/argus-foundry/argus/internal/backendkind"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBuildCmd_BridgeModPluginDir(t *testing.T) {
	restore := SetEnsureBridgeModForTest(func() (string, error) {
		return "/fake/home/.argus/bridge-mod/abc/argus-bridge", nil
	})
	defer restore()
	// The real routing/skills seams return "" under go test, so the only
	// injected flag here is the bridge's.
	t.Run("claude with bridge enabled", func(t *testing.T) {
		cfg := testConfig()
		cfg.Bridge.Enabled = true
		task := &model.Task{Name: "t", Prompt: "go", Worktree: t.TempDir()}
		cmd, _, err := BuildCmd(task, cfg, false)
		testutil.NoError(t, err)
		testutil.Equal(t, cmd.Args[2],
			"claude --dangerously-skip-permissions --permission-mode plan --plugin-dir '/fake/home/.argus/bridge-mod/abc/argus-bridge' --plugin-dir '/fake/home/.argus/bridge-mod/abc/argus-hint' -- 'go'")
	})

	t.Run("resume keeps the flag before the resume id", func(t *testing.T) {
		cfg := testConfig()
		cfg.Bridge.Enabled = true
		task := &model.Task{Name: "t", SessionID: "sid", Worktree: t.TempDir()}
		cmd, _, err := BuildCmd(task, cfg, true)
		testutil.NoError(t, err)
		testutil.Equal(t, cmd.Args[2],
			"claude --dangerously-skip-permissions --permission-mode plan --plugin-dir '/fake/home/.argus/bridge-mod/abc/argus-bridge' --plugin-dir '/fake/home/.argus/bridge-mod/abc/argus-hint' --resume 'sid'")
	})

	t.Run("hint off loads the bridge alone", func(t *testing.T) {
		cfg := testConfig()
		cfg.Bridge.Enabled = true
		off := false
		cfg.Board.Hint.Enabled = &off
		task := &model.Task{Name: "t", Prompt: "go", Worktree: t.TempDir()}
		cmd, _, err := BuildCmd(task, cfg, false)
		testutil.NoError(t, err)
		testutil.Equal(t, cmd.Args[2],
			"claude --dangerously-skip-permissions --permission-mode plan --plugin-dir '/fake/home/.argus/bridge-mod/abc/argus-bridge' -- 'go'")
	})

	t.Run("thresholds travel in the environment", func(t *testing.T) {
		cfg := testConfig()
		turns, away := 4, 0
		cfg.Board.Hint.Turns, cfg.Board.Hint.AwayMinutes = &turns, &away
		task := &model.Task{ID: "T1", Name: "t", Prompt: "go", Worktree: t.TempDir()}
		cmd, _, err := BuildCmd(task, cfg, false)
		testutil.NoError(t, err)
		testutil.True(t, slices.Contains(cmd.Env, "ARGUS_BOARD_HINT=4:0"))
	})

	t.Run("disabled", func(t *testing.T) {
		cfg := testConfig() // Bridge.Enabled false
		task := &model.Task{Name: "t", Prompt: "go", Worktree: t.TempDir()}
		cmd, _, err := BuildCmd(task, cfg, false)
		testutil.NoError(t, err)
		testutil.Equal(t, cmd.Args[2], "claude --dangerously-skip-permissions --permission-mode plan -- 'go'")
	})

	t.Run("non-claude families never get it", func(t *testing.T) {
		cfg := testConfig()
		cfg.Bridge.Enabled = true
		for backend, want := range map[string]string{
			"codex":    "codex --dangerously-bypass-approvals-and-sandbox -- 'go'",
			"pi":       "pi --model 'anthropic/claude-sonnet-5' 'go'",
			"opencode": "opencode --auto --prompt 'go'",
			"bare":     "my-agent -- 'go'",
		} {
			task := &model.Task{Name: "t", Backend: backend, Prompt: "go", Worktree: t.TempDir()}
			cmd, _, err := BuildCmd(task, cfg, false)
			testutil.NoError(t, err)
			testutil.Equal(t, cmd.Args[2], want)
		}
	})

	t.Run("materialize error is non-fatal", func(t *testing.T) {
		restore := SetEnsureBridgeModForTest(func() (string, error) { return "", errors.New("disk full") })
		defer restore()
		cfg := testConfig()
		cfg.Bridge.Enabled = true
		task := &model.Task{Name: "t", Prompt: "go", Worktree: t.TempDir()}
		cmd, _, err := BuildCmd(task, cfg, false)
		testutil.NoError(t, err)
		testutil.Equal(t, cmd.Args[2], "claude --dangerously-skip-permissions --permission-mode plan -- 'go'")
	})

	t.Run("empty dir (go test) adds nothing", func(t *testing.T) {
		restore := SetEnsureBridgeModForTest(func() (string, error) { return "", nil })
		defer restore()
		cfg := testConfig()
		cfg.Bridge.Enabled = true
		task := &model.Task{Name: "t", Prompt: "go", Worktree: t.TempDir()}
		cmd, _, err := BuildCmd(task, cfg, false)
		testutil.NoError(t, err)
		testutil.Equal(t, cmd.Args[2], "claude --dangerously-skip-permissions --permission-mode plan -- 'go'")
	})
}

func TestFamilyBridgeModCapability(t *testing.T) {
	for _, tt := range []struct {
		kind backendkind.Kind
		want bool
	}{
		{backendkind.Claude, true}, {backendkind.Codex, false}, {backendkind.Pi, false},
		{backendkind.Opencode, false}, {backendkind.Antigravity, false}, {backendkind.Cursor, false},
	} {
		t.Run(string(tt.kind), func(t *testing.T) {
			testutil.Equal(t, FamilyForKind(tt.kind).BridgeMod, tt.want)
		})
	}
	t.Run("custom", func(t *testing.T) {
		// A kind no family claims resolves to customFamily itself (not just
		// "absent from the list").
		fam := FamilyForKind(backendkind.Kind("no-such-cli"))
		testutil.True(t, fam == customFamily)
		testutil.False(t, fam.BridgeMod)
	})
}
