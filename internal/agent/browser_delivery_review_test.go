package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBrowserStaticShellArgs(t *testing.T) {
	for _, wrapper := range []string{`sh -c 'claude --plugin-dir /fixture'`, `env OPTIONS=value claude`, `eval 'claude --plugin-dir /fixture'`} {
		t.Run(wrapper, func(t *testing.T) { testutil.True(t, browserConfigOverride(wrapper, FamilyOf("claude"))) })
	}
	for _, tc := range []struct {
		command string
		args    []string
		valid   bool
	}{
		{`claude --model "some model"`, []string{"claude", "--model", "some model"}, true},
		{`claude --model ''`, []string{"claude", "--model", ""}, true},
		{`claude --model 'a'\''b'`, []string{"claude", "--model", "a'b"}, true},
		{`claude --model "a\qb"`, []string{"claude", "--model", `a\qb`}, true},
		{`claude --model "a\"b"`, []string{"claude", "--model", `a"b`}, true},
		{"claude --mo\\\ndel safe", []string{"claude", "--model", "safe"}, true},
		{`claude --model '$literal'`, []string{"claude", "--model", "$literal"}, true},
		{`claude "$expanded"`, nil, false},
		{`claude \`, nil, false},
		{`claude 'unterminated`, nil, false},
		{"", nil, false},
	} {
		t.Run(tc.command, func(t *testing.T) {
			args, ok := browserCommandArgs(tc.command)
			testutil.Equal(t, ok, tc.valid)
			if ok {
				testutil.DeepEqual(t, args, tc.args)
			}
		})
	}
	for _, command := range []string{`codex -cmcp_servers.pw.enabled=true`, `codex -pprofile`} {
		t.Run(command, func(t *testing.T) { testutil.True(t, browserConfigOverride(command, FamilyOf(command))) })
	}
}

func TestBrowserEntryPointNotArgumentMentions(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		args          []string
		want          browserServerKind
	}{
		{"npx data", "npx", []string{"unrelated-server", "@playwright/mcp"}, browserOther},
		{"node data", "node", []string{"/tmp/unrelated.js", "/x/node_modules/@playwright/mcp/cli.js"}, browserOther},
		{"npm data", "npm", []string{"exec", "unrelated-server", "@playwright/mcp"}, browserOther},
		{"pnpm data", "pnpm", []string{"dlx", "unrelated-server", "@playwright/mcp"}, browserOther},
		{"bunx data", "bunx", []string{"unrelated-server", "@playwright/mcp"}, browserOther},
		{"npm view", "npm", []string{"view", "@playwright/mcp"}, browserOther},
		{"npx registry argument", "npx", []string{"--registry", "https://example.invalid/@playwright/mcp", "unrelated-server"}, browserOther},
		{"node require unrelated", "node", []string{"--require", "unrelated", "/x/node_modules/@playwright/mcp/cli.js"}, browserOwned},
		{"node bool", "node", []string{"--no-warnings", "/x/node_modules/@playwright/mcp/cli.js"}, browserOwned},
		{"node require target", "node", []string{"--require", "/x/node_modules/@playwright/mcp/cli.js", "/tmp/unrelated.js"}, browserAmbiguous},
		{"node unknown option", "node", []string{"--unknown", "/x/node_modules/@playwright/mcp/cli.js"}, browserAmbiguous},
		{"npm real", "npm", []string{"exec", "--yes", "--", "@playwright/mcp@0.0.86"}, browserOwned},
		{"pnpm real", "pnpm", []string{"dlx", "@playwright/mcp@0.0.86"}, browserOwned},
		{"bunx real", "bunx", []string{"--bun", "@playwright/mcp"}, browserOwned},
		{"package real", "npx", []string{"--package", "@playwright/mcp@0.0.86", "playwright-mcp", "--extension"}, browserAttached},
		{"package decoy", "npx", []string{"--package", "@playwright/mcp@0.0.86", "unrelated-server"}, browserOther},
		{"attachment positional decoy", "npx", []string{"@playwright/mcp", "--", "--extension"}, browserOwned},
		{"empty attach flag", "npx", []string{"@playwright/mcp", "--cdp-endpoint", ""}, browserAmbiguous},
		{"empty attach assignment", "npx", []string{"@playwright/mcp", "--cdp-endpoint="}, browserAmbiguous},
		{"node assigned require target", "node", []string{"--require=/x/node_modules/@playwright/mcp/cli.js", "/tmp/unrelated.js"}, browserAmbiguous},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Equal(t, classifyBrowserServer(browserServer{Command: tc.command, Args: tc.args}), tc.want)
		})
	}
}

