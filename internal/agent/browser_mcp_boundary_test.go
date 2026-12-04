package agent

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestClaudeBrowserPluginScopePrecedence(t *testing.T) {
	for _, selected := range []string{"project", "local"} {
		t.Run(selected, func(t *testing.T) {
			home, wt := t.TempDir(), t.TempDir()
			config := filepath.Join(home, ".claude")
			browserFixture(t, filepath.Join(config, "settings.json"), `{"enabledPlugins":{"browser@example":true}}`)
			var installations []map[string]string
			for _, scope := range []string{"user", "project", "local"} {
				plugin := t.TempDir()
				browserFixture(t, filepath.Join(plugin, ".claude-plugin", "plugin.json"), `{"name":"selected"}`)
				browserFixture(t, filepath.Join(plugin, ".mcp.json"), `{"`+scope+`":{"command":"playwright-mcp"}}`)
				project := wt
				if scope == "local" && selected == "project" {
					project = t.TempDir()
				}
				installations = append(installations, map[string]string{"scope": scope, "projectPath": project, "installPath": plugin})
			}
			registry, err := json.Marshal(map[string]any{"version": 2, "plugins": map[string]any{"browser@example": installations}})
			testutil.NoError(t, err)
			browserFixture(t, filepath.Join(config, "plugins", "installed_plugins.json"), string(registry))
			plan, err := discoverClaudeBrowsers(config, home, wt)
			testutil.NoError(t, err)
			testutil.DeepEqual(t, plan.Aliases, []string{"plugin:selected:" + selected})
		})
	}
}

func TestBrowserDiscoveryRejectsMalformedInputs(t *testing.T) {
	for _, path := range []string{"project", "settings", "registry", "plugin", "manifest", "wrapped servers", "bare servers"} {
		t.Run(path, func(t *testing.T) {
			home, wt, plugin := t.TempDir(), t.TempDir(), t.TempDir()
			config := filepath.Join(home, ".claude")
			var err error
			switch path {
			case "project":
				browserFixture(t, filepath.Join(wt, ".mcp.json"), "{")
			case "settings":
				browserFixture(t, filepath.Join(config, "settings.json"), "{")
			case "registry":
				browserFixture(t, filepath.Join(config, "plugins", "installed_plugins.json"), "{")
			case "plugin":
				browserFixture(t, filepath.Join(plugin, ".mcp.json"), "{")
			case "manifest":
				browserFixture(t, filepath.Join(plugin, ".claude-plugin", "plugin.json"), "{")
			case "wrapped servers":
				browserFixture(t, filepath.Join(plugin, ".mcp.json"), `{"mcpServers":42}`)
			case "bare servers":
				browserFixture(t, filepath.Join(plugin, ".mcp.json"), `{"pw":42}`)
			}
			if path == "project" || path == "settings" || path == "registry" {
				_, err = discoverClaudeBrowsers(config, home, wt)
			} else {
				_, _, err = readPluginBrowserServers(plugin)
			}
			testutil.Error(t, err)
		})
	}
}

func TestBrowserAliasBoundaries(t *testing.T) {
	no := false
	for _, tc := range []struct {
		name   string
		server browserServer
		want   browserServerKind
	}{
		{"disabled", browserServer{Command: "playwright-mcp", Enabled: &no}, browserOther},
		{"remote", browserServer{URL: "https://example.invalid/mcp"}, browserOther},
		{"env attachment", browserServer{Command: "playwright-mcp", Env: map[string]string{"PLAYWRIGHT_MCP_CDP_ENDPOINT": "http://127.0.0.1:9222"}}, browserAttached},
		{"config env", browserServer{Command: "playwright-mcp", Env: map[string]string{"PLAYWRIGHT_MCP_CONFIG": "config.json"}}, browserAmbiguous},
		{"substitution", browserServer{Command: "playwright-mcp", Args: []string{"${OPTIONS}"}}, browserAmbiguous},
	} {
		t.Run(tc.name, func(t *testing.T) { testutil.Equal(t, classifyBrowserServer(tc.server), tc.want) })
	}
	_, err := classifyBrowserAliases(map[string]browserServer{"argus_browser": {}})
	testutil.Error(t, err)
	_, err = classifyBrowserAliases(map[string]browserServer{"indirect": {Command: "sh", Args: []string{"-c", "playwright-mcp"}}})
	testutil.Error(t, err)
}

func TestBrowserOverrideQuotedShellArguments(t *testing.T) {
	for _, command := range []string{
		`claude '--plugin-dir' /fixture`,
		`claude "--plugin-dir=/fixture"`,
		`claude --plu'gin-dir' /fixture`,
		`claude --plugin\-dir /fixture`,
		`codex '-c' mcp_servers.browser.enabled=true`,
	} {
		t.Run(command, func(t *testing.T) {
			// Prove these fixture strings really become override arguments to a
			// shell; the production check must not compare their quoted spelling.
			out, err := exec.Command("/bin/sh", "-c", "set -- "+command+`; printf '%s\n' "$@"`).Output()
			testutil.NoError(t, err)
			argv := strings.Split(strings.TrimSpace(string(out)), "\n")
			testutil.True(t, len(argv) >= 2)
			testutil.True(t, strings.HasPrefix(argv[1], "--plugin-dir") || argv[1] == "-c")
			testutil.True(t, browserConfigOverride(command, FamilyOf(command)))
		})
	}
	for _, command := range []string{`claude --model 'safe model'`, `codex --model "safe"`} {
		t.Run(command, func(t *testing.T) { testutil.False(t, browserConfigOverride(command, FamilyOf(command))) })
	}
	for _, command := range []string{`claude $FLAGS`, "claude `echo ignored`", `claude ; other`, `claude --model "unterminated`, `claude --plugin* /fixture`, `claude -- "--plugin-dir"`} {
		t.Run(command, func(t *testing.T) { testutil.True(t, browserConfigOverride(command, FamilyOf(command))) })
	}
}

