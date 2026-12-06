package config

import "slices"

// ChromeConfig controls the redirect of agents from Claude-in-Chrome tools to
// Playwright. It is config.toml-only on purpose: no REST, MCP or Settings path
// writes it, and a sandboxed agent cannot write ~/.argus/config.toml, so only a
// human can grant Chrome.
type ChromeConfig struct {
	// Redirect installs the PreToolUse deny hook on spawned Claude sessions.
	// Pointer: absent means on. Use RedirectEnabled, never the field.
	Redirect *bool `toml:"redirect"`
	// AllowTasks lists task ids that may drive the human's real Chrome. Ids,
	// not names: an agent can rename its own task.
	AllowTasks []string `toml:"allow_tasks"`
}

// RedirectEnabled reports whether Chrome calls are redirected. Default true.
func (c ChromeConfig) RedirectEnabled() bool { return c.Redirect == nil || *c.Redirect }

// Allows reports whether the human granted taskID the use of Chrome.
func (c ChromeConfig) Allows(taskID string) bool {
	return taskID != "" && slices.Contains(c.AllowTasks, taskID)
}
