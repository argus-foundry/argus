import AppKit
import ArgusKit
import SwiftUI

/// One user-invokable command. The menu bar and the command palette are both generated
/// from ``AppState/actions``, so neither can list something the other lacks.
struct AppAction: Identifiable {
    enum Group: String, CaseIterable {
        case task = "Task"
        case go = "Go"
        case team = "Team"
        case view = "View"
        case window = "Window"
        case app = "Argus"
    }

    let id: String
    let title: String
    let symbol: String
    let group: Group
    var shortcut: KeyboardShortcut?
    var isEnabled = true
    var startsSection = false
    let run: @MainActor () -> Void

    /// Menu-bar glyphs for the palette's trailing hint, e.g. "⇧⌘P".
    var shortcutLabel: String? {
        guard let shortcut else { return nil }
        var text = ""
        if shortcut.modifiers.contains(.control) { text += "\u{2303}" }
        if shortcut.modifiers.contains(.option) { text += "\u{2325}" }
        if shortcut.modifiers.contains(.shift) { text += "\u{21E7}" }
        if shortcut.modifiers.contains(.command) { text += "\u{2318}" }
        switch shortcut.key {
        case .delete: text += "\u{232B}"
        case .upArrow: text += "\u{2191}"
        case .downArrow: text += "\u{2193}"
        case .return: text += "\u{21A9}"
        default: text += String(shortcut.key.character).uppercased()
        }
        return text
    }
}

