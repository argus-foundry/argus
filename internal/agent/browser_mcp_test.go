package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/browserruntime"
	"github.com/argus-foundry/argus/internal/model"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBrowserServerClassification(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		args          []string
		want          browserServerKind
	}{
		{"npx", "npx", []string{"-y", "@playwright/mcp@0.0.86"}, browserOwned},
		{"binary", "/usr/local/bin/playwright-mcp", nil, browserOwned},
		{"node", "node", []string{"/cache/node_modules/@playwright/mcp/cli.js"}, browserOwned},
		{"attached", "npx", []string{"@playwright/mcp@latest", "--cdp-endpoint", "http://127.0.0.1:9222"}, browserAttached},
		{"remote endpoint", "npx", []string{"@playwright/mcp", "--endpoint", "ws://127.0.0.1:9222"}, browserAttached},
		{"remote endpoint equals", "npx", []string{"@playwright/mcp", "--endpoint=ws://127.0.0.1:9222"}, browserAttached},
		{"empty endpoint", "npx", []string{"@playwright/mcp", "--endpoint", ""}, browserAmbiguous},
		{"empty endpoint equals", "npx", []string{"@playwright/mcp", "--endpoint="}, browserAmbiguous},
		{"extension", "npx", []string{"@playwright/mcp", "--extension"}, browserAttached},
		{"unrelated", "npx", []string{"other-server"}, browserOther},
		{"shell unknown", "sh", []string{"-c", "npx @playwright/mcp"}, browserAmbiguous},
		{"config unknown", "npx", []string{"@playwright/mcp", "--config", "policy.json"}, browserAmbiguous},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyBrowserServer(browserServer{Command: tc.command, Args: tc.args})
			testutil.Equal(t, got, tc.want)
		})
	}
}

func browserFixture(t *testing.T, path, body string) {
	t.Helper()
	testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	testutil.NoError(t, os.WriteFile(path, []byte(body), 0o600))
}