func TestBrowserTemplateSeparatorWouldHideInjectedPolicy(t *testing.T) {
	command := "claude -- prompt"
	// BuildCmd appends policy flags; after this separator they are positional
	// arguments, so the template must be rejected before an agent is started.
	args, ok := browserCommandArgs(command + claudeBrowserFlag(browserMCPPlan{}, "/fixture/argus", "/fixture/policy.json"))
	testutil.True(t, ok)
	testutil.Equal(t, args[1], "--")
	testutil.Contains(t, strings.Join(args[2:], " "), "--mcp-config")
	testutil.True(t, browserConfigOverride(command, FamilyOf("claude")))
}

func TestCodexBrowserVersionOrdering(t *testing.T) {
	for _, tc := range []struct{ lower, higher string }{
		{"1.9.0", "1.10.0"}, {"1.0.0-alpha.2", "1.0.0-alpha.10"}, {"1.0.0-alpha", "1.0.0"},
		{"1.0.0+2", "1.0.0+10"}, {"1.0.0+1", "1.0.0+01"}, {"1.0.0", "1.0.0+0"},
		{"1.0.0+1", "1.0.0+alpha"}, {"1.0.0+alpha", "1.0.0+alpha.1"},
		// Rust's parser rejects short versions and uint64 overflow; its store
		// falls back to lexical comparison whenever either side is invalid.
		{"1.10", "1.9"}, {"18446744073709551616.0.0", "2.0.0"},
	} {
		t.Run(tc.lower+" < "+tc.higher, func(t *testing.T) {
			testutil.True(t, compareCodexBrowserVersions(tc.lower, tc.higher) < 0)
			testutil.True(t, compareCodexBrowserVersions(tc.higher, tc.lower) > 0)
			testutil.Equal(t, compareCodexBrowserVersions(tc.lower, tc.lower), 0)
		})
	}
	base := t.TempDir()
	testutil.NoError(t, os.Mkdir(filepath.Join(base, "bad version"), 0700))
	testutil.NoError(t, os.WriteFile(filepath.Join(base, "3.0.0"), nil, 0600))
	target := t.TempDir()
	testutil.NoError(t, os.Symlink(target, filepath.Join(base, "4.0.0")))
	root, err := activeCodexBrowserPlugin(base)
	testutil.NoError(t, err)
	testutil.Equal(t, root, "")
	_, err = activeCodexBrowserPlugin(filepath.Join(base, "missing"))
	testutil.Error(t, err)
}

func TestCodexProjectPluginTableRetainsEnablement(t *testing.T) {
	home, wt := t.TempDir(), t.TempDir()
	browserFixture(t, filepath.Join(home, "config.toml"), "[plugins.'browser@example']\nenabled=false\n")
	browserFixture(t, filepath.Join(wt, ".codex", "config.toml"), "[plugins.'browser@example']\nremote_plugin_id='test-plugin'\n")
	browserFixture(t, filepath.Join(home, "plugins", "cache", "example", "browser", "1.0.0", ".mcp.json"), "{")
	plan, err := discoverCodexBrowsers(home, wt)
	testutil.NoError(t, err)
	testutil.Equal(t, len(plan.Plugins), 0)
}
