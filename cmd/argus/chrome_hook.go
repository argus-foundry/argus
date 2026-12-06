package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
)

// runChromeHookCommand is `argus chrome-hook`, the PreToolUse hook Argus puts
// on every Claude session it spawns (see agent.BuildCmd).
func runChromeHookCommand() {
	chromeHook(os.Stdin, os.Stdout, os.Getenv("ARGUS_TASK_ID"), loadChromeConfig)
}

// loadChromeConfig reads config.toml fresh, so a human's grant applies to a
// running session. The DB is not consulted: the grant is file-only.
func loadChromeConfig() (config.ChromeConfig, error) {
	loader := config.NewFileLoader(filepath.Join(db.DataDir(), config.FileName))
	cfg := loader.Apply(config.DefaultConfig())
	return cfg.Chrome, loader.Err()
}

// chromeHook denies a claude-in-chrome call made inside an Argus task. It
// writes nothing otherwise, leaving the normal permission rules in charge (a
// grant must not auto-approve).
func chromeHook(in io.Reader, out io.Writer, taskID string, load func() (config.ChromeConfig, error)) {
	if taskID == "" {
		return
	}
	var event struct {
		Tool string `json:"tool_name"`
	}
	// The settings matcher already limits this hook to Chrome tools, so an
	// undecodable event is still denied.
	if err := json.NewDecoder(in).Decode(&event); err == nil && !strings.HasPrefix(event.Tool, agent.ChromeToolPrefix) {
		return
	}
	cfg, err := load()
	if err == nil && (!cfg.RedirectEnabled() || cfg.Allows(taskID)) {
		return
	}
	reason := chromeDenyReason(taskID)
	if err != nil {
		reason += " (Argus could not load its config, so no grant applies.)"
	}
	_ = json.NewEncoder(out).Encode(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName":            "PreToolUse",
		"permissionDecision":       "deny",
		"permissionDecisionReason": reason,
	}})
}

// chromeDenyReason deliberately omits how a grant is made: the model reads it,
// and an unsandboxed agent could follow a recipe. The README tells the human.
func chromeDenyReason(taskID string) string {
	return "Argus tasks don't drive the human's real Chrome. Use Playwright instead: the `playwright` MCP tools " +
		"browser_navigate, browser_snapshot and browser_take_screenshot, or a Playwright script. " +
		"Call browser_close when you're done and close every browser you start. " +
		"If the human explicitly needs their own Chrome (for example a signed-in session), only they can grant it: " +
		fmt.Sprintf("tell them this task's id is %s and point them to \"Browser automation\" in the Argus README.", taskID)
}
