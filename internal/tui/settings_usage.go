package tui

import (
	"context"
	"fmt"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/tui/theme"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/argus-foundry/argus/internal/uxlog"
)

const (
	usageLimitsRefreshInterval = 30 * time.Second
	usageLimitsRemoteTimeout   = 5 * time.Second
	usageLimitsUnavailable     = "Cached usage unavailable"
)

type usageLimitWindow struct {
	label string
	pct   *float64
	reset string
	// health replaces the reading line when the account is signed out,
	// duplicate or unreadable (fix-unreadable-account-routing).
	health model.ClaudeUsageAccount
}

type usageLimitResult struct {
	snapshot model.ProviderUsage
	err      error
}

// usageLimitRefresh is owned by the UI thread. The worker only sends its
// result, buffered so it can exit even if the event loop has stopped.
type usageLimitRefresh struct {
	visible bool
	discard bool
	next    time.Time
	pending <-chan usageLimitResult
}

// refreshUsageLimits observes category/tab entry and is also called on the
// existing UI tick to publish results and periodically refresh the readout.
func (a *App) refreshUsageLimits() {
	r := &a.usageLimits
	visible := a.header.ActiveTab() == widget.TabSettings && a.settings.category == catUsageLimits
	if visible != r.visible {
		r.visible = visible
		if visible {
			r.next = time.Time{}
			a.settings.setUsageLimits(model.ProviderUsage{}, "Loading cached usage…")
		} else if r.pending != nil {
			r.discard = true
		}
	}
	if r.pending != nil {
		select {
		case result := <-r.pending:
			r.pending = nil
			if r.discard {
				uxlog.Log("[usage] discarded TUI snapshot after leaving Usage Limits")
			} else if result.err != nil {
				a.settings.setUsageLimits(model.ProviderUsage{}, usageLimitsUnavailable)
			} else {
				a.settings.setUsageLimits(result.snapshot, "")
			}
			r.discard = false
		default:
			return
		}
	}
	if !visible || time.Now().Before(r.next) {
		return
	}
	r.next = time.Now().Add(usageLimitsRefreshInterval)
	fetch := a.usageLimitSource()
	if fetch == nil {
		uxlog.Log("[usage] TUI snapshot skipped: no daemon usage source")
		a.settings.setUsageLimits(model.ProviderUsage{}, usageLimitsUnavailable)
		return
	}
	result := make(chan usageLimitResult, 1)
	r.pending = result
	go func() {
		snapshot, err := fetch()
		if err != nil {
			uxlog.Log("[usage] TUI snapshot failed: %v", err)
		} else {
			uxlog.Log("[usage] TUI snapshot received: claude_accounts=%d codex_available=%t", len(snapshot.Claude), snapshot.Codex != nil)
		}
		result <- usageLimitResult{snapshot, err}
	}()
}

func (a *App) usageLimitSource() func() (model.ProviderUsage, error) {
	if source, ok := a.db.(interface {
		ProviderUsage(context.Context) (model.ProviderUsage, error)
	}); ok {
		return func() (model.ProviderUsage, error) {
			ctx, cancel := context.WithTimeout(context.Background(), usageLimitsRemoteTimeout)
			defer cancel()
			return source.ProviderUsage(ctx)
		}
	}
	if source, ok := a.runner.(interface {
		ProviderUsage() (model.ProviderUsage, error)
	}); ok {
		return source.ProviderUsage
	}
	return nil
}

