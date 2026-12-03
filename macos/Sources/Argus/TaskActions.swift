import ArgusKit
import SwiftUI

/// A task's context menu: the lifecycle and navigation actions that apply to that one task.
/// Keyboard shortcuts live on the menu bar (``AppCommands``), never here.
struct TaskActionMenuItems: View {
    let task: ArgusTask
    @Environment(AppState.self) private var app

    var body: some View {
        Group {
            Button("Stop Session") { app.pendingConfirmation = .stop(task) }
                .disabled(!task.live)
            Button("Resume Session") { _Concurrency.Task { await app.resume(task) } }
                .disabled(task.live)
            Button("Restart Session") { _Concurrency.Task { await app.restart(task) } }
                .disabled(task.attention == .working)
            if AppState.isLikelyClaudeBacked(task, backends: app.backendInfos) {
                Button("Switch Claude Session\u{2026}") {
                    _Concurrency.Task { await app.openClaudeSessionPicker(for: task) }
                }
            }

            Divider()

            Button("Rename\u{2026}") { app.renamingTask = task }
            Button("Fork") { _Concurrency.Task { await app.fork(task) } }
            Button(task.pinned ? "Unpin" : "Pin") {
                _Concurrency.Task { await app.setPinned(task, pinned: !task.pinned) }
            }
            Button(task.archived ? "Unarchive" : "Archive") {
                _Concurrency.Task {
                    if task.archived { await app.unarchive(task) } else { await app.archive(task) }
                }
            }
            Menu("Status") {
                Button("Advance to \(Self.label(task.taskStatus.advanced()))") {
                    _Concurrency.Task { await app.setStatus(task, to: task.taskStatus.advanced()) }
                }
                .disabled(task.taskStatus.advanced() == task.taskStatus)
                Button("Revert to \(Self.label(task.taskStatus.reverted()))") {
                    _Concurrency.Task { await app.setStatus(task, to: task.taskStatus.reverted()) }
                }
                .disabled(task.taskStatus.reverted() == task.taskStatus)
            }

            Divider()

            Button("Open Pull Request") { _Concurrency.Task { await app.openPR(for: task) } }
            Button("Open Worktree in Finder") { app.openRepo(task) }
                .disabled(task.worktreePath?.isEmpty != false)
            Button("Copy Branch Name") { AppState.copyToPasteboard(task.branch ?? "") }
                .disabled(task.branch?.isEmpty != false)
            Button("Copy Worktree Path") { AppState.copyToPasteboard(task.worktreePath ?? "") }
                .disabled(task.worktreePath?.isEmpty != false)

            Divider()

            Button("Delete\u{2026}", role: .destructive) { app.pendingConfirmation = .delete(task) }
        }
    }

    private static func label(_ status: TaskStatus) -> String {
        switch status {
        case .pending: return "Pending"
        case .inProgress: return "In Progress"
        case .inReview: return "In Review"
        case .complete: return "Complete"
        case .other(let raw): return raw
        }
    }
}

// MARK: - Confirmation dialog

extension View {
    /// Attaches the single, app-wide confirmation dialog for pending
    /// destructive/interrupting task actions (Stop, Delete).
    /// ``AppState/pendingConfirmation`` is the single source of truth for
    /// what's showing — mount this once, high in the hierarchy
    /// (``ContentView``), rather than once per menu.
    func taskConfirmationDialog(app: AppState, active: Bool = true) -> some View {
        modifier(TaskConfirmationDialogModifier(app: app, active: active))
    }
}

private struct TaskConfirmationDialogModifier: ViewModifier {
    let app: AppState
    /// False while a sheet above this view mounts its own copy of the dialog.
    let active: Bool

    func body(content: Content) -> some View {
        content.confirmationDialog(
            title,
            isPresented: isPresented,
            titleVisibility: .visible
        ) {
            buttons
        } message: {
            Text(message)
        }
    }

    private var isPresented: Binding<Bool> {
        Binding(
            get: { active && app.pendingConfirmation != nil },
            set: { if !$0 { app.pendingConfirmation = nil } }
        )
    }

