package api

import (
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestDecisionStaticAssets(t *testing.T) {
	page, err := staticFS.ReadFile("static/decide-sqlite.html")
	testutil.NoError(t, err)
	text := string(page)
	for _, forbidden := range []string{"https://", "http://", "innerHTML", "fonts.googleapis", "artifact-database", "SketchStates", "data-hot", "variant-aurora"} {
		t.Run(forbidden, func(t *testing.T) { testutil.Equal(t, strings.Contains(text, forbidden), false) })
	}
	testutil.Equal(t, strings.Index(text, "history.replaceState") < strings.Index(text, "await fetch("), true)
	sw, err := staticFS.ReadFile("static/sw.js")
	testutil.NoError(t, err)
	source := string(sw)
	testutil.Contains(t, source, "if (url.pathname === '/decide' || url.pathname.startsWith('/decide/')) return")
	testutil.Contains(t, source, "argus-shell-v136")
	for _, asset := range []string{"/vendor/local-paths.js", "/vendor/local-paths.css"} {
		t.Run(asset, func(t *testing.T) {
			testutil.Contains(t, text, asset)
			testutil.Contains(t, source, asset)
			_, err := staticFS.ReadFile("static" + asset)
			testutil.NoError(t, err)
		})
	}
	shell := source[strings.Index(source, "const SHELL_ASSETS"):strings.Index(source, "];")]
	testutil.Equal(t, strings.Contains(shell, "/decide"), false)
}