func TestClaudeBrowserPrecedence(t *testing.T) {
	home, wt := t.TempDir(), t.TempDir()
	configDir := filepath.Join(home, ".claude")
	browserFixture(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"pw":{"command":"npx","args":["@playwright/mcp"]},"other":{"command":"other"}}}`)
	browserFixture(t, filepath.Join(wt, ".mcp.json"), `{"mcpServers":{"pw":{"command":"npx","args":["@playwright/mcp","--extension"]},"project":{"command":"playwright-mcp"}}}`)
	browserFixture(t, filepath.Join(configDir, "settings.json"), `{"enabledPlugins":{"browser@example":true,"disabled@example":false}}`)
	plugin := filepath.Join(home, "plugin")
	browserFixture(t, filepath.Join(plugin, ".mcp.json"), `{"mcpServers":{"local":{"command":"npx","args":["@playwright/mcp"]},"attached":{"command":"playwright-mcp","args":["--extension"]}}}`)
	browserFixture(t, filepath.Join(configDir, "plugins", "installed_plugins.json"), `{"version":2,"plugins":{"browser@example":[{"scope":"user","installPath":`+strconv.Quote(plugin)+`}]}}`)
	before, err := os.ReadFile(filepath.Join(home, ".claude.json"))
	testutil.NoError(t, err)
	plan, err := discoverClaudeBrowsers("", home, wt)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, plan.Aliases, []string{"plugin:browser:local", "project"})
	// Project scope overrides user scope for the same alias; attached plugin stays.
	after, err := os.ReadFile(filepath.Join(home, ".claude.json"))
	testutil.NoError(t, err)
	testutil.Equal(t, string(after), string(before))
}

func TestBrowserFlagsPreserveUnrelatedAndAttachments(t *testing.T) {
	plan := browserMCPPlan{Aliases: []string{"local"}, Plugins: map[string][]string{"browser@example": {"pw"}}}
	for _, tc := range []struct {
		name  string
		flags func(browserMCPPlan, string, string) string
	}{
		{"claude", claudeBrowserFlag}, {"codex", codexBrowserFlag},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flag := tc.flags(plan, "/bin/argus", "/private/policy.json")
			testutil.Contains(t, flag, "argus_browser")
			testutil.Contains(t, flag, "local")
			testutil.Equal(t, strings.Contains(flag, "strict-mcp-config"), false)
			testutil.Equal(t, strings.Contains(flag, "other"), false)
		})
	}
}

func TestCodexBrowserDiscovery(t *testing.T) {
	home, wt := t.TempDir(), t.TempDir()
	browserFixture(t, filepath.Join(home, "config.toml"), "[mcp_servers.pw]\ncommand='npx'\nargs=['@playwright/mcp']\n[mcp_servers.other]\ncommand='unrelated'\n[plugins.'browser@example']\nenabled=true\n")
	browserFixture(t, filepath.Join(wt, ".codex", "config.toml"), "[mcp_servers.pw]\nenabled=false\n[mcp_servers.project]\ncommand='playwright-mcp'\n")
	plugin := filepath.Join(home, "plugins", "cache", "example", "browser", "1.0")
	browserFixture(t, filepath.Join(plugin, ".mcp.json"), `{"mcpServers":{"local":{"command":"playwright-mcp"},"attach":{"command":"playwright-mcp","args":["--extension"]},"other":{"command":"other"}}}`)
	plan, err := discoverCodexBrowsers(home, wt)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, plan.Aliases, []string{"project"})
	testutil.DeepEqual(t, plan.Plugins, map[string][]string{"browser@example": {"local"}})
	// The CLI chooses the active version. Older owned aliases must not disable
	// a user's attachment in the newly active version.
	browserFixture(t, filepath.Join(home, "plugins", "cache", "example", "browser", "2.0", ".mcp.json"), `{"mcpServers":{"local":{"command":"playwright-mcp","args":["--extension"]}}}`)
	plan, err = discoverCodexBrowsers(home, wt)
	testutil.NoError(t, err)
	testutil.Equal(t, len(plan.Plugins["browser@example"]), 0)
}

func TestBrowserDiscoveryMalformedSources(t *testing.T) {
	for _, backend := range []string{"claude", "codex"} {
		t.Run(backend, func(t *testing.T) {
			home, wt := t.TempDir(), t.TempDir()
			var err error
			if backend == "claude" {
				browserFixture(t, filepath.Join(wt, ".mcp.json"), "{")
				_, err = discoverClaudeBrowsers(filepath.Join(home, ".claude"), home, wt)
			} else {
				browserFixture(t, filepath.Join(home, "config.toml"), "[")
				_, err = discoverCodexBrowsers(home, wt)
			}
			testutil.Error(t, err)
		})
	}
}

func TestCodexPluginAliasEnablement(t *testing.T) {
	for _, reenable := range []bool{false, true} {
		t.Run(strconv.FormatBool(reenable), func(t *testing.T) {
			home, worktree := t.TempDir(), t.TempDir()
			browserFixture(t, filepath.Join(home, "config.toml"), "[plugins.'browser@example']\nenabled=true\n[plugins.'browser@example'.mcp_servers.pw]\nenabled=false\n")
			browserFixture(t, filepath.Join(home, "plugins", "cache", "example", "browser", "1.0", ".mcp.json"), `{"mcpServers":{"pw":{"command":"sh","args":["-c","npx @playwright/mcp"]},"other":{"command":"unrelated"}}}`)
			if reenable {
				browserFixture(t, filepath.Join(worktree, ".codex", "config.toml"), "[plugins.'browser@example'.mcp_servers.pw]\nenabled=true\n")
			}
			plan, err := discoverCodexBrowsers(home, worktree)
			testutil.Equal(t, err != nil, reenable)
			if !reenable {
				testutil.Equal(t, len(plan.Plugins["browser@example"]), 0)
			}
		})
	}
}

func TestPluginMCPDirectMap(t *testing.T) {
	root := t.TempDir()
	browserFixture(t, filepath.Join(root, ".mcp.json"), `{"playwright":{"command":"npx","args":["@playwright/mcp@latest"]}}`)
	servers, _, err := readPluginBrowserServers(root)
	testutil.NoError(t, err)
	aliases, err := classifyBrowserAliases(servers)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, aliases, []string{"playwright"})
}

func TestBrowserOverrideFlagsRespectBackendMeanings(t *testing.T) {
	for _, tc := range []struct {
		command string
		want    bool
	}{
		{"claude -p", false}, {"claude -c", false}, {"claude --settings custom.json", true},
		{"codex -c mcp_servers.pw.enabled=true", true}, {"codex -p custom", true}, {"codex --model example", false},
	} {
		t.Run(tc.command, func(t *testing.T) {
			testutil.Equal(t, browserConfigOverride(tc.command, FamilyOf(tc.command)), tc.want)
		})
	}
}

func TestClaudeExplicitDefaultDirectoryUsesItsOwnAccountFile(t *testing.T) {
	home, wt := t.TempDir(), t.TempDir()
	dir := filepath.Join(home, ".claude")
	browserFixture(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"default":{"command":"playwright-mcp"}}}`)
	browserFixture(t, filepath.Join(dir, ".claude.json"), `{"mcpServers":{"explicit":{"command":"playwright-mcp"}}}`)
	plan, err := discoverClaudeBrowsers(dir, home, wt)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, plan.Aliases, []string{"explicit"})
	plan, err = discoverClaudeBrowsers("", home, wt)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, plan.Aliases, []string{"default"})
}

