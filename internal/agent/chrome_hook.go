package agent

import "os"

// ChromeToolPrefix is the tool-name prefix of Claude Code's Chrome integration,
// which drives the human's real browser.
const ChromeToolPrefix = "mcp__claude-in-chrome__"

// chromeHookCommandFn builds the PreToolUse command that redirects Chrome calls
// to Playwright: the absolute path of the spawning argus binary, so it does not
// depend on PATH. Empty under `go test` (so exact-command tests are unaffected);
// a package var so tests can stub it.
var chromeHookCommandFn = func() string {
	if isTestBinary() {
		return ""
	}
	return chromeHookCommand(os.Executable())
}

func chromeHookCommand(exe string, err error) string {
	if err != nil || exe == "" {
		return "argus chrome-hook"
	}
	if !shellSafeWord.MatchString(exe) {
		exe = shellQuote(exe)
	}
	return exe + " chrome-hook"
}

// chromePreToolUse is the `hooks.PreToolUse` settings block running command.
// onFailure blocks: a hook that cannot run must not let Chrome calls through.
func chromePreToolUse(command string) []any {
	return []any{map[string]any{"matcher": ChromeToolPrefix + ".*", "hooks": []any{map[string]any{
		"type": "command", "command": command, "timeout": 10, "onFailure": "block",
	}}}}
}
