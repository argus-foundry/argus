// Package testenv makes the Go test suite hermetic with respect to the
// environment of whatever agent is running it.
//
// An argus/hera worker (Claude or Codex) exports its own identity into every
// child process: ARGUS_TASK_ID, ARGUS_MODEL, CODEX_HOME, CLAUDE_CODE_SESSION_ID
// and friends. `go test` inherits all of it, and production code that reads
// the ambient environment (BuildCmd's profile env, Codex session-ID capture,
// the Claude session-marker scrub) then sees the AGENT's state instead of the
// test's fixture. CI exports none of these, so the suite passes there and
// false-fails in a worker sandbox.
//
// The scrub also detaches every git process the tests start from the host's Git
// configuration (see isolateGit), so throwaway repos never sign or run hooks.
//
// Every test package installs this scrub from a TestMain:
//
//	func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }
//
// A test that needs one of these variables sets it itself with t.Setenv; the
// scrub only guarantees a clean baseline. The AST guard in this package fails
// if a package with tests forgets the TestMain.
package testenv

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/claudeenv"
)

// argusOwned are the variables Argus itself exports to (or reads from) an
// agent session. This is an explicit list, not an ARGUS_* prefix strip: tests
// own ARGUS_TEST_* helper-process variables that must survive.
var argusOwned = []string{
	"ARGUS_TASK_ID",
	"ARGUS_ARCHETYPE",
	"ARGUS_MODEL",
	"ARGUS_PROFILE",
	"ARGUS_SANDBOXED",
	"ARGUS_BOUNCED",
	"ARGUS_BRIDGE_GENERATION",
	"ARGUS_BOARD_HINT",
	"ARGUS_HOST_SUSPENDED",
	"ARGUS_TOKEN",
	"ARGUS_DATA_DIR",
	"ARGUS_TYPING_LOG",
	"ARGUS_GIT_SIGN_CONFIG_ERROR",
	"ARGUS_GIT_SIGN_PUBLIC_KEY_ERROR",
	"ARGUS_GIT_SIGN_TOKEN",
	"ARGUS_GIT_SIGN_URL",
	"ARGUS_RESIDENT",
	"ARGUS_ARTIFACT_ACCOUNT",
	// config.StandaloneTakkDisabledEnv (a literal: config's tests import us).
	"TAKK_PLUGIN_DISABLED",
}

// codexOwned are the Codex CLI's per-session/home variables. CODEX_HOME and
// CODEX_SQLITE_HOME redirect Codex session-ID capture to the live user DB.
var codexOwned = []string{
	"CODEX_HOME",
	"CODEX_SQLITE_HOME",
	"CODEX_THREAD_ID",
	"CODEX_API_KEY",
}

// otherAgent are backend config/credential variables that BuildCmd and the
// account/spawn-env code read or strip.
var otherAgent = []string{
	"CLAUDE_CONFIG_DIR",
	"OPENCODE_CONFIG_CONTENT",
	"OPENAI_API_KEY",
}

// Names returns the full denylist: every variable Main removes.
func Names() []string {
	var out []string
	out = append(out, argusOwned...)
	out = append(out, codexOwned...)
	out = append(out, otherAgent...)
	out = append(out, claudeenv.ParentSessionMarkers...)
	out = append(out, claudeenv.AuthOverrides...)
	out = append(out, claudeenv.ForcePersistenceVar)
	slices.Sort(out)
	return slices.Compact(out)
}

// gitIsolation is the Git environment every test process runs with: no system
// or global config, so a developer's commit.gpgsign, signing program and
// core.hooksPath never reach a fixture repo. This matches CI.
var gitIsolation = map[string]string{
	"GIT_CONFIG_GLOBAL":   os.DevNull,
	"GIT_CONFIG_NOSYSTEM": "1",
}

// isGitInjection reports whether name injects Git config through the
// environment, which outranks every config file (an argus agent-key session
// turns signing on this way).
func isGitInjection(name string) bool {
	switch name {
	case "GIT_CONFIG", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS":
		return true
	}
	return strings.HasPrefix(name, "GIT_CONFIG_KEY_") || strings.HasPrefix(name, "GIT_CONFIG_VALUE_")
}

// gitInjections returns the injection variables currently set.
func gitInjections() []string {
	var out []string
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); isGitInjection(name) {
			out = append(out, name)
		}
	}
	return out
}

// Scrub unsets every denylisted and Git-injection variable, applies
// gitIsolation, and returns the names it removed.
func Scrub() []string {
	var removed []string
	for _, name := range append(Names(), gitInjections()...) {
		if _, ok := os.LookupEnv(name); !ok {
			continue
		}
		removed = append(removed, name)
		if err := os.Unsetenv(name); err != nil {
			panic("testenv: unsetenv " + name + ": " + err.Error())
		}
	}
	for name, value := range gitIsolation {
		if err := os.Setenv(name, value); err != nil {
			panic("testenv: setenv " + name + ": " + err.Error())
		}
	}
	return removed
}

// Main scrubs the environment and runs the package's tests. Use as
// os.Exit(testenv.Main(m)); packages with their own setup call Scrub directly
// before it.
func Main(m *testing.M) int {
	Scrub()
	return m.Run()
}

// AssertScrubbed fails the test if any denylisted or Git-injection variable is
// set, or Git is not isolated. Call it from a package-level guard test: it
// proves the package's TestMain ran the scrub even when the surrounding shell
// is a contaminated worker env.
func AssertScrubbed(t testing.TB) {
	t.Helper()
	for _, name := range append(Names(), gitInjections()...) {
		if v, ok := os.LookupEnv(name); ok {
			t.Errorf("%s leaked into the test process (len %d): TestMain must call testenv.Main/Scrub", name, len(v))
		}
	}
	for name, want := range gitIsolation {
		if got := os.Getenv(name); got != want {
			t.Errorf("%s = %q, want %q: TestMain must call testenv.Main/Scrub", name, got, want)
		}
	}
}