func TestCodexPluginActivationAndActiveVersion(t *testing.T) {
	for _, tc := range []struct {
		name, config string
		versions     map[string]string
		want         []string
	}{
		{"default disabled", "[plugins._default]\nenabled=false\n", map[string]string{"1.0.0": "{"}, nil},
		{"default disabled explicit nil", "[plugins._default]\nenabled=false\n[plugins.'browser@example']\n", map[string]string{"1.0.0": "{"}, nil},
		{"explicit enable", "[plugins._default]\nenabled=false\n[plugins.'browser@example']\nenabled=true\n", map[string]string{"1.0.0": `{"local":{"command":"playwright-mcp"}}`}, []string{"local"}},
		{"inactive malformed", "", map[string]string{"1.9.0": "{", "1.10.0": `{"local":{"command":"playwright-mcp"}}`}, []string{"local"}},
		{"active attached", "", map[string]string{"1.9.0": `{"local":{"command":"playwright-mcp"}}`, "1.10.0": `{"local":{"command":"playwright-mcp","args":["--extension"]}}`}, nil},
		{"local wins", "", map[string]string{"99.0.0": "{", "local": `{"local":{"command":"playwright-mcp"}}`}, []string{"local"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, wt := t.TempDir(), t.TempDir()
			browserFixture(t, filepath.Join(home, "config.toml"), tc.config)
			for version, body := range tc.versions {
				browserFixture(t, filepath.Join(home, "plugins", "cache", "example", "browser", version, ".mcp.json"), body)
			}
			plan, err := discoverCodexBrowsers(home, wt)
			testutil.NoError(t, err)
			testutil.DeepEqual(t, plan.Plugins["browser@example"], tc.want)
		})
	}
}

func TestPluginBrowserManifestForms(t *testing.T) {
	for _, tc := range []struct {
		name, manifest, extra string
		valid                 bool
	}{
		{"inline", `{"name":"named","mcpServers":{"pw":{"command":"playwright-mcp"}}}`, "", true},
		{"file", `{"mcpServers":"servers.json"}`, `{"pw":{"command":"playwright-mcp"}}`, true},
		{"wrapped file", `{"mcpServers":"servers.json"}`, `{"mcpServers":{"pw":{"command":"playwright-mcp"}}}`, true},
		{"missing file", `{"mcpServers":"servers.json"}`, "", false},
		{"escaping path", `{"mcpServers":"../servers.json"}`, "", false},
		{"unknown declaration", `{"mcpServers":42}`, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			browserFixture(t, filepath.Join(root, ".claude-plugin", "plugin.json"), tc.manifest)
			if tc.extra != "" {
				browserFixture(t, filepath.Join(root, "servers.json"), tc.extra)
			}
			servers, _, err := readPluginBrowserServers(root)
			if tc.valid {
				testutil.NoError(t, err)
				testutil.Equal(t, classifyBrowserServer(servers["pw"]), browserOwned)
			} else {
				testutil.Error(t, err)
			}
		})
	}
	_, _, err := readPluginBrowserServers("relative")
	testutil.Error(t, err)
}

func TestBrowserDiscoveryRejectsUnverifiableSources(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		claude           bool
	}{
		{"Claude registry version", ".claude/plugins/installed_plugins.json", `{"version":1}`, true},
		{"Claude missing plugin", ".claude/settings.json", `{"enabledPlugins":{"missing@example":true}}`, true},
		{"Claude managed servers", ".claude/settings.json", `{"managedMcpServers":{}}`, true},
		{"Codex missing plugin", "config.toml", "[plugins.'missing@example']\nenabled=true\n", false},
		{"Codex selected profile", "config.toml", "profile='special'\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, wt := t.TempDir(), t.TempDir()
			browserFixture(t, filepath.Join(home, tc.path), tc.body)
			var err error
			if tc.claude {
				_, err = discoverClaudeBrowsers("", home, wt)
			} else {
				_, err = discoverCodexBrowsers(home, wt)
			}
			testutil.Error(t, err)
		})
	}
	for _, file := range []string{"json", "toml"} {
		t.Run("unreadable "+file, func(t *testing.T) {
			var target map[string]any
			var err error
			if file == "json" {
				_, err = readBrowserJSON(t.TempDir(), &target)
			} else {
				_, err = readBrowserTOML(t.TempDir(), &target)
			}
			testutil.Error(t, err)
		})
	}
}

func TestCodexSourceBytesAndDisabledPluginPreserved(t *testing.T) {
	home, wt := t.TempDir(), t.TempDir()
	path := filepath.Join(home, "config.toml")
	body := "[plugins.'missing@example']\nenabled=false\n[plugins._default]\nenabled=true\n[mcp_servers.user]\ncommand='playwright-mcp'\n"
	browserFixture(t, path, body)
	browserFixture(t, filepath.Join(wt, ".codex", "config.toml"), "[mcp_servers.user]\nargs=['--extension']\n")
	plan, err := discoverCodexBrowsers(home, wt)
	testutil.NoError(t, err)
	testutil.Equal(t, len(plan.Aliases), 0)
	after, err := os.ReadFile(path)
	testutil.NoError(t, err)
	testutil.Equal(t, string(after), body)
}
