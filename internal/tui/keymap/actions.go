package keymap

import "slices"

// Context scopes a binding table. The same physical key can map to different
// actions in different contexts, so every Resolve call names its context.
type Context string

const (
	CtxGlobal    Context = "global"
	CtxTaskList  Context = "tasklist"
	CtxAgent     Context = "agent"
	CtxFilePnl   Context = "filepanel"
	CtxDiff      Context = "diff"
	CtxSettings  Context = "settings"
	CtxHeraRail  Context = "hera_rail"
	CtxHeraBoard Context = "hera_board"
)

// AllContexts is the ordered set of contexts (drives validation + help order).
var AllContexts = []Context{
	CtxGlobal, CtxTaskList, CtxAgent, CtxFilePnl, CtxDiff, CtxSettings, CtxHeraRail, CtxHeraBoard,
}

// Action is a stable, context-prefixed identifier for a rebindable command.
// The id after the "<context>." prefix is the key used in the config.toml table.
type Action string

const (
	// Global
	ActGlobalQuit           Action = "global.quit"
	ActGlobalHelp           Action = "global.help"
	ActGlobalTabTasks       Action = "global.tab_tasks"
	ActGlobalTabHera        Action = "global.tab_hera"
	ActGlobalTabSettings    Action = "global.tab_settings"
	ActGlobalRefresh        Action = "global.refresh"
	ActGlobalDestroy        Action = "global.destroy"
	ActGlobalFork           Action = "global.fork"
	ActGlobalOpenRepo       Action = "global.open_repo"
	ActGlobalOpenPR         Action = "global.open_pr"
	ActGlobalPrune          Action = "global.prune"
	ActGlobalPalette        Action = "global.palette"
	ActGlobalJumpNeedsInput Action = "global.jump_needs_input"
	ActGlobalRestoreRail    Action = "global.restore_rail"
	ActGlobalSwitcher       Action = "global.switcher"
	// Resident agent (add-resident-agent): ctrl+\ toggles to/from the resident
	// tab (unconditional global dispatch); 0 selects the tab directly.
	ActGlobalResident    Action = "global.resident"
	ActGlobalTabResident Action = "global.tab_resident"
	// ActGlobalCoach (add-tui-tutorial) hides or shows the docked tutorial
	// coach panel. A ctrl chord, so it can never be typed text; it also never
	// fires while a filter, inline edit or live pane holds the keyboard, never
	// in the agent view, and falls through untouched when no tutorial is active.
	ActGlobalCoach Action = "global.coach"

	// Task list
	ActTaskNew       Action = "tasklist.new"
	ActTaskStatusAdv Action = "tasklist.status_advance"
	ActTaskStatusRev Action = "tasklist.status_revert"
	ActTaskArchive   Action = "tasklist.archive"
	ActTaskPin       Action = "tasklist.pin"
	ActTaskRename    Action = "tasklist.rename"
	ActTaskCopy      Action = "tasklist.copy"
	ActTaskFilter    Action = "tasklist.filter"
	ActTaskHera      Action = "tasklist.toggle_hera"
	ActTaskExpandAll Action = "tasklist.expand_all"
	ActTaskInbox     Action = "tasklist.inbox"
	ActTaskArtifacts Action = "tasklist.artifacts"
	// ActTaskMoveAccount (add-account-move) moves the selected task to
	// another account and resumes it there; driven entirely by Argus, so it
	// works when the task's own account has no usage left.
	ActTaskMoveAccount Action = "tasklist.move_account"
	ActTaskDown        Action = "tasklist.nav_down"
	ActTaskUp          Action = "tasklist.nav_up"

	// Agent view (all bindings must carry a modifier)
	ActAgentLinks     Action = "agent.links"
	ActAgentArtifacts Action = "agent.artifacts"
	ActAgentSession   Action = "agent.session"
	ActAgentOpenPR    Action = "agent.open_pr"
	ActAgentDecide    Action = "agent.task_decide"
	ActAgentZoom      Action = "agent.zoom"
	ActAgentCopy      Action = "agent.copy"
	// ActAgentRerender (resize-without-restart) runs the size-drift kick on
	// demand. Default ctrl+n: a plain ctrl+letter every terminal delivers with no
	// setup (cmd+letter / ctrl+shift+letter are not).
	ActAgentRerender   Action = "agent.rerender"
	ActAgentPaneLeft   Action = "agent.pane_left"
	ActAgentPaneRight  Action = "agent.pane_right"
	ActAgentTaskPrev   Action = "agent.task_prev"
	ActAgentTaskNext   Action = "agent.task_next"
	ActAgentScrollUp   Action = "agent.scroll_up"
	ActAgentScrollDown Action = "agent.scroll_down"
	ActAgentScrollPgUp Action = "agent.scroll_pgup"
	ActAgentScrollPgDn Action = "agent.scroll_pgdn"
	ActAgentScrollEnd  Action = "agent.scroll_end"

	// File panel
	ActFileFilter   Action = "filepanel.filter"
	ActFileDown     Action = "filepanel.nav_down"
	ActFileUp       Action = "filepanel.nav_up"
	ActFileFinder   Action = "filepanel.finder"
	ActFileOpen     Action = "filepanel.open"
	ActFileEditor   Action = "filepanel.editor"
	ActFileTerminal Action = "filepanel.terminal"

	// Diff view. Finder/Open/Editor/Terminal deliberately mirror the
	// filepanel actions below (same keys, same handlers) rather than reusing
	// them directly: Resolve is scoped per Context with an independent
	// override table, and handleDiffKey never resolves CtxFilePnl, so these
	// hotkeys would go dead in diff mode without their own CtxDiff entries.
	ActDiffSplit      Action = "diff.split"
	ActDiffScrollDown Action = "diff.scroll_down"
	ActDiffScrollUp   Action = "diff.scroll_up"
	ActDiffFinder     Action = "diff.finder"
	ActDiffOpen       Action = "diff.open"
	ActDiffEditor     Action = "diff.editor"
	ActDiffTerminal   Action = "diff.terminal"

	// Settings (letter commands; arrows/h/l/enter are structural)
	ActSettingsDown     Action = "settings.nav_down"
	ActSettingsUp       Action = "settings.nav_up"
	ActSettingsDelete   Action = "settings.delete"
	ActSettingsNew      Action = "settings.new"
	ActSettingsEdit     Action = "settings.edit"
	ActSettingsQuickAdd Action = "settings.quick_add"
	ActSettingsApple    Action = "settings.apple_events"
	ActSettingsToggle   Action = "settings.toggle_schedule"
	ActSettingsRun      Action = "settings.run_schedule"
	ActSettingsModel    Action = "settings.edit_model"
	// ActSettingsCycleProbe/MoveUp/MoveDown back the backend-tier-routing
	// category's reorderable-list editor (add-tiered-backend-routing) — the
	// only category with per-row fields beyond a single toggle/cycle.
	ActSettingsCycleProbe   Action = "settings.cycle_probe"
	ActSettingsCycleAccount Action = "settings.cycle_account"
	ActSettingsMoveUp       Action = "settings.move_up"
	ActSettingsMoveDown     Action = "settings.move_down"

	// Hera rail mutations (Enter + nav are structural)
	ActHeraDelete  Action = "hera_rail.delete"
	ActHeraSpawn   Action = "hera_rail.spawn_worker"
	ActHeraRename  Action = "hera_rail.rename"
	ActHeraArchive Action = "hera_rail.archive"
	ActHeraPin     Action = "hera_rail.pin"
	ActHeraStatAdv Action = "hera_rail.status_advance"
	ActHeraStatRev Action = "hera_rail.status_revert"
	// ActHeraKanbanAdv/ActHeraKanbanRev step a TOP-LEVEL coordinator's
	// independent kanban_status (add-hera-kanban-status) — a wholly separate
	// axis from ActHeraStatAdv/ActHeraStatRev, which step a ROLE's
	// hera_role_status. Never confuse the two: different data, different
	// selection gate (kanban fires only on a top-level orchestrator header),
	// different stepping rule (kanban wraps; status clamps).
	ActHeraKanbanAdv Action = "hera_rail.kanban_advance"
	ActHeraKanbanRev Action = "hera_rail.kanban_revert"
	ActHeraAdopt     Action = "hera_rail.adopt"
	ActHeraNewCoord  Action = "hera_rail.new_coordinator"
	ActHeraClear     Action = "hera_rail.clear_archive"
	// ActHeraCleanup (add-merge-safety-review) is the global Cleanup action:
	// opens the merge-safety review popup over the full cross-project
	// stuck-task backlog. Selection-INDEPENDENT like ActHeraNewCoord — it
	// fires even on an empty rail, since its candidate set is never scoped to
	// a coordinator.
	ActHeraCleanup Action = "hera_rail.cleanup"
	ActHeraInbox   Action = "hera_rail.inbox"
	// ActHeraMoveAccount is ActTaskMoveAccount for the selected role's task.
	ActHeraMoveAccount   Action = "hera_rail.move_account"
	ActBoardDecide       Action = "hera_board.decide"
	ActBoardToggle       Action = "hera_board.toggle"
	ActBoardReply        Action = "hera_board.reply"
	ActBoardDismiss      Action = "hera_board.dismiss"
	ActBoardStart        Action = "hera_board.start"
	ActBoardSendBack     Action = "hera_board.send_back"
	ActBoardDefer        Action = "hera_board.defer"
	ActBoardShowDeferred Action = "hera_board.show_deferred"
	ActBoardShowFinished Action = "hera_board.show_finished"
	ActBoardDown         Action = "hera_board.down"
	ActBoardUp           Action = "hera_board.up"
	ActBoardCopy         Action = "hera_board.copy"
	ActBoardTabPrev      Action = "hera_board.tab_prev"
	ActBoardTabNext      Action = "hera_board.tab_next"
	ActBoardPick1        Action = "hera_board.pick_1"
	ActBoardPick2        Action = "hera_board.pick_2"
	ActBoardPick3        Action = "hera_board.pick_3"
	ActBoardPick4        Action = "hera_board.pick_4"
	ActBoardPick5        Action = "hera_board.pick_5"
	ActBoardPick6        Action = "hera_board.pick_6"
	ActBoardPick7        Action = "hera_board.pick_7"
	ActBoardPick8        Action = "hera_board.pick_8"
	ActBoardPick9        Action = "hera_board.pick_9"
)

