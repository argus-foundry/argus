package tui

import (
	"strconv"

	"github.com/argus-foundry/argus/internal/tui/theme"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/gdamore/tcell/v2"
)

func (sv *SettingsView) toggleTasksRail() {
	next := !sv.tasksRail
	if err := sv.database.SetConfigValue("ui.tasks_rail", strconv.FormatBool(next)); err != nil {
		sv.tasksRailError = "Could not save: " + err.Error()
		uxlog.Log("[tasks-rail] preference persist failed: %v", err)
		return
	}
	sv.tasksRail = sv.database.Config().UI.TasksRail
	sv.tasksRailError = ""
	sv.rebuildRows()
	uxlog.Log("[tasks-rail] preference enabled=%v", sv.tasksRail)
	if sv.OnTasksRailToggle != nil {
		sv.OnTasksRailToggle(sv.tasksRail)
	}
}

func (sv *SettingsView) renderTasksRailDetail(screen tcell.Screen, x, y, w, h int) {
	lines := []string{"Persistent task rail", "", "Keep project tasks visible beside the selected agent.", "Browse without starting sessions; Enter opens the agent.", "Ctrl+Q returns to the rail. Applies immediately.", "", "[enter/▶] toggle  [◀] rail"}
	if sv.tasksRailError != "" {
		lines = append(lines, sv.tasksRailError)
	}
	for i, line := range lines {
		if i >= h {
			break
		}
		style := theme.StyleDimmed
		if i == 0 {
			style = theme.StyleTitle
		}
		widget.DrawText(screen, x, y+i, w, line, style)
	}
}

func (sv *SettingsView) toggleTaskBoard() {
	if err := sv.database.SetConfigValue("ui.task_board", strconv.FormatBool(!sv.taskBoardEnabled)); err != nil {
		sv.taskBoardError = "Could not save: " + err.Error()
		uxlog.Log("[board] enable preference failed: %v", err)
		return
	}
	sv.taskBoardEnabled = sv.database.Config().UI.TaskBoard
	sv.taskBoardError = ""
	sv.rebuildRows()
	uxlog.Log("[board] task board enabled=%v", sv.taskBoardEnabled)
	if sv.OnTaskBoardToggle != nil {
		sv.OnTaskBoardToggle(sv.taskBoardEnabled)
	}
}

func (sv *SettingsView) renderTaskBoardToggle(screen tcell.Screen, x, y, w, h int) {
	sv.renderTaskBoardSettings(screen, x, y, w, h, []string{
		"Task board",
		"",
		"Show the board in the right rail of every task that can have one.",
		"Changes apply immediately.",
		"",
		"[enter/▶] toggle  [◀] rail",
	})
}

func (sv *SettingsView) toggleBoardPaletteContext() {
	if err := sv.database.SetConfigValue("ui.board_palette_context", strconv.FormatBool(!sv.boardPaletteContext)); err != nil {
		sv.taskBoardError = "Could not save: " + err.Error()
		uxlog.Log("[board] palette context preference failed: %v", err)
		return
	}
	sv.boardPaletteContext = sv.database.Config().UI.BoardPaletteContext
	sv.taskBoardError = ""
	sv.rebuildRows()
	uxlog.Log("[board] palette context enabled=%v", sv.boardPaletteContext)
	if sv.OnBoardPaletteContextToggle != nil {
		sv.OnBoardPaletteContextToggle(sv.boardPaletteContext)
	}
}

func (sv *SettingsView) renderBoardPaletteContext(screen tcell.Screen, x, y, w, h int) {
	sv.renderTaskBoardSettings(screen, x, y, w, h, []string{
		"Board palette context",
		"",
		"Show the Palette: Decide label in task board footers",
		"when it fits. Changes apply immediately.",
		"",
		"[enter/▶] toggle  [◀] rail",
	})
}

func (sv *SettingsView) renderTaskBoardSettings(screen tcell.Screen, x, y, w, h int, lines []string) {
	if sv.taskBoardError != "" {
		lines = append(lines, sv.taskBoardError)
	}
	for i, line := range lines[:min(h, len(lines))] {
		style := theme.StyleDimmed
		if i == 0 {
			style = theme.StyleTitle
		}
		widget.DrawText(screen, x, y+i, w, line, style)
	}
}
