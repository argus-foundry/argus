package browserruntime

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestCommandRequiresInstalledRuntimeAndIgnoresInheritedLaunchOptions(t *testing.T) {
	root := t.TempDir()
	p, path, err := CreatePolicy(root, "task", root, 300, true)
	testutil.NoError(t, err)
	_, err = Command(root, path, []string{"mcp"}, nil)
	testutil.Error(t, err)
	cache := CacheDir(root)
	for _, file := range []string{"@playwright/mcp/package.json", "playwright/package.json", "@modelcontextprotocol/sdk/package.json"} {
		name := filepath.Join(cache, "node_modules", file)
		testutil.NoError(t, os.MkdirAll(filepath.Dir(name), 0o700))
		testutil.NoError(t, os.WriteFile(name, []byte("{}"), 0o600))
	}
	bin := t.TempDir()
	testutil.NoError(t, os.WriteFile(filepath.Join(bin, "node"), []byte("#!/bin/sh\nexit 0\n"), 0o700))
	t.Setenv("PATH", bin)
	cmd, err := Command(root, path, []string{"mcp"}, []string{"PATH=" + bin, "NODE_OPTIONS=--require=other", "NODE_PATH=other", "PLAYWRIGHT_MCP_BROWSER=chrome", "PLAYWRIGHT_BROWSERS_PATH=other", PolicyEnv + "=other"})
	testutil.NoError(t, err)
	testutil.DeepEqual(t, cmd.Env, []string{"PATH=" + bin, PolicyEnv + "=" + path, "PLAYWRIGHT_BROWSERS_PATH=" + p.BrowsersPath})
	testutil.DeepEqual(t, cmd.Args, []string{filepath.Join(bin, "node"), filepath.Join(cache, "cli.mjs"), "mcp"})
	_, err = Command(root, path, []string{"unknown"}, nil)
	testutil.Error(t, err)
}

func TestBrowserExecutableNeverUsesBrandedChrome(t *testing.T) {
	for _, platform := range []string{"darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64"} {
		for _, headed := range []bool{false, true} {
			t.Run(platform+map[bool]string{true: "headed", false: "headless"}[headed], func(t *testing.T) {
				path, err := bundleRelativePath(platform, headed)
				testutil.NoError(t, err)
				testutil.Equal(t, filepath.IsAbs(path), false)
				testutil.Contains(t, path, "1255")
				if !headed {
					testutil.Contains(t, path, "chrome-headless-shell")
				}
			})
		}
	}
	_, err := bundleRelativePath("windows-amd64", false)
	testutil.Error(t, err)
}