func TestBuildCmdManagedBrowserFreshAndResume(t *testing.T) {
	for _, backend := range []string{"claude", "codex"} {
		for _, resume := range []bool{false, true} {
			t.Run(backend+strconv.FormatBool(resume), func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				sandboxAvailabilityForSignalTest(t, true)
				cfg := testConfig()
				cfg.Sandbox.Enabled = true
				cfg.Browser.IdleTimeoutSeconds = 90
				task := &model.Task{ID: "browser-fixture", Backend: backend, Worktree: t.TempDir(), SessionID: "session", Prompt: "go"}
				cmd, cleanup, err := BuildCmd(task, cfg, resume)
				testutil.NoError(t, err)
				if cleanup != nil {
					t.Cleanup(cleanup)
				}
				testutil.Contains(t, cmd.Args[2], "argus_browser")
				var path string
				for _, item := range cmd.Env {
					if value, ok := strings.CutPrefix(item, browserruntime.PolicyEnv+"="); ok {
						path = value
					}
				}
				p, err := browserruntime.ReadPolicy(path)
				testutil.NoError(t, err)
				testutil.Equal(t, p.TaskID, task.ID)
				testutil.Equal(t, p.Worktree, task.Worktree)
				testutil.Equal(t, p.IdleTimeoutSeconds, 90)
				testutil.Equal(t, p.Sandboxed, true)
				testutil.Equal(t, strings.Contains(cmd.Args[2], "/Applications/Google Chrome.app"), false)
			})
		}
	}
}

func TestManagedBrowserPolicyUsesActualSandboxWrapper(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	sandboxAvailabilityForSignalTest(t, true)
	cfg := testConfig()
	cfg.Sandbox.Enabled = true
	wt := t.TempDir()
	t.Setenv("TMPDIR", filepath.Join(wt, "missing"))
	cmd, cleanup, err := BuildCmd(&model.Task{ID: "fallback", Backend: "claude", Worktree: wt}, cfg, false)
	testutil.NoError(t, err)
	testutil.Nil(t, cleanup)
	for _, entry := range cmd.Env {
		if path, ok := strings.CutPrefix(entry, browserruntime.PolicyEnv+"="); ok {
			p, err := browserruntime.ReadPolicy(path)
			testutil.NoError(t, err)
			testutil.False(t, p.Sandboxed)
			return
		}
	}
	t.Fatal("managed browser policy missing")
}

func TestResidentBrowserDeniesDoNotReplacePermissionSettings(t *testing.T) {
	flag := claudePermissionRulesFlag(ResidentPolicy{Allow: []string{"Read"}, BrowserDenied: []string{"pw"}})
	_, raw, _ := strings.Cut(flag, " --settings ")
	var settings map[string]any
	testutil.NoError(t, json.Unmarshal([]byte(strings.Trim(raw, "'")), &settings))
	testutil.True(t, settings["permissions"] != nil)
	testutil.True(t, settings["deniedMcpServers"] != nil)
	flag = claudeBrowserFlag(browserMCPPlan{Aliases: []string{"pw"}, SettingsDelivered: true}, "/argus", "/policy")
	testutil.False(t, strings.Contains(flag, " --settings "))
}
