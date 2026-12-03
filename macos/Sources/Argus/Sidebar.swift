import ArgusKit
import SwiftUI

/// The sidebar: the task workspace, or the Hera team tree.
struct Sidebar: View {
    @Environment(AppState.self) private var app

    var body: some View {
        @Bindable var app = app
        VStack(spacing: 0) {
            Picker("Sidebar Mode", selection: $app.sidebarMode) {
                Text("Tasks").tag(AppState.SidebarMode.tasks)
                Text("Teams").tag(AppState.SidebarMode.hera)
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .padding(.horizontal, 10)
            .padding(.top, 6)
            .padding(.bottom, 4)

            switch app.sidebarMode {
            case .tasks:
                WorkspaceList()
            case .hera:
                HeraTreeSidebar()
            }
        }
        .navigationTitle("Argus")
    }
}

/// Tasks grouped by what needs attention first: Needs you, Pinned, then one group per
/// project with its finished work folded away.
private struct WorkspaceList: View {
    @Environment(AppState.self) private var app
    @FocusState private var filterFocused: Bool

    var body: some View {
        @Bindable var app = app
        let sections = app.workspaceSections
        VStack(spacing: 0) {
            filterBar
            stateChips
            if sections.isEmpty {
                emptyState
            } else {
                List(selection: $app.selectedTaskID) {
                    ForEach(sections) { section in
                        Section(isExpanded: expanded(section.id)) {
                            rows(for: section)
                        } header: {
                            SectionHeader(section: section)
                        }
                    }
                }
                .listStyle(.sidebar)
                // Only fires while the list has keyboard focus, never while typing in the terminal.
                .onDeleteCommand {
                    guard let task = app.selectedTask else { return }
                    app.pendingConfirmation = .delete(task)
                }
            }
        }
        .onChange(of: app.filterFocusRequest) { filterFocused = true }
    }

    @ViewBuilder
    private func rows(for section: WorkspaceSection) -> some View {
        let showsProject = section.kind != .project(section.title)
        ForEach(section.active) { task in
            TaskRow(task: task, showsProject: showsProject).tag(task.id)
        }
        fold("In review", tasks: section.review, id: WorkspaceFolds.reviewFold(section.id))
        fold("Done", tasks: section.done, id: WorkspaceFolds.doneFold(section.id))
    }

    @ViewBuilder
    private func fold(_ title: String, tasks: [ArgusTask], id: String) -> some View {
        if !tasks.isEmpty {
            DisclosureGroup(isExpanded: foldOpen(id)) {
                ForEach(tasks) { task in
                    TaskRow(task: task).tag(task.id)
                }
            } label: {
                Text("\(title) · \(tasks.count)")
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }
        }
    }

    private func expanded(_ id: String) -> Binding<Bool> {
        Binding(
            get: { app.workspaceFilter.isNarrowing || !app.workspaceFolds.collapsedSections.contains(id) },
            set: { open in
                if open != !app.workspaceFolds.collapsedSections.contains(id) { app.toggleSection(id) }
            })
    }

    private func foldOpen(_ id: String) -> Binding<Bool> {
        Binding(
            get: { app.workspaceFilter.isNarrowing || app.workspaceFolds.openFolds.contains(id) },
            set: { open in
                if open != app.workspaceFolds.openFolds.contains(id) { app.toggleFold(id) }
            })
    }