var boardOptionActions = [...]Action{
	ActBoardPick1, ActBoardPick2, ActBoardPick3, ActBoardPick4, ActBoardPick5,
	ActBoardPick6, ActBoardPick7, ActBoardPick8, ActBoardPick9,
}

// BoardOptionIndex returns the zero-based option position, or -1 for other actions.
func BoardOptionIndex(action Action) int { return slices.Index(boardOptionActions[:], action) }

// BoardOptionBindings returns the bindings in displayed option order.
func (m *Keymap) BoardOptionBindings() [len(boardOptionActions)]Binding {
	var bindings [len(boardOptionActions)]Binding
	for i, action := range boardOptionActions {
		bindings[i], _ = m.BindingFor(CtxHeraBoard, action)
	}
	return bindings
}

func optionalAgentBoardAction(ctx Context, act Action) bool {
	return ctx == CtxAgent && act == ActAgentDecide
}

// defaultSpecs is THE source of truth for argus's built-in bindings, mirroring
// the historical hardcoded literals. config.Keybindings carries overrides only.
var defaultSpecs = map[Context]map[Action]string{
	CtxGlobal: {
		ActGlobalQuit: "q", ActGlobalHelp: "?",
		ActGlobalTabTasks: "1", ActGlobalTabHera: "2", ActGlobalTabSettings: "3",
		ActGlobalRefresh: "ctrl+l", ActGlobalDestroy: "ctrl+d", ActGlobalFork: "ctrl+f",
		ActGlobalOpenRepo: "ctrl+o", ActGlobalOpenPR: "ctrl+p", ActGlobalPrune: "ctrl+r",
		ActGlobalPalette: "ctrl+k", ActGlobalJumpNeedsInput: "ctrl+g",
		ActGlobalRestoreRail: "ctrl+b", ActGlobalSwitcher: "ctrl+j",
		ActGlobalResident: `ctrl+\`, ActGlobalTabResident: "0", ActGlobalCoach: "ctrl+t",
	},
	CtxTaskList: {
		ActTaskNew: "n", ActTaskStatusAdv: "s", ActTaskStatusRev: "S",
		ActTaskArchive: "a", ActTaskPin: "P", ActTaskRename: "r", ActTaskCopy: "c",
		ActTaskExpandAll: "F", ActTaskFilter: "/", ActTaskHera: "H", ActTaskDown: "j", ActTaskUp: "k",
		ActTaskInbox:       "i",
		ActTaskArtifacts:   "v",
		ActTaskMoveAccount: ">",
	},
	CtxAgent: {
		ActAgentLinks: "ctrl+l", ActAgentSession: "ctrl+r",
		ActAgentArtifacts: "ctrl+t",
		ActAgentOpenPR:    "ctrl+p", ActAgentZoom: "ctrl+z", ActAgentCopy: "ctrl+y",
		ActAgentRerender: "ctrl+n",
		ActAgentPaneLeft: "cmd+left", ActAgentPaneRight: "cmd+right",
		ActAgentTaskPrev: "cmd+up", ActAgentTaskNext: "cmd+down",
		ActAgentScrollUp: "shift+up", ActAgentScrollDown: "shift+down",
		ActAgentScrollPgUp: "shift+pgup", ActAgentScrollPgDn: "shift+pgdn",
		ActAgentScrollEnd: "shift+end",
	},
	CtxFilePnl: {
		ActFileFilter: "/", ActFileDown: "j", ActFileUp: "k", ActFileFinder: "f",
		ActFileOpen: "o", ActFileEditor: "e", ActFileTerminal: "t",
	},
	CtxDiff: {
		ActDiffSplit: "s", ActDiffScrollDown: "j", ActDiffScrollUp: "k",
		ActDiffFinder: "f", ActDiffOpen: "o", ActDiffEditor: "e", ActDiffTerminal: "t",
	},
	CtxSettings: {
		ActSettingsDown: "j", ActSettingsUp: "k", ActSettingsDelete: "d",
		ActSettingsNew: "n", ActSettingsEdit: "e", ActSettingsQuickAdd: "i",
		ActSettingsApple: "a", ActSettingsToggle: "t", ActSettingsRun: "r",
		ActSettingsModel:      "m",
		ActSettingsCycleProbe: "p", ActSettingsCycleAccount: "A", ActSettingsMoveUp: "K", ActSettingsMoveDown: "J",
	},
	CtxHeraRail: {
		ActHeraDelete: "ctrl+d", ActHeraSpawn: "w", ActHeraRename: "r",
		ActHeraArchive: "a", ActHeraPin: "P", ActHeraStatAdv: "s", ActHeraStatRev: "S",
		ActHeraKanbanAdv: "m", ActHeraKanbanRev: "M",
		ActHeraAdopt: "J", ActHeraNewCoord: "n", ActHeraClear: "c",
		ActHeraCleanup: "C", ActHeraInbox: "i", ActHeraMoveAccount: ">",
	},
	CtxHeraBoard: {
		ActBoardDecide: "o", ActBoardToggle: "p", ActBoardReply: "r", ActBoardDismiss: "x", ActBoardStart: "s", ActBoardSendBack: "S",
		ActBoardDefer: "d", ActBoardShowDeferred: "D", ActBoardShowFinished: "F", ActBoardDown: "j", ActBoardUp: "k",
		ActBoardCopy: "c", ActBoardTabPrev: "left", ActBoardTabNext: "right",
		ActBoardPick1: "1", ActBoardPick2: "2", ActBoardPick3: "3", ActBoardPick4: "4", ActBoardPick5: "5",
		ActBoardPick6: "6", ActBoardPick7: "7", ActBoardPick8: "8", ActBoardPick9: "9",
	},
}

// actionLabels are the human-readable descriptions used in the help overlay.
var actionLabels = map[Action]string{
	ActGlobalQuit: "quit", ActGlobalHelp: "help", ActGlobalTabTasks: "switch to Tasks tab",
	ActGlobalTabHera: "switch to Projects tab", ActGlobalTabSettings: "switch to Settings tab",
	ActGlobalRefresh: "refresh screen", ActGlobalDestroy: "destroy task", ActGlobalFork: "fork task",
	ActGlobalOpenRepo: "open repo", ActGlobalOpenPR: "open PR", ActGlobalPrune: "prune completed",
	ActGlobalPalette: "command palette", ActGlobalJumpNeedsInput: "next needs-input (?) / unread coordinator board",
	ActGlobalRestoreRail: "jump back now, even with (?) still open",
	ActGlobalSwitcher:    "jump switcher (tasks + projects)",
	ActGlobalResident:    "toggle resident agent",
	ActGlobalTabResident: "switch to Resident tab",
	ActGlobalCoach:       "hide/show tutorial coach",

	ActTaskNew: "new task", ActTaskStatusAdv: "advance status", ActTaskStatusRev: "revert status",
	ActTaskArchive: "toggle archive", ActTaskPin: "toggle pin", ActTaskRename: "rename",
	ActTaskExpandAll: "toggle all Tasks projects open", ActTaskCopy: "copy name / prompt / ID / directory", ActTaskFilter: "filter", ActTaskHera: "show/hide hera-managed (workers+coords)",
	ActTaskDown: "navigate down", ActTaskUp: "navigate up", ActTaskInbox: "view message inbox (read-only)",
	ActTaskArtifacts: "view task artifacts", ActTaskMoveAccount: "move to another account (resumes there)",

	ActAgentLinks: "link picker", ActAgentSession: "switch Claude session",
	ActAgentArtifacts: "view task artifacts",
	ActAgentOpenPR:    "open PR", ActAgentZoom: "toggle single-pane (zoom)", ActAgentCopy: "copy staged text",
	ActAgentDecide:   "open task board in Decide",
	ActAgentRerender: "re-render (twice to force)",
	ActAgentPaneLeft: "focus pane left", ActAgentPaneRight: "focus pane right",
	ActAgentTaskPrev: "previous task", ActAgentTaskNext: "next task",
	ActAgentScrollUp: "scroll up", ActAgentScrollDown: "scroll down",
	ActAgentScrollPgUp: "scroll page up", ActAgentScrollPgDn: "scroll page down", ActAgentScrollEnd: "scroll to bottom",

	ActFileFilter: "filter changed files", ActFileDown: "navigate down", ActFileUp: "navigate up", ActFileFinder: "reveal in Finder",
	ActFileOpen: "open file", ActFileEditor: "open in editor", ActFileTerminal: "open terminal",

	ActDiffSplit: "toggle split/unified", ActDiffScrollDown: "scroll down", ActDiffScrollUp: "scroll up",
	ActDiffFinder: "reveal in Finder", ActDiffOpen: "open file", ActDiffEditor: "open in editor", ActDiffTerminal: "open terminal",

	ActSettingsDown: "navigate down", ActSettingsUp: "navigate up", ActSettingsDelete: "delete / set default",
	ActSettingsNew: "new", ActSettingsEdit: "edit", ActSettingsQuickAdd: "quick add projects",
	ActSettingsApple: "AppleEvents", ActSettingsToggle: "toggle schedule", ActSettingsRun: "run schedule now",
	ActSettingsModel:      "edit model",
	ActSettingsCycleProbe: "cycle probe kind (backend tier)", ActSettingsCycleAccount: "cycle tier account", ActSettingsMoveUp: "move tier up", ActSettingsMoveDown: "move tier down",

	ActHeraDelete: "nuke role/orchestrator (whole sub-team if nested)", ActHeraSpawn: "spawn worker under coordinator (new-task modal)",
	ActHeraRename: "rename role/orchestrator", ActHeraArchive: "hide worker in coord's archive (reversible)",
	ActHeraPin: "toggle pin", ActHeraStatAdv: "advance status", ActHeraStatRev: "revert status",
	ActHeraKanbanAdv: "advance kanban status (top-level coord)", ActHeraKanbanRev: "revert kanban status (top-level coord)",
	ActHeraAdopt: "adopt freelancer / reparent coordinator", ActHeraNewCoord: "new coordinator (new-task modal)",
	ActHeraClear:         "clear coord's archive (nuke hidden agents)",
	ActHeraCleanup:       "cleanup stuck-task backlog (all projects)",
	ActHeraInbox:         "view role's message inbox (read-only)",
	ActHeraMoveAccount:   "move to another account (resumes there)",
	ActBoardDecide:       "open Decide in browser (task or coordinator board)",
	ActBoardToggle:       "toggle plan / human board",
	ActBoardReply:        "compose reply / approve exact resident call",
	ActBoardDefer:        "defer / restore selected item",
	ActBoardShowDeferred: "show / hide deferred items",
	ActBoardShowFinished: "show / hide finished items on the current tab",
	ActBoardDismiss:      "clear (dismiss FYI · done action/todo · deny call)",
	ActBoardStart:        "start selected todo",
	ActBoardSendBack:     "send selected action or todo back with a reason",
	ActBoardDown:         "next board item",
	ActBoardUp:           "previous board item",
	ActBoardCopy:         "copy action command / step",
	ActBoardTabPrev:      "previous board kind tab",
	ActBoardTabNext:      "next board kind tab",
	ActBoardPick1:        "answer selected decision with option 1",
	ActBoardPick2:        "answer selected decision with option 2",
	ActBoardPick3:        "answer selected decision with option 3",
	ActBoardPick4:        "answer selected decision with option 4",
	ActBoardPick5:        "answer selected decision with option 5",
	ActBoardPick6:        "answer selected decision with option 6",
	ActBoardPick7:        "answer selected decision with option 7",
	ActBoardPick8:        "answer selected decision with option 8",
	ActBoardPick9:        "answer selected decision with option 9",
}

// HelpRow is one rendered help line: the key chord and its action label.
type HelpRow struct {
	Key   string
	Label string
}

// HelpRows returns the rebindable bindings for a context as ordered help rows
// (resolved key string + label), following contextOrder.
func (k *Keymap) HelpRows(ctx Context) []HelpRow {
	var rows []HelpRow
	for _, act := range contextOrder[ctx] {
		if b, ok := k.fwd[ctx][act]; ok {
			rows = append(rows, HelpRow{Key: b.String(), Label: actionLabels[act]})
		}
	}
	return rows
}

// ContextOrder returns the ordered action list for a context — the same
// order HelpRows and the generated `?` overlay use. An action absent from
// this list still resolves via Resolve but isn't surfaced in generated UI
// (help overlay, command palette).
func ContextOrder(ctx Context) []Action {
	return contextOrder[ctx]
}

// BindingFor returns the binding currently resolved for a context+action pair
// (defaults overlaid with config overrides) — the reverse of Resolve. Used by
// callers that need to go from action back to key: the command palette's
// key-chord display column, and synthesizing a key event to reuse a widget's
// own InputHandler dispatch for a context whose case bodies live outside this
// package (e.g. CtxTaskList/CtxSettings, implemented in their own widgets).
func (k *Keymap) BindingFor(ctx Context, act Action) (Binding, bool) {
	b, ok := k.fwd[ctx][act]
	return b, ok
}

// ActionLabel returns the human-readable description for an action, or the
// action id when no label is registered.
func (k *Keymap) ActionLabel(a Action) string {
	if s, ok := actionLabels[a]; ok {
		return s
	}
	return string(a)
}

// contextOrder is the per-context order actions appear in help (defaultSpecs
// maps are unordered). Only actions listed here are rendered; an action absent
// from this list still resolves but won't show in help.
var contextOrder = map[Context][]Action{
	CtxGlobal: {ActGlobalQuit, ActGlobalHelp, ActGlobalTabTasks, ActGlobalTabHera, ActGlobalTabSettings,
		ActGlobalRefresh, ActGlobalDestroy, ActGlobalFork, ActGlobalOpenRepo, ActGlobalOpenPR, ActGlobalPrune,
		ActGlobalPalette, ActGlobalSwitcher, ActGlobalJumpNeedsInput, ActGlobalRestoreRail,
		ActGlobalResident, ActGlobalTabResident, ActGlobalCoach},
	CtxTaskList: {ActTaskNew, ActTaskDown, ActTaskUp, ActTaskStatusAdv, ActTaskStatusRev, ActTaskArchive,
		ActTaskPin, ActTaskRename, ActTaskCopy, ActTaskExpandAll, ActTaskFilter, ActTaskHera, ActTaskInbox, ActTaskArtifacts, ActTaskMoveAccount},
	CtxAgent: {ActAgentLinks, ActAgentArtifacts, ActAgentSession, ActAgentOpenPR, ActAgentZoom, ActAgentCopy, ActAgentRerender,
		ActAgentPaneLeft, ActAgentPaneRight, ActAgentTaskPrev, ActAgentTaskNext,
		ActAgentScrollUp, ActAgentScrollDown, ActAgentScrollPgUp, ActAgentScrollPgDn, ActAgentScrollEnd},
	CtxFilePnl: {ActFileFilter, ActFileDown, ActFileUp, ActFileFinder, ActFileOpen, ActFileEditor, ActFileTerminal},
	CtxDiff: {ActDiffSplit, ActDiffScrollDown, ActDiffScrollUp,
		ActDiffFinder, ActDiffOpen, ActDiffEditor, ActDiffTerminal},
	CtxSettings: {ActSettingsDown, ActSettingsUp, ActSettingsNew, ActSettingsEdit, ActSettingsDelete,
		ActSettingsQuickAdd, ActSettingsApple, ActSettingsToggle, ActSettingsRun, ActSettingsModel,
		ActSettingsCycleProbe, ActSettingsCycleAccount, ActSettingsMoveUp, ActSettingsMoveDown},
	CtxHeraRail: {ActHeraSpawn, ActHeraNewCoord, ActHeraRename, ActHeraArchive, ActHeraPin,
		ActHeraStatAdv, ActHeraStatRev, ActHeraKanbanAdv, ActHeraKanbanRev, ActHeraAdopt, ActHeraClear,
		ActHeraCleanup, ActHeraInbox, ActHeraMoveAccount, ActHeraDelete},
	CtxHeraBoard: append([]Action{ActBoardDecide, ActBoardToggle, ActBoardReply, ActBoardDismiss, ActBoardSendBack, ActBoardStart, ActBoardDefer, ActBoardShowDeferred, ActBoardShowFinished, ActBoardCopy, ActBoardTabPrev, ActBoardTabNext, ActBoardDown, ActBoardUp}, boardOptionActions[:]...),
}

// ResidentAccess classifies a Projects-rail action for the resident tab.
type ResidentAccess int

const (
	// ResidentInert: the key does nothing on the resident tab and is absent
	// from its help overlay and palette (creation and structure changes).
	ResidentInert ResidentAccess = iota
	// ResidentAnywhere: works on any resident-tab row.
	ResidentAnywhere
	// ResidentWorkerOnly: works on worker rows and is inert on the resident's
	// own row (the standing coordinator is protected from the rail).
	ResidentWorkerOnly
	// ResidentOwnRowOnly: works only on the resident's own row (the account
	// picker moves the standing resident through the daemon) and is inert on
	// worker rows.
	ResidentOwnRowOnly
)

// residentRailPolicy is the resident tab's key allowlist, as data. Every
// CtxHeraRail action MUST appear (TestResidentRailPolicyClassifiesEveryRailAction),
// so a new rail action is a deliberate resident decision, never an accidental
// allow. Navigation and Enter are structural and live outside the keymap.
var residentRailPolicy = map[Action]ResidentAccess{
	ActHeraDelete:      ResidentWorkerOnly,
	ActHeraRename:      ResidentWorkerOnly,
	ActHeraArchive:     ResidentWorkerOnly,
	ActHeraStatAdv:     ResidentWorkerOnly,
	ActHeraStatRev:     ResidentWorkerOnly,
	ActHeraInbox:       ResidentAnywhere,
	ActHeraSpawn:       ResidentInert,
	ActHeraNewCoord:    ResidentInert,
	ActHeraPin:         ResidentInert,
	ActHeraKanbanAdv:   ResidentInert,
	ActHeraKanbanRev:   ResidentInert,
	ActHeraAdopt:       ResidentInert,
	ActHeraClear:       ResidentInert,
	ActHeraCleanup:     ResidentInert,
	ActHeraMoveAccount: ResidentOwnRowOnly,
}

// ResidentRailAccess reports how the resident tab treats a rail action;
// unknown actions are inert.
func ResidentRailAccess(act Action) ResidentAccess { return residentRailPolicy[act] }

// ResidentRailActions lists the allowed rail actions in help order.
func ResidentRailActions() []Action {
	var out []Action
	for _, act := range contextOrder[CtxHeraRail] {
		if residentRailPolicy[act] != ResidentInert {
			out = append(out, act)
		}
	}
	return out
}

// ResidentHelpRows renders the resident tab's allowed rail actions with their
// live (possibly rebound) keys; the help overlay is generated from it.
func (k *Keymap) ResidentHelpRows() []HelpRow {
	var rows []HelpRow
	for _, act := range ResidentRailActions() {
		if b, ok := k.fwd[CtxHeraRail][act]; ok {
			rows = append(rows, HelpRow{Key: b.String(), Label: actionLabels[act]})
		}
	}
	return rows
}