func (sv *SettingsView) setUsageLimits(snapshot model.ProviderUsage, notice string) {
	sv.usageNotice = notice
	sv.usageWindows = nil
	if notice == "" {
		for _, account := range snapshot.Claude {
			label := account.Name
			if account.Label != "" && account.Label != account.Name {
				label = fmt.Sprintf("%s (%s)", account.Label, account.Name)
			}
			usage := model.ClaudeUsageWindows{}
			if account.Usage != nil {
				usage = *account.Usage
			}
			sv.usageWindows = append(sv.usageWindows,
				usageLimitWindow{"Claude Code · Five-hour · " + label, usage.FiveHourPct, usage.FiveHourResetsAt, account},
				usageLimitWindow{"Claude Code · Weekly · " + label, usage.WeeklyPct, usage.WeeklyResetsAt, account},
			)
		}
		codex := usageLimitWindow{label: "Codex · Weekly · default"}
		if snapshot.Codex != nil {
			codex.pct, codex.reset = &snapshot.Codex.WeeklyPct, snapshot.Codex.WeeklyResetsAt
		}
		sv.usageWindows = append(sv.usageWindows, codex)
	}
	if sv.category == catUsageLimits {
		sv.rebuildRows()
		sv.cursor = min(sv.cursor, max(0, len(sv.rows)-1))
	}
}

func (sv *SettingsView) renderUsageLimits(screen tcell.Screen, x, y, w, h int) {
	if h <= 0 {
		return
	}
	if len(sv.usageWindows) == 0 {
		widget.DrawText(screen, x, y, w, sv.rows[0].label, theme.StyleDimmed)
		return
	}
	now := time.Now()
	size := max(1, h/2)
	overflow := h >= 3 && len(sv.usageWindows) > size
	if overflow {
		size = (h - 1) / 2 // leave room for the scroll hint
	}
	sv.scrollRows(size)
	end := min(len(sv.usageWindows), sv.scrollOff+size)
	for i := sv.scrollOff; i < end; i++ {
		window := sv.usageWindows[i]
		rowY := y + 2*(i-sv.scrollOff)
		style := tcell.StyleDefault
		prefix := "  "
		if i == sv.cursor && sv.focus == focusPane {
			style = style.Foreground(theme.ColorSelected).Bold(true)
			prefix = "▸ "
		}
		widget.DrawText(screen, x, rowY, w, prefix+sv.rows[i].label, style)
		if rowY+1 < y+h && w > 2 {
			widget.DrawText(screen, x+2, rowY+1, w-2, usageLimitLine(window, now), theme.StyleDimmed)
		}
	}
	if overflow {
		hint := "↑/↓ to scroll"
		if sv.focus == focusRail {
			hint = "→ then ↑/↓ to scroll"
		}
		widget.DrawText(screen, x, y+h-1, w, fmt.Sprintf("%d–%d of %d · %s", sv.scrollOff+1, end, len(sv.usageWindows), hint), theme.StyleDimmed)
	}
}

func usageLimitReading(pct *float64, reset string, now time.Time) string {
	if pct == nil {
		return "Unavailable"
	}
	if reset == "" {
		return fmt.Sprintf("%g%% used · reset unavailable", *pct)
	}
	at, err := time.Parse(time.RFC3339, reset)
	if err != nil || !now.Before(at) {
		return "Unavailable"
	}
	return fmt.Sprintf("%g%% used · resets %s", *pct, at.In(now.Location()).Format("Jan 02 15:04 MST"))
}

// usageLimitLine is a window's second line: the account's health when it is
// signed out or unreadable, otherwise its reading.
func usageLimitLine(window usageLimitWindow, now time.Time) string {
	if h := accountHealthLine(window.health, now); h != "" {
		return h
	}
	return usageLimitReading(window.pct, window.reset, now)
}

// accountHealthLine words a non-ok account health for Settings; "" when ok.
func accountHealthLine(a model.ClaudeUsageAccount, now time.Time) string {
	switch a.Health {
	case "signed_out":
		return fmt.Sprintf("Signed out — run /login (CLAUDE_CONFIG_DIR=%s claude)", a.ConfigDir)
	case "duplicate":
		return fmt.Sprintf("Same Claude login as %s — run /login (CLAUDE_CONFIG_DIR=%s claude) with the right account", a.DuplicateOf, a.ConfigDir)
	case "unreadable":
		if at, err := time.Parse(time.RFC3339, a.HealthSince); err == nil {
			return "Usage unreadable since " + at.In(now.Location()).Format("Jan 02 15:04 MST")
		}
		return "Usage unreadable"
	}
	return ""
}
