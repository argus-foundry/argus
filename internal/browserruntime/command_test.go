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

func TestCommandRejectsUnavailableOrMismatchedRuntime(t *testing.T) {
	for _, scenario := range []string{"missing policy", "damaged asset", "different cache", "package directory", "missing node"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			_, policy, err := CreatePolicy(root, "task", root, 300, true)
			testutil.NoError(t, err)
			cache, err := Materialize(root)
			testutil.NoError(t, err)
			for _, file := range []string{"@playwright/mcp/package.json", "playwright/package.json", "@modelcontextprotocol/sdk/package.json"} {
				path := filepath.Join(cache, "node_modules", file)
				testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
				testutil.NoError(t, os.WriteFile(path, []byte("{}"), 0600))
			}
			var message string
			switch scenario {
			case "missing policy":
				testutil.NoError(t, os.Remove(policy))
				message = "policy is unavailable"
			case "damaged asset":
				testutil.NoError(t, os.WriteFile(filepath.Join(cache, "cli.mjs"), []byte("changed"), 0600))
				message = "differs; reinstall"
			case "different cache":
				root = t.TempDir()
				message = "different runtime"
			case "package directory":
				path := filepath.Join(cache, "node_modules", "playwright", "package.json")
				testutil.NoError(t, os.Remove(path))
				testutil.NoError(t, os.Mkdir(path, 0700))
				message = "runtime is missing"
			case "missing node":
				t.Setenv("PATH", t.TempDir())
				message = "requires Node.js"
			}
			cmd, err := Command(root, policy, []string{"run", "job.mjs"}, nil)
			testutil.Nil(t, cmd)
			if err == nil {
				t.Fatal("invalid runtime produced a launch command")
			}
			testutil.Contains(t, err.Error(), message)
		})
	}
}
