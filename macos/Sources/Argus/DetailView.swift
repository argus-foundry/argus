import ArgusKit
import SwiftUI

/// The detail pane: the selected task's header, tabs and content, or an overview when
/// nothing is selected.
struct DetailView: View {
    @Environment(AppState.self) private var app

    var body: some View {
        if let task = app.selectedTask {
            TaskDetail(task: task)
        } else {
            WorkspaceOverview()
        }
    }
}

struct TaskDetail: View {
    let task: ArgusTask
    @Environment(AppState.self) private var app

    var body: some View {
        VStack(spacing: 0) {
            TaskHeader(task: task)
            Divider()
            content
        }
        .navigationTitle(task.name)
        .navigationSubtitle(task.project)
    }

    @ViewBuilder
    private var content: some View {
        if app.isSplit {
            HSplitView {
                TerminalTab(task: task)
                    .frame(minWidth: 320, maxWidth: .infinity, maxHeight: .infinity)
                pane(app.splitTab == .terminal ? .diff : app.splitTab)
                    .frame(minWidth: 280, idealWidth: 420, maxWidth: .infinity, maxHeight: .infinity)
            }
        } else {
            pane(app.activeDetailTab)
        }
    }

    @ViewBuilder
    private func pane(_ tab: AppState.DetailTab) -> some View {
        switch tab {
        case .terminal: TerminalTab(task: task)
        case .diff: DiffTab(task: task)
        case .files: FilesTab(task: task)
        case .info: InfoTab(task: task)
        case .messages: MessagesTab(task: task)
        }
    }
}

/// Title, live state, the actions that make sense right now, and the tab strip.
private struct TaskHeader: View {
    let task: ArgusTask
    @Environment(AppState.self) private var app

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                TaskStatusIcon(task: task)
                Text(task.name)
                    .font(.title3.weight(.semibold))
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .textSelection(.enabled)
                StatePill(task: task)
                Spacer(minLength: 12)
                primaryActions
                Menu {
                    TaskActionMenuItems(task: task)
                } label: {
                    Image(systemName: "ellipsis.circle")
                }
                .menuStyle(.borderlessButton)
                .menuIndicator(.hidden)
                .fixedSize()
                .help("Task actions")
            }
            HStack(spacing: 8) {
                tabStrip
                    .fixedSize()
                Spacer(minLength: 12)
                DetailHeaderChips(task: task)
                    .frame(maxWidth: 420, alignment: .trailing)
                    .layoutPriority(-1)
            }
        }
        .padding(.horizontal, 14)
        .padding(.top, 8)
        .padding(.bottom, 7)
        .background(.bar)
    }

    @ViewBuilder
    private var primaryActions: some View {
        if task.live {
            Button {
                app.pendingConfirmation = .stop(task)
            } label: {
                Label("Stop", systemImage: "stop.fill")
            }
            .help("Stop the agent session")
        } else if !task.archived {
            Button {
                _Concurrency.Task { await app.resume(task) }
            } label: {
                Label("Resume", systemImage: "play.fill")
            }
            .buttonStyle(.borderedProminent)
            .help("Resume the agent session where it left off")
        }
        if task.attention == .review || task.attention == .done {
            Button {
                _Concurrency.Task {
                    if task.archived { await app.unarchive(task) } else { await app.archive(task) }
                }
            } label: {
                Label(task.archived ? "Unarchive" : "Archive", systemImage: "archivebox")
            }
            .help(task.archived ? "Restore to the task list" : "Archive this task")
        }
    }

    private var tabStrip: some View {
        HStack(spacing: 2) {
            ForEach(AppState.DetailTab.allCases, id: \.self) { tab in
                TabButton(tab: tab, isActive: isActive(tab)) { app.showTab(tab) }
            }
            Divider().frame(height: 14).padding(.horizontal, 4)
            Button {
                app.toggleSplit()
            } label: {
                Image(systemName: app.isSplit ? "rectangle.split.2x1.fill" : "rectangle.split.2x1")
            }
            .buttonStyle(.borderless)
            .help(app.isSplit ? "Close split view (\u{2318}\\)" : "Keep the terminal beside this tab (\u{2318}\\)")
        }
    }

    private func isActive(_ tab: AppState.DetailTab) -> Bool {
        if app.isSplit { return tab == .terminal || tab == app.splitTab }
        return tab == app.activeDetailTab
    }
}

private struct TabButton: View {
    let tab: AppState.DetailTab
    let isActive: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Label(tab.title, systemImage: tab.symbol)
                .font(.callout)
                .lineLimit(1)
                .padding(.horizontal, 8)
                .padding(.vertical, 3)
                .foregroundStyle(isActive ? Color.accentColor : .secondary)
                .background(isActive ? AnyShapeStyle(Color.accentColor.opacity(0.14)) : AnyShapeStyle(.clear),
                            in: RoundedRectangle(cornerRadius: 6))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(isActive ? .isSelected : [])
    }
}

extension AppState.DetailTab {
    var title: String {
        switch self {
        case .terminal: return "Terminal"
        case .diff: return "Changes"
        case .files: return "Files"
        case .info: return "Info"
        case .messages: return "Messages"
        }
    }

    var symbol: String {
        switch self {
        case .terminal: return "terminal"
        case .diff: return "plusminus"
        case .files: return "folder"
        case .info: return "info.circle"
        case .messages: return "tray"
        }
    }
}

private struct StatePill: View {
    let task: ArgusTask

    var body: some View {
        let attention = task.attention
        Text(task.archived ? "Archived" : attention.label)
            .font(.caption.weight(.medium))
            .foregroundStyle(attention.color)
            .padding(.horizontal, 7)
            .padding(.vertical, 2)
            .background(attention.color.opacity(0.13), in: Capsule())
    }
}

/// Shown with no selection: what needs you, and what is running.
struct WorkspaceOverview: View {
    @Environment(AppState.self) private var app

    var body: some View {
        let counts = app.attentionCounts
        let waiting = app.tasks.filter { !$0.archived && $0.attention == .needsYou }
        VStack(spacing: 18) {
            Image(systemName: "eye")
                .font(.system(size: 34))
                .foregroundStyle(.secondary)
            HStack(spacing: 22) {
                stat(counts[.needsYou] ?? 0, "need you", .orange)
                stat(counts[.working] ?? 0, "working", .green)
                stat(counts[.idle] ?? 0, "idle", .secondary)
                stat(counts[.review] ?? 0, "in review", .blue)
            }
            if !waiting.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    ForEach(waiting.prefix(6)) { task in
                        Button {
                            app.selectTask(task.id)
                        } label: {
                            Label("\(task.name) — \(task.project)", systemImage: "questionmark.circle.fill")
                        }
                        .buttonStyle(.link)
                    }
                }
            }
            HStack(spacing: 10) {
                Button("New Task") { app.isPresentingNewTask = true }
                    .keyboardShortcut(.defaultAction)
                Button("Jump to\u{2026}") { app.palette = .jump }
            }
            Text("\u{2318}J jumps to any task  ·  \u{2318}K runs any command")
                .font(.caption)
                .foregroundStyle(.tertiary)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private func stat(_ value: Int, _ label: String, _ color: Color) -> some View {
        VStack(spacing: 2) {
            Text("\(value)")
                .font(.title.weight(.semibold).monospacedDigit())
                .foregroundStyle(value > 0 ? color : Color.secondary.opacity(0.5))
            Text(label)
                .font(.caption)
                .foregroundStyle(.secondary)
        }
    }
}