    private var title: String {
        switch app.pendingConfirmation {
        case .stop(let task): return "Stop \u{201C}\(task.name)\u{201D}?"
        case .delete(let task): return "Delete \u{201C}\(task.name)\u{201D}?"
        case .pruneCompleted: return "Prune completed tasks?"
        case .stopAll: return "Stop every running session?"
        case .discard(_, let path): return "Discard changes to \(path)?"
        case .nukeOrchestrator(let orch, _): return "Nuke \u{201C}\(orch.name)\u{201D}?"
        case .nukeRole(let role): return "Nuke role \u{201C}\(role.name)\u{201D}?"
        case .archiveOrchestrator(let orch): return "Archive \u{201C}\(orch.name)\u{201D}?"
        case .hideRole(let role): return "Hide \u{201C}\(role.name)\u{201D}?"
        case .dismissBoardItem(_, let item): return "Dismiss \u{201C}\(item.subject)\u{201D}?"
        case .cleanSafeCandidates(let count):
            return "Clean up \(count) merged task\(count == 1 ? "" : "s")?"
        case .deleteProject(let name): return "Delete project \u{201C}\(name)\u{201D}?"
        case .deleteBackend(let name): return "Delete backend \u{201C}\(name)\u{201D}?"
        case .deleteAccount(let name): return "Delete account \u{201C}\(name)\u{201D}?"
        case nil: return ""
        }
    }

    private var message: String {
        switch app.pendingConfirmation {
        case .stop:
            return "The agent session will be stopped and the task moved to In Review."
        case .delete:
            return "This permanently removes the task, its worktree, and its git branch " +
                "(including the remote branch, if any). This cannot be undone."
        case .pruneCompleted:
            return "This permanently removes every completed task along with its worktree and " +
                "git branch, and sweeps orphaned worktree directories. This cannot be undone."
        case .stopAll:
            return "Every agent session the daemon is running will be stopped. Tasks keep their " +
                "worktrees and can be resumed."
        case .discard:
            return "The file is restored to its committed state; an untracked file is deleted. " +
                "This cannot be undone."
        case .nukeOrchestrator(_, let counts):
            return "This removes \(counts.orchestrators) team\(counts.orchestrators == 1 ? "" : "s"), stops " +
                "\(counts.agents) agent\(counts.agents == 1 ? "" : "s") and deletes \(counts.worktrees) " +
                "worktree\(counts.worktrees == 1 ? "" : "s"). \(counts.preserved) preserved. This cannot be undone."
        case .nukeRole:
            return "The role's agent is stopped and its worktree and branch are removed. This cannot be undone."
        case .archiveOrchestrator:
            return "The team moves out of the Teams list. Show Hidden Teams brings it back."
        case .hideRole:
            return "The role's live session is stopped; its worktree is kept. Unhide restores the row but does not restart the session."
        case .dismissBoardItem(_, let item):
            return item.kind == "decision"
                ? "The decision is closed without an answer. This cannot be undone."
                : "The item is closed and leaves the board. This cannot be undone."
        case .cleanSafeCandidates(let count):
            return "This permanently deletes \(count) task\(count == 1 ? "" : "s") that were verified as merged, " +
                "along with their worktrees and git branches (including remote branches). Tasks with a live " +
                "team role are skipped. This cannot be undone."
        case .deleteProject:
            return "The project is removed from Argus. Its tasks, worktrees and repository are left alone."
        case .deleteBackend:
            return "Tasks and projects that name this backend can no longer start a session until they are " +
                "pointed at another backend."
        case .deleteAccount:
            return "The account is removed from Argus. Its config directories on disk are left alone. " +
                "The daemon refuses while tasks, projects or defaults still use it."
        case nil:
            return ""
        }
    }

