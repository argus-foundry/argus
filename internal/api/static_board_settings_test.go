package api

import (
	"os"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

// TestStaticIndex_BoardSettingsLink guards the web Settings pointer to the
// board's own Settings page: Takk owns those settings, so the SPA only reuses
// the Decide launcher and never grows theme/port fields of its own.
func TestStaticIndex_BoardSettingsLink(t *testing.T) {
	data, err := os.ReadFile("static/index.html")
	testutil.NoError(t, err)
	html := string(data)
	testutil.Contains(t, html, `id="board-settings-section"`)
	testutil.Contains(t, html, `id="board-settings-button" type="button" onclick="openDecide()"`)
	for _, forbidden := range []string{`id="board-theme"`, `id="board-port"`, `id="board-human-name"`} {
		if strings.Contains(html, forbidden) {
			t.Fatalf("web Settings must not duplicate Takk-owned board fields: found %s", forbidden)
		}
	}
}
