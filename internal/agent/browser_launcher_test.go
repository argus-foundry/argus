package agent

import (
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestBrowserLauncherOptionBoundaries(t *testing.T) {
	const entry = "/fixture/node_modules/@playwright/mcp/cli.js"
	for _, tc := range []struct {
		name, command string
		args          []string
		kind          browserServerKind
		forward       []string
	}{
		{"node terminator", "node", []string{"--", entry, "--extension"}, browserOwned, []string{"--extension"}},
		{"node preload assignment", "node", []string{"--require=safe-loader", entry, "--headless"}, browserOwned, []string{"--headless"}},
		{"node missing preload", "node", []string{"--require"}, browserOther, nil},
		{"empty npm", "npm", nil, browserOther, nil},
		{"unsupported npm option", "npm", []string{"--prefix", "fixture", "exec", "@playwright/mcp"}, browserAmbiguous, nil},
		{"assigned registry", "npx", []string{"--registry=https://example.invalid", "@playwright/mcp", "--extension"}, browserOwned, []string{"--extension"}},
		{"missing package value", "npx", []string{"--package"}, browserOther, nil},
		{"unknown launcher option", "npx", []string{"--unsupported", "@playwright/mcp"}, browserAmbiguous, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args, kind := browserLauncherArgs(browserServer{Command: tc.command, Args: tc.args})
			testutil.Equal(t, kind, tc.kind)
			testutil.DeepEqual(t, args, tc.forward)
		})
	}
}
