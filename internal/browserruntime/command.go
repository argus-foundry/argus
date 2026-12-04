package browserruntime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/argus-foundry/argus/internal/uxlog"
)

// Command validates provenance before starting Node. Browser revision/executable
// validation happens again inside the runtime; no fallback or install occurs.
func Command(dataDir, policyPath string, args []string, env []string) (*exec.Cmd, error) {
	if len(args) == 0 || args[0] != "mcp" && args[0] != "run" {
		return nil, errors.New("usage: argus browser mcp | run [--headed] <script>")
	}
	p, err := ReadPolicy(policyPath)
	if err != nil {
		return nil, err
	}
	root, err := Materialize(dataDir)
	if err != nil {
		return nil, err
	}
	if p.BrowsersPath != filepath.Join(root, "browsers") {
		return nil, errors.New("managed browser policy references a different runtime; restart the task session")
	}
	for _, file := range []string{"@playwright/mcp/package.json", "playwright/package.json", "@modelcontextprotocol/sdk/package.json"} {
		if fi, err := os.Stat(filepath.Join(root, "node_modules", file)); err != nil || !fi.Mode().IsRegular() {
			return nil, errors.New("managed browser runtime is missing; run argus browser install on the host")
		}
	}
	node, err := exec.LookPath("node")
	if err != nil {
		return nil, errors.New("managed browser runtime requires Node.js 20 or newer")
	}
	cmd := exec.Command(node, append([]string{filepath.Join(root, "cli.mjs")}, args...)...)
	cmd.Env = cleanRuntimeEnv(env)
	cmd.Env = append(cmd.Env, PolicyEnv+"="+policyPath, "PLAYWRIGHT_BROWSERS_PATH="+p.BrowsersPath)
	return cmd, nil
}

// Remove executable/config injection options inherited from a parent agent.
// The runtime reads only the resolved policy; Node preload options would run
// before that validation and therefore must not survive this boundary.
func cleanRuntimeEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, item := range env {
		key, _, _ := strings.Cut(item, "=")
		if strings.HasPrefix(key, "PLAYWRIGHT_") || key == PolicyEnv || key == "ARGUS_BROWSER_HELPER" || key == "NODE_OPTIONS" || key == "NODE_PATH" {
			continue
		}
		out = append(out, item)
	}
	return out
}

// Install is an explicit host operation, never part of starting an agent. npm
// scripts are disabled and package versions/integrities come from the embedded
// lockfile. Upstream output is not logged because it may contain configuration.
func Install(ctx context.Context, dataDir string, out io.Writer) error {
	root, err := Materialize(dataDir)
	if err != nil {
		return err
	}
	for _, tool := range []string{"npm", "node"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("managed browser installation requires %s", tool)
		}
	}
	env := cleanRuntimeEnv(os.Environ())
	env = append(env, "PLAYWRIGHT_BROWSERS_PATH="+filepath.Join(root, "browsers"))
	steps := []struct {
		name string
		args []string
	}{
		{"npm", []string{"ci", "--omit=dev", "--ignore-scripts", "--no-audit", "--no-fund", "--registry=https://registry.npmjs.org"}},
		{"node", []string{filepath.Join(root, "node_modules", "playwright", "cli.js"), "install", "chromium"}},
	}
	for i, step := range steps {
		if _, err := fmt.Fprintf(out, "Installing managed browser runtime (%d/%d)\n", i+1, len(steps)); err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, step.name, step.args...)
		cmd.Dir, cmd.Env = root, env
		if err := cmd.Run(); err != nil {
			uxlog.Log("[browser] install failed step=%d", i+1)
			return fmt.Errorf("managed browser installation step %d failed; check host network access and cache write permissions", i+1)
		}
	}
	uxlog.Log("[browser] install complete runtime=%s", filepath.Base(root))
	_, err = fmt.Fprintf(out, "Installed %s\n", filepath.Base(root))
	return err
}
