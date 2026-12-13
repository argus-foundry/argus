package tutorial

// GettingAround is lesson 1: the three moves everything else builds on.
// Content is Go data in this slice; a closed GoalKind enum keeps it honest and
// lessons_test.go validates every goal and every {key:...} reference.
var GettingAround = Lesson{
	ID:    "getting-around",
	Title: "Getting around",
	Steps: []Step{
		{
			ID: "projects-tab", Title: "Switched to Projects",
			Instruction: "Press {key:global.tab_hera} to switch to the Projects tab, where coordinators and their workers live.",
			Hint:        "Just press {key:global.tab_hera}. Tabs are numbered 1 Tasks, 2 Projects, 3 Settings.",
			Goal:        Goal{Kind: GoalTabSwitched, Tab: "projects"},
		},
		{
			ID: "tasks-tab", Title: "Back on Tasks",
			Instruction: "Press {key:global.tab_tasks} to come back to the Tasks tab.",
			Hint:        "Press {key:global.tab_tasks} to return to Tasks.",
			Goal:        Goal{Kind: GoalTabSwitched, Tab: "tasks"},
		},
		{
			ID: "open-help", Title: "Opened help",
			Instruction: "Press {key:global.help} to open the help overlay. It lists every key for the screen you are on.",
			Hint:        "Press {key:global.help} (shift+/ on most keyboards).",
			Goal:        Goal{Kind: GoalHelpOpened},
		},
		{
			ID: "close-help", Title: "Closed help",
			Instruction: "Press {lit:Esc} to close help.",
			Hint:        "{lit:Esc} closes the overlay and returns you to where you were.",
			Goal:        Goal{Kind: GoalHelpClosed},
		},
		{
			ID: "open-palette", Title: "Opened the palette",
			Instruction: "Press {key:global.palette} to open the command palette. Type to filter; every action you can run here is listed with its key.",
			Hint:        "Press {key:global.palette}. If you forget a key, the palette is how you find it.",
			Goal:        Goal{Kind: GoalPaletteOpened},
		},
		{
			ID: "close-palette", Title: "Closed the palette",
			Instruction: "Press {lit:Esc} to close the palette.",
			Hint:        "{lit:Esc} closes the palette without running anything.",
			Goal:        Goal{Kind: GoalPaletteClosed},
		},
		{
			ID: "done", Title: "Lesson complete",
			Instruction: "That's lesson 1: tabs, help and the palette. Next up is lesson 2, your first task. It isn't built yet, so you can stop here. Hide this panel with {key:global.coach}, or open the palette ({key:global.palette}) and pick Quit tutorial.",
			Goal:        Goal{Kind: GoalNone},
		},
	},
}

// Lessons is the ordered lesson set. Only lesson 1 exists in this slice.
var Lessons = []Lesson{GettingAround}
