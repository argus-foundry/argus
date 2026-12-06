package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/testutil"
)

const chromeEvent = `{"hook_event_name":"PreToolUse","tool_name":"mcp__claude-in-chrome__navigate"}`

func chromeDecision(t *testing.T, out []byte) (decision, reason string) {
	t.Helper()
	if len(out) == 0 {
		return "", ""
	}
	var got struct {
		Out struct {
			Event    string `json:"hookEventName"`
			Decision string `json:"permissionDecision"`
			Reason   string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	testutil.NoError(t, json.Unmarshal(out, &got))
	testutil.Equal(t, got.Out.Event, "PreToolUse")
	return got.Out.Decision, got.Out.Reason
}

func TestChromeHook(t *testing.T) {
	off := false
	for _, tc := range []struct {
		name, task, event string
		cfg               config.ChromeConfig
		err               error
		deny              bool
	}{
		{name: "denied", task: "42", event: chromeEvent, deny: true},
		{name: "outside argus", event: chromeEvent},
		{name: "other tool", task: "42", event: `{"tool_name":"mcp__playwright__browser_navigate"}`},
		{name: "granted", task: "42", event: chromeEvent, cfg: config.ChromeConfig{AllowTasks: []string{"42"}}},
		{name: "other task granted", task: "42", event: chromeEvent, cfg: config.ChromeConfig{AllowTasks: []string{"7"}}, deny: true},
		{name: "redirect off", task: "42", event: chromeEvent, cfg: config.ChromeConfig{Redirect: &off}},
		{name: "config error", task: "42", event: chromeEvent, cfg: config.ChromeConfig{AllowTasks: []string{"42"}}, err: errors.New("bad toml"), deny: true},
		{name: "garbage event", task: "42", event: `nope`, deny: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			chromeHook(strings.NewReader(tc.event), &out, tc.task, func() (config.ChromeConfig, error) { return tc.cfg, tc.err })
			decision, reason := chromeDecision(t, out.Bytes())
			if !tc.deny {
				testutil.Equal(t, out.String(), "")
				return
			}
			testutil.Equal(t, decision, "deny")
			for _, want := range []string{"browser_navigate", "browser_snapshot", "browser_take_screenshot", "browser_close", "task's id is 42", "Browser automation"} {
				testutil.Contains(t, reason, want)
			}
			// No self-grant recipe in what the model reads.
			testutil.False(t, strings.Contains(reason, "allow_tasks") || strings.Contains(reason, "config.toml"))
			if tc.err != nil {
				testutil.Contains(t, reason, "could not load its config")
			}
		})
	}
}

// The grant is read from disk on each call, so it applies mid-session.
func TestLoadChromeConfig_Live(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg, err := loadChromeConfig()
	testutil.NoError(t, err)
	testutil.False(t, cfg.Allows("42"))

	path := filepath.Join(db.DataDir(), config.FileName)
	testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	testutil.NoError(t, os.WriteFile(path, []byte("[chrome]\nallow_tasks = [\"42\"]\n"), 0o600))
	cfg, err = loadChromeConfig()
	testutil.NoError(t, err)
	testutil.True(t, cfg.Allows("42"))

	testutil.NoError(t, os.WriteFile(path, []byte("[chrome\n"), 0o600))
	_, err = loadChromeConfig()
	if err == nil {
		t.Fatal("want parse error")
	}
}