    @ViewBuilder
    private var buttons: some View {
        switch app.pendingConfirmation {
        case .stop(let task):
            Button("Stop", role: .destructive) {
                _Concurrency.Task { await app.stop(task) }
            }
            Button("Cancel", role: .cancel) {}
        case .delete(let task):
            Button("Delete", role: .destructive) {
                _Concurrency.Task { await app.delete(task) }
            }
            Button("Cancel", role: .cancel) {}
        case .pruneCompleted:
            Button("Prune", role: .destructive) {
                _Concurrency.Task { await app.pruneCompleted() }
            }
            Button("Cancel", role: .cancel) {}
        case .stopAll:
            Button("Stop All", role: .destructive) {
                _Concurrency.Task { await app.stopAllSessions() }
            }
            Button("Cancel", role: .cancel) {}
        case .discard(let task, let path):
            Button("Discard", role: .destructive) {
                _Concurrency.Task { await app.discardFile(task, path: path) }
            }
            Button("Cancel", role: .cancel) {}
        case .nukeOrchestrator(let orch, _):
            Button("Nuke", role: .destructive) {
                _Concurrency.Task { await app.nuke(orch) }
            }
            Button("Cancel", role: .cancel) {}
        case .archiveOrchestrator(let orch):
            Button("Archive", role: .destructive) {
                _Concurrency.Task { await app.setHeraArchived(orch, archived: true) }
            }
            Button("Cancel", role: .cancel) {}
        case .hideRole(let role):
            Button("Hide", role: .destructive) {
                _Concurrency.Task { await app.setHeraArchived(role, archived: true) }
            }
            Button("Cancel", role: .cancel) {}
        case .nukeRole(let role):
            Button("Nuke", role: .destructive) {
                _Concurrency.Task { await app.nuke(role) }
            }
            Button("Cancel", role: .cancel) {}
        case .dismissBoardItem(let roleID, let item):
            Button("Dismiss", role: .destructive) {
                _Concurrency.Task { await app.dismissBoardItem(roleID: roleID, item) }
            }
            Button("Cancel", role: .cancel) {}
        case .cleanSafeCandidates(let count):
            Button("Clean \(count) Task\(count == 1 ? "" : "s")", role: .destructive) {
                _Concurrency.Task { await app.cleanSafeCandidates() }
            }
            Button("Cancel", role: .cancel) {}
        case .deleteProject(let name):
            Button("Delete Project", role: .destructive) {
                _Concurrency.Task { await app.deleteProject(name) }
            }
            Button("Cancel", role: .cancel) {}
        case .deleteBackend(let name):
            Button("Delete Backend", role: .destructive) {
                _Concurrency.Task { await app.deleteBackend(name) }
            }
            Button("Cancel", role: .cancel) {}
        case .deleteAccount(let name):
            Button("Delete Account", role: .destructive) {
                _Concurrency.Task { await app.deleteAccount(name) }
            }
            Button("Cancel", role: .cancel) {}
        case nil:
            EmptyView()
        }
    }
}

// MARK: - Action error toast

/// A transient, dismissible error toast for a failed task action (stop,
/// restart, resume, archive, rename, fork, delete). Visually mirrors
/// ``ConnectionBanner`` but is action-scoped and self-dismissing rather than
/// tied to the daemon connection state.
struct ActionErrorBanner: View {
    @Environment(AppState.self) private var app

    var body: some View {
        if let message = app.actionError {
            HStack(spacing: 10) {
                Image(systemName: "exclamationmark.triangle.fill")
                    .foregroundStyle(.red)
                Text(message)
                    .lineLimit(2)
                    .font(.callout)
                Spacer(minLength: 8)
                Button {
                    app.dismissActionError()
                } label: {
                    Image(systemName: "xmark.circle.fill")
                        .foregroundStyle(.secondary)
                }
                .buttonStyle(.plain)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 8))
            .overlay(
                RoundedRectangle(cornerRadius: 8)
                    .strokeBorder(.red.opacity(0.4))
            )
            .shadow(radius: 2, y: 1)
            .transition(.move(edge: .top).combined(with: .opacity))
        }
    }
}