extension AppState {
    /// Every command, in menu order, with enablement resolved against the current selection.
    var actions: [AppAction] {
        let task = selectedTask
        let has = task != nil
        func onTask(_ body: @escaping @MainActor (ArgusTask) -> Void) -> @MainActor () -> Void {
            { [weak self] in
                guard let task = self?.selectedTask else { return }
                body(task)
            }
        }
        func async(_ body: @escaping @MainActor (ArgusTask) async -> Void) -> @MainActor () -> Void {
            onTask { task in _Concurrency.Task { await body(task) } }
        }
        func key(_ char: Character, _ modifiers: EventModifiers = .command) -> KeyboardShortcut {
            KeyboardShortcut(KeyEquivalent(char), modifiers: modifiers)
        }

        var list: [AppAction] = [
            AppAction(id: "task.new", title: "New Task\u{2026}", symbol: "plus", group: .task,
                      shortcut: key("n")) { [weak self] in self?.isPresentingNewTask = true },
            AppAction(id: "task.stop", title: "Stop Session", symbol: "stop.fill", group: .task,
                      shortcut: key("."), isEnabled: task?.live == true, startsSection: true,
                      run: onTask { [weak self] in self?.pendingConfirmation = .stop($0) }),
            AppAction(id: "task.resume", title: "Resume Session", symbol: "play.fill", group: .task,
                      shortcut: key("r", [.command, .shift]), isEnabled: has && task?.live == false,
                      run: async { [weak self] in await self?.resume($0) }),
            AppAction(id: "task.restart", title: "Restart Session", symbol: "arrow.clockwise", group: .task,
                      isEnabled: has && !(task?.attention == .working),
                      run: async { [weak self] in await self?.restart($0) }),
            AppAction(id: "task.session", title: "Switch Claude Session\u{2026}", symbol: "clock.arrow.circlepath",
                      group: .task,
                      isEnabled: task.map { AppState.isLikelyClaudeBacked($0, backends: backendInfos) } ?? false,
                      run: async { [weak self] in await self?.openClaudeSessionPicker(for: $0) }),
            AppAction(id: "task.rename", title: "Rename\u{2026}", symbol: "pencil", group: .task,
                      shortcut: key("r"), isEnabled: has, startsSection: true,
                      run: onTask { [weak self] in self?.renamingTask = $0 }),
            AppAction(id: "task.fork", title: "Fork", symbol: "arrow.triangle.branch", group: .task,
                      shortcut: key("b", [.command, .shift]), isEnabled: has,
                      run: async { [weak self] in await self?.fork($0) }),
            AppAction(id: "task.pin", title: task?.pinned == true ? "Unpin" : "Pin", symbol: "pin", group: .task,
                      shortcut: key("p", [.command, .shift]), isEnabled: has,
                      run: async { [weak self] in await self?.setPinned($0, pinned: !$0.pinned) }),
            AppAction(id: "task.archive", title: task?.archived == true ? "Unarchive" : "Archive",
                      symbol: "archivebox", group: .task,
                      shortcut: key("a", [.command, .shift]), isEnabled: has,
                      run: async { [weak self] task in
                          if task.archived { await self?.unarchive(task) } else { await self?.archive(task) }
                      }),
            AppAction(id: "task.advance", title: "Advance Status", symbol: "arrow.right.circle", group: .task,
                      isEnabled: task.map { $0.taskStatus.advanced() != $0.taskStatus } ?? false, startsSection: true,
                      run: async { [weak self] in await self?.setStatus($0, to: $0.taskStatus.advanced()) }),
            AppAction(id: "task.revert", title: "Revert Status", symbol: "arrow.left.circle", group: .task,
                      isEnabled: task.map { $0.taskStatus.reverted() != $0.taskStatus } ?? false,
                      run: async { [weak self] in await self?.setStatus($0, to: $0.taskStatus.reverted()) }),
            AppAction(id: "task.pr", title: "Open Pull Request", symbol: "arrow.triangle.pull", group: .task,
                      shortcut: key("u", [.command, .shift]), isEnabled: has, startsSection: true,
                      run: async { [weak self] in await self?.openPR(for: $0) }),
            AppAction(id: "task.repo", title: "Open Worktree in Finder", symbol: "folder", group: .task,
                      shortcut: key("e", [.command, .shift]), isEnabled: task?.worktreePath?.isEmpty == false,
                      run: onTask { [weak self] in self?.openRepo($0) }),
            AppAction(id: "task.copyBranch", title: "Copy Branch Name", symbol: "doc.on.doc", group: .task,
                      isEnabled: task?.branch?.isEmpty == false,
                      run: onTask { AppState.copyToPasteboard($0.branch ?? "") }),
            AppAction(id: "task.copyPath", title: "Copy Worktree Path", symbol: "doc.on.doc", group: .task,
                      isEnabled: task?.worktreePath?.isEmpty == false,
                      run: onTask { AppState.copyToPasteboard($0.worktreePath ?? "") }),
            AppAction(id: "task.delete", title: "Delete\u{2026}", symbol: "trash", group: .task,
                      shortcut: KeyboardShortcut(.delete, modifiers: .command), isEnabled: has, startsSection: true,
                      run: onTask { [weak self] in self?.pendingConfirmation = .delete($0) }),

            AppAction(id: "go.jump", title: "Jump to Task\u{2026}", symbol: "arrow.right.circle", group: .go,
                      shortcut: key("j")) { [weak self] in self?.palette = .jump },
            AppAction(id: "go.palette", title: "Command Palette\u{2026}", symbol: "command", group: .go,
                      shortcut: key("k")) { [weak self] in self?.palette = .commands },
            AppAction(id: "go.needsInput", title: "Next Task That Needs You", symbol: "questionmark.circle", group: .go,
                      shortcut: key("j", [.command, .shift]), isEnabled: !needsInputTaskIDs.isEmpty,
                      startsSection: true) { [weak self] in self?.jumpToNextNeedsInput() },
            AppAction(id: "go.nextDecision", title: "Next Decision", symbol: "checkmark.seal", group: .go,
                      shortcut: key("d", [.command, .shift]), isEnabled: pendingDecisionCount > 0) { [weak self] in
                          self?.nextDecision()
                      },
            AppAction(id: "go.decide", title: "Decide\u{2026}", symbol: "checklist",
                      group: .go) { [weak self] in self?.openDecide() },
            AppAction(id: "go.previous", title: "Previous Task", symbol: "chevron.up", group: .go,
                      shortcut: KeyboardShortcut(.upArrow, modifiers: [.command, .option])) { [weak self] in
                          self?.selectPreviousTask()
                      },
            AppAction(id: "go.next", title: "Next Task", symbol: "chevron.down", group: .go,
                      shortcut: KeyboardShortcut(.downArrow, modifiers: [.command, .option])) { [weak self] in
                          self?.selectNextTask()
                      },
            AppAction(id: "go.filter", title: "Filter Tasks", symbol: "magnifyingglass", group: .go,
                      shortcut: key("f"), startsSection: true) { [weak self] in self?.focusFilter() },
            AppAction(id: "go.terminal", title: "Focus Terminal", symbol: "terminal", group: .go,
                      shortcut: key("t"), isEnabled: has) { [weak self] in self?.focusTerminal() },
            AppAction(id: "go.tasks", title: "Show Tasks", symbol: "list.bullet", group: .go,
                      shortcut: key("1", [.command, .control]), startsSection: true) { [weak self] in
                          self?.sidebarMode = .tasks
                      },
            AppAction(id: "go.teams", title: "Show Teams", symbol: "point.3.connected.trianglepath.dotted", group: .go,
                      shortcut: key("2", [.command, .control])) { [weak self] in self?.sidebarMode = .hera },
        ]

        let inTeams = sidebarMode == .hera
        let role = inTeams ? selectedHeraRole : nil
        let orch = inTeams ? activeHeraOrchestrator : nil
        list += [
            AppAction(id: "team.pin", title: orch?.pinned == true ? "Unpin Team" : "Pin Team", symbol: "pin",
                      group: .team, isEnabled: orch != nil) { [weak self] in
                guard let self, let orch = self.activeHeraOrchestrator else { return }
                _Concurrency.Task { await self.setHeraPinned(orch, pinned: !orch.pinned) }
            },
            AppAction(id: "team.archive", title: orch?.archived == true ? "Unhide Team" : "Hide Team",
                      symbol: "archivebox", group: .team, isEnabled: orch != nil) { [weak self] in
                guard let self, let orch = self.activeHeraOrchestrator else { return }
                if orch.archived {
                    _Concurrency.Task { await self.setHeraArchived(orch, archived: false) }
                } else {
                    self.pendingConfirmation = .archiveOrchestrator(orch)
                }
            },
            AppAction(id: "team.rename", title: "Rename Team\u{2026}", symbol: "pencil", group: .team,
                      isEnabled: orch != nil) { [weak self] in
                guard let orch = self?.activeHeraOrchestrator else { return }
                self?.renamingHera = HeraRenameTarget(target: .orchestrator(orch.id), currentName: orch.name)
            },
            AppAction(id: "team.role.archive", title: role?.archived == true ? "Unhide Role" : "Hide Role",
                      symbol: "eye.slash", group: .team, isEnabled: role?.kind == "worker",
                      startsSection: true) { [weak self] in
                guard let self, let role = self.selectedHeraRole else { return }
                if role.archived {
                    _Concurrency.Task { await self.setHeraArchived(role, archived: false) }
                } else {
                    self.pendingConfirmation = .hideRole(role)
                }
            },
            AppAction(id: "team.role.rename", title: "Rename Role\u{2026}", symbol: "pencil", group: .team,
                      isEnabled: role != nil) { [weak self] in
                guard let role = self?.selectedHeraRole else { return }
                self?.renamingHera = HeraRenameTarget(target: .role(role.roleID), currentName: role.name)
            },
            AppAction(id: "team.role.showInTasks", title: "Show Role in Tasks", symbol: "list.bullet",
                      group: .team, isEnabled: role.flatMap { boundTaskID(of: $0) } != nil) { [weak self] in
                guard let self, let role = self.selectedHeraRole, let id = self.boundTaskID(of: role) else { return }
                self.selectTask(id)
            },
            AppAction(id: "team.role.nuke", title: "Nuke Role\u{2026}", symbol: "flame", group: .team,
                      isEnabled: role != nil) { [weak self] in
                guard let self, let role = self.selectedHeraRole else { return }
                self.pendingConfirmation = .nukeRole(role)
            },
            AppAction(id: "team.nuke", title: "Nuke Team\u{2026}", symbol: "flame", group: .team,
                      isEnabled: orch != nil) { [weak self] in
                guard let self, let orch = self.activeHeraOrchestrator else { return }
                _Concurrency.Task { await self.requestNuke(orch) }
            },
            AppAction(id: "team.showHidden", title: showHiddenHera ? "Stop Showing Hidden Teams" : "Show Hidden Teams",
                      symbol: showHiddenHera ? "eye.slash" : "eye", group: .team, startsSection: true) { [weak self] in
                self?.showHiddenHera.toggle()
            },
        ]
        for (index, status) in HeraTreeBuilder.canonicalKanbanOrder.enumerated() {
            let movable = orch.map { HeraTreeBuilder.acceptsKanbanMove($0) && $0.kanbanStatus != status } ?? false
            list.append(AppAction(id: "team.kanban.\(status)", title: "Move Team to \(status.capitalized)",
                                  symbol: "rectangle.split.3x1", group: .team, isEnabled: movable,
                                  startsSection: index == 0) { [weak self] in
                guard let self, let orch = self.activeHeraOrchestrator else { return }
                _Concurrency.Task { await self.setHeraKanban(orch, status: status) }
            })
        }
        for (index, status) in HeraTreeBuilder.roleStatusOrder.enumerated() {
            list.append(AppAction(id: "team.role.status.\(status)", title: "Set Role Status to \(status.capitalized)",
                                  symbol: "circle.dashed", group: .team,
                                  isEnabled: role.map { $0.status != status } ?? false,
                                  startsSection: index == 0) { [weak self] in
                guard let self, let role = self.selectedHeraRole else { return }
                _Concurrency.Task { await self.setHeraRoleStatus(role, status: status) }
            })
        }

        for (index, tab) in DetailTab.allCases.enumerated() {
            list.append(AppAction(id: "view.tab.\(index)", title: tab.title, symbol: tab.symbol, group: .view,
                                  shortcut: key(Character("\(index + 1)")), isEnabled: has) { [weak self] in
                self?.showTab(tab)
            })
        }
        list += [
            AppAction(id: "view.split", title: isSplit ? "Close Split View" : "Split Terminal and Tab",
                      symbol: "rectangle.split.2x1", group: .view, shortcut: key("\\"),
                      startsSection: true) { [weak self] in self?.toggleSplit() },
            AppAction(id: "view.bigger", title: "Bigger Terminal Text", symbol: "plus.magnifyingglass", group: .view,
                      shortcut: key("="), startsSection: true) { [weak self] in self?.adjustTerminalFont(by: 1) },
            AppAction(id: "view.smaller", title: "Smaller Terminal Text", symbol: "minus.magnifyingglass", group: .view,
                      shortcut: key("-")) { [weak self] in self?.adjustTerminalFont(by: -1) },
            AppAction(id: "view.resetFont", title: "Default Terminal Text Size", symbol: "textformat.size", group: .view,
                      shortcut: key("0")) { [weak self] in self?.adjustTerminalFont(by: 0) },

            AppAction(id: "app.schedules", title: "Schedules", symbol: "clock", group: .window,
                      shortcut: key("s", [.command, .shift])) { [weak self] in self?.openWindowHandler?("schedules") },

            AppAction(id: "app.stopAll", title: "Stop All Sessions\u{2026}", symbol: "stop.circle", group: .app) { [weak self] in
                self?.pendingConfirmation = .stopAll
            },
            AppAction(id: "app.prune", title: "Prune Completed Tasks\u{2026}", symbol: "trash.slash", group: .app) { [weak self] in
                self?.pendingConfirmation = .pruneCompleted
            },
            AppAction(id: "app.cleanup", title: "Clean Up Merged Work\u{2026}", symbol: "sparkles", group: .app) { [weak self] in
                self?.openCleanup()
            },
            AppAction(id: "app.reconnect", title: "Reconnect to Daemon", symbol: "arrow.triangle.2.circlepath",
                      group: .app) { [weak self] in self?.connect() },
            AppAction(id: "app.shortcuts", title: "Keyboard Shortcuts", symbol: "keyboard", group: .app,
                      shortcut: key("/", [.command, .shift])) { [weak self] in self?.isPresentingShortcutsHelp = true },
        ]
        return list
    }

