package tui

import (
	"strconv"

	"github.com/argus-foundry/argus/internal/tui/theme"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/gdamore/tcell/v2"
)

func (sv *SettingsView) toggleAgentChecklist() {
	next := !sv.agentChecklist
	if err := sv.database.SetConfigValue("ui.agent_checklist", strconv.FormatBool(next)); err != nil {
		sv.agentChecklistError = "Could not save: " + err.Error()
		uxlog.Log("[checklist] preference persist failed: %v", err)
		return
	}
	sv.agentChecklist = sv.database.Config().UI.AgentChecklist
	sv.agentChecklistError = ""
	sv.rebuildRows()
	uxlog.Log("[checklist] preference enabled=%v", sv.agentChecklist)
	if sv.OnAgentChecklistToggle != nil {
		sv.OnAgentChecklistToggle(sv.agentChecklist)
	}
}

func (sv *SettingsView) renderAgentChecklistDetail(screen tcell.Screen, x, y, w, h int) {
	lines := []string{
		"Agent checklist", "",
		"Show the active Claude Code or Codex plan in the task rail.",
		"Changes apply immediately.",
		"",
		"[enter/▶] toggle  [◀] rail",
	}
	if sv.agentChecklistError != "" {
		lines = append(lines, sv.agentChecklistError)
	}
	for i, line := range lines[:min(h, len(lines))] {
		style := theme.StyleDimmed
		if i == 0 {
			style = theme.StyleTitle
		}
		widget.DrawText(screen, x, y+i, w, line, style)
	}
}
