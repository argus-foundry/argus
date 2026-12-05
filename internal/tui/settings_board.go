package tui

import (
	"fmt"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/tui/theme"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/gdamore/tcell/v2"
)

// boardInfo is what the Board category shows. Takk owns the board's settings
// (theme, defaults, ...) on its own Settings page; Argus only adds the listener
// port there, so the TUI points at the page instead of duplicating fields.
type boardInfo struct {
	port     int
	external bool
	disabled bool // [board] enabled = false
}

func (sv *SettingsView) loadBoardInfo(cfg config.Config) {
	sv.boardInfo = boardInfo{port: cfg.Board.Port, external: cfg.Board.URL != "", disabled: !cfg.Board.BoardEnabled()}
	if sv.boardInfo.port == 0 {
		sv.boardInfo.port = config.DefaultBoardPort
	}
}

func (sv *SettingsView) boardRows() []settingsRow {
	label := "Board settings: open the board and use the ⚙ gear"
	if sv.boardInfo.disabled {
		label = "Board disabled ([board] enabled = false)"
	}
	if sv.boardInfo.external {
		label = "Board settings: external board (configured there)"
	}
	return []settingsRow{{kind: srBoardInfo, label: label, key: "_board"}}
}

func (sv *SettingsView) renderBoardInfoDetail(screen tcell.Screen, x, y, w, h int) {
	widget.DrawText(screen, x, y, w, "Board settings", theme.StyleTitle)
	lines := []string{
		"Theme and the board's defaults live on the board's own",
		"Settings page. Open the board (Decide) in your browser",
		"and click the ⚙ gear. The same page is reachable from",
		"the web app's Settings.",
		"",
		"The board listener port is also edited there. It is",
		"saved right away and applies after the Argus daemon",
		"restarts:",
		"  " + config.BoardRestartCommand,
		"",
	}
	if sv.boardInfo.disabled {
		lines = []string{
			"The board is switched off: [board] enabled = false in",
			"~/.argus/config.toml. Argus runs no board listener and",
			"Decide and the board's Settings page are unavailable.",
			"",
			"Remove that line (or set it to true) and restart the",
			"daemon to turn the board back on:",
			"  " + config.BoardRestartCommand,
		}
	} else if sv.boardInfo.external {
		lines = []string{
			"[board] url selects an external board. Argus hosts no",
			"board of its own; use that board's Settings page.",
		}
	} else if !sv.remote {
		// A --remote client cannot see the daemon's [board] config, so it
		// would show the default rather than the configured port.
		lines = append(lines, fmt.Sprintf("Configured board port: %d", sv.boardInfo.port))
	}
	for i, line := range lines {
		if 2+i >= h {
			return
		}
		widget.DrawText(screen, x, y+2+i, w, line, theme.StyleDimmed)
	}
}