    func focusTerminal() {
        guard let id = selectedTaskID else { return }
        if !isSplit { activeDetailTab = .terminal }
        terminalController(for: id)?.focus()
    }

    /// The task a role is bound to, when that task is in the local snapshot.
    func boundTaskID(of role: HeraRole) -> String? {
        guard role.live, !role.taskID.isEmpty, tasks.contains(where: { $0.id == role.taskID }) else { return nil }
        return role.taskID
    }

    static func copyToPasteboard(_ string: String) {
        let pasteboard = NSPasteboard.general
        pasteboard.clearContents()
        pasteboard.setString(string, forType: .string)
    }
}

/// The menu bar, generated from ``AppState/actions``.
struct AppCommands: Commands {
    let app: AppState

    var body: some Commands {
        CommandGroup(replacing: .newItem) {
            items(.task, only: ["task.new"])
        }
        CommandMenu("Task") {
            items(.task, excluding: ["task.new"])
        }
        CommandMenu("Go") {
            items(.go)
        }
        CommandMenu("Team") {
            items(.team)
        }
        CommandGroup(after: .toolbar) {
            items(.view)
            Divider()
        }
        CommandGroup(after: .windowArrangement) {
            items(.window)
        }
        CommandGroup(after: .appSettings) {
            items(.app)
        }
    }

    @ViewBuilder
    private func items(_ group: AppAction.Group, only: Set<String>? = nil,
                       excluding: Set<String> = []) -> some View {
        let actions = app.actions.filter {
            $0.group == group && (only?.contains($0.id) ?? true) && !excluding.contains($0.id)
        }
        ForEach(actions) { action in
            if action.startsSection { Divider() }
            Button(action.title) { action.run() }
                .keyboardShortcut(action.shortcut)
                .disabled(!action.isEnabled)
        }
    }
}
