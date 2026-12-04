package agent

import (
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBuildCmd_PiLaunchModel(t *testing.T) {
	for _, tc := range []struct {
		name, command, backendModel, taskModel, sessionID, wantModel, wantCommand string
		resume                                                                    bool
	}{
		{name: "fresh default", wantModel: "anthropic/claude-sonnet-5"},
		{name: "backend model", backendModel: "openai-codex/gpt-5.4", wantModel: "openai-codex/gpt-5.4"},
		{name: "task override", backendModel: "ollama/qwen3:32b", taskModel: "openai-codex/gpt-5.4", wantModel: "openai-codex/gpt-5.4"},
		{name: "command wins", command: `pi "--model" 'ollama/qwen3:8b'`, taskModel: "openai-codex/gpt-5.4"},
		{name: "explicit cloud provider", command: "pi --provider openai-codex", backendModel: "gpt-5.4", wantModel: "gpt-5.4"},
		{name: "explicit local provider fallback", command: "pi --provider 'ollama'", wantModel: "qwen3:32b"},
		{name: "resume keeps model", resume: true, sessionID: "pi-session"},
		{name: "command resumes explicitly", command: "pi --continue"},
		{name: "resume with provider only restores saved model", command: "pi --provider 'ollama' --name 'kept title' --provider ollama", wantCommand: "pi --name 'kept title'", resume: true, sessionID: "pi-session"},
		{name: "resume override", resume: true, sessionID: "pi-session", taskModel: "ollama/qwen3:8b", wantModel: "ollama/qwen3:8b"},
		{name: "resume without id is fresh", resume: true, wantModel: "anthropic/claude-sonnet-5"},
		{name: "quoted mention is not a model flag", command: `pi --system-prompt 'try --model example'`, wantModel: "anthropic/claude-sonnet-5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			command := tc.command
			if command == "" {
				command = "pi"
			}
			cfg := config.Config{Backends: map[string]config.Backend{"pi": {Command: command, Model: tc.backendModel}}}
			task := &model.Task{Backend: "pi", Worktree: t.TempDir(), Model: tc.taskModel, SessionID: tc.sessionID}
			cmd, _, err := BuildCmd(task, cfg, tc.resume)
			testutil.NoError(t, err)
			if tc.wantCommand != "" {
				command = tc.wantCommand
			}
			if tc.wantModel != "" {
				command += " --model '" + tc.wantModel + "'"
			}
			if tc.sessionID != "" {
				command += " --session '" + tc.sessionID + "'"
			}
			testutil.Equal(t, strings.TrimSpace(cmd.Args[len(cmd.Args)-1]), command)
		})
	}
}

func TestBuildCmd_PiProfileModel(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := config.Config{Backends: map[string]config.Backend{"pi": {
		Command: "pi",
		Model:   "anthropic/claude-sonnet-5",
		Models:  []string{"ollama/qwen3:8b"},
	}}}
	writeLibraryProfile(t, "default", "[archetype.code_slice]\nmodels = { pi = \"ollama/qwen3:8b\" }\n")
	task := &model.Task{Backend: "pi", Archetype: "code_slice", Worktree: t.TempDir()}
	var preflight launchPreflight
	cmd, _, err := buildCmd(task, cfg, false, &preflight)
	testutil.NoError(t, err)
	testutil.Equal(t, cmd.Args[len(cmd.Args)-1], "pi --model 'ollama/qwen3:8b'")
	testutil.Equal(t, preflight.model, "qwen3:8b")
}