    private var filterBar: some View {
        @Bindable var app = app
        return HStack(spacing: 6) {
            HStack(spacing: 4) {
                Image(systemName: "magnifyingglass")
                    .foregroundStyle(.secondary)
                    .imageScale(.small)
                TextField("Filter tasks", text: $app.workspaceFilter.text)
                    .textFieldStyle(.plain)
                    .focused($filterFocused)
                    .onSubmit {
                        if let first = app.visibleTaskOrder.first { app.selectedTaskID = first }
                    }
                    .onExitCommand {
                        app.workspaceFilter.text = ""
                        filterFocused = false
                    }
                if !app.workspaceFilter.text.isEmpty {
                    Button {
                        app.workspaceFilter.text = ""
                    } label: {
                        Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                    .help("Clear filter")
                }
            }
            .padding(.horizontal, 6)
            .padding(.vertical, 4)
            .background(.quaternary.opacity(0.5), in: RoundedRectangle(cornerRadius: 6))

            Menu {
                Toggle("Show Hera-managed tasks", isOn: $app.workspaceFilter.showHeraManaged)
                Divider()
                Button("Expand All Projects") {
                    app.workspaceFolds.collapsedSections = []
                }
                Button("Collapse All Projects") {
                    app.workspaceFolds.collapsedSections = Set(
                        app.workspaceSections.filter { $0.kind != .needsYou }.map(\.id))
                }
            } label: {
                Image(systemName: app.workspaceFilter.showHeraManaged
                      ? "line.3.horizontal.decrease.circle"
                      : "line.3.horizontal.decrease.circle.fill")
            }
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            .fixedSize()
            .help("Sidebar options")
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 4)
    }

    /// One toggle per state that currently has tasks; none selected means everything.
    private var stateChips: some View {
        let counts = app.attentionCounts
        let states = TaskAttention.allCases.filter { (counts[$0] ?? 0) > 0 || app.workspaceFilter.states.contains($0) }
        return ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 5) {
                ForEach(states, id: \.self) { state in
                    StateChip(state: state, count: counts[state] ?? 0,
                              isOn: app.workspaceFilter.states.contains(state)) {
                        app.toggleStateFilter(state)
                    }
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 4)
        }
    }

    private var emptyState: some View {
        ContentUnavailableView {
            Label(app.tasks.isEmpty ? "No tasks yet" : "No matching tasks",
                  systemImage: app.tasks.isEmpty ? "tray" : "magnifyingglass")
        } description: {
            Text(app.tasks.isEmpty ? "Start one with \u{2318}N." : "Nothing matches the current filter.")
        } actions: {
            if app.tasks.isEmpty {
                Button("New Task") { app.isPresentingNewTask = true }
            } else {
                Button("Clear Filter") {
                    app.workspaceFilter.text = ""
                    app.workspaceFilter.states = []
                }
            }
        }
        .frame(maxHeight: .infinity)
    }
}

private struct SectionHeader: View {
    let section: WorkspaceSection

    var body: some View {
        HStack(spacing: 6) {
            if section.kind == .needsYou {
                Image(systemName: "questionmark.circle.fill").foregroundStyle(.orange)
            } else if section.kind == .pinned {
                Image(systemName: "pin.fill")
            }
            Text(section.title)
            Spacer()
            if section.workingCount > 0 {
                Label("\(section.workingCount)", systemImage: "circle.fill")
                    .labelStyle(WorkingCountStyle())
                    .help("\(section.workingCount) working")
            }
            Text("\(section.count)")
                .monospacedDigit()
                .foregroundStyle(.tertiary)
        }
    }
}

private struct WorkingCountStyle: LabelStyle {
    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: 3) {
            configuration.icon.font(.system(size: 6)).foregroundStyle(.green)
            configuration.title.monospacedDigit().foregroundStyle(.secondary)
        }
    }
}

private struct StateChip: View {
    let state: TaskAttention
    let count: Int
    let isOn: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 4) {
                Image(systemName: state.symbol)
                    .font(.system(size: state == .working ? 6 : 9))
                    .foregroundStyle(isOn ? .white : state.color)
                Text("\(count)")
                    .font(.caption.monospacedDigit().weight(.medium))
            }
            .padding(.horizontal, 7)
            .padding(.vertical, 3)
            .foregroundStyle(isOn ? .white : .primary)
            .background(isOn ? AnyShapeStyle(Color.accentColor) : AnyShapeStyle(.quaternary.opacity(0.6)),
                        in: Capsule())
        }
        .buttonStyle(.plain)
        .help("\(state.label): \(count)")
        .accessibilityLabel("\(state.label), \(count)")
        .accessibilityAddTraits(isOn ? .isSelected : [])
    }
}
