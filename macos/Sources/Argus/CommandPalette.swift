import ArgusKit
import SwiftUI

/// The ⌘J task switcher and ⌘K command palette: one floating field, fuzzy-filtered,
/// driven entirely from the keyboard. Tasks waiting on the user sort first.
struct CommandPalette: View {
    let mode: AppState.Palette
    @Environment(AppState.self) private var app

    @State private var query = ""
    @State private var selection = 0
    @FocusState private var fieldFocused: Bool

    private static let maxRows = 60

    struct Item: Identifiable {
        let id: String
        let title: String
        let subtitle: String
        let symbol: String
        let tint: Color
        var trailing: String?
        var task: ArgusTask?
        let run: @MainActor () -> Void
    }

    /// A leading ">" turns the task switcher into the command list.
    private var showingCommands: Bool {
        mode == .commands || query.hasPrefix(">")
    }

    private var needle: String {
        query.hasPrefix(">") ? String(query.dropFirst()) : query
    }

    private var items: [Item] {
        let ranked = FuzzyMatch.rank(showingCommands ? commandItems : taskItems, query: needle) {
            $0.title + " " + $0.subtitle
        }
        var result = Array(ranked.prefix(Self.maxRows))
        let prompt = needle.trimmingCharacters(in: .whitespacesAndNewlines)
        if !showingCommands && !prompt.isEmpty {
            result.append(Item(id: "new-task", title: "New task: \(prompt)", subtitle: "Start an agent with this prompt",
                               symbol: "plus.circle", tint: .accentColor) {
                app.newTaskDraft = prompt
                app.isPresentingNewTask = true
            })
        }
        return result
    }

    private var taskItems: [Item] {
        WorkspaceBuilder.build(tasks: app.tasks)
            .flatMap { $0.active + $0.review + $0.done }
            .sorted { lhs, rhs in
                if lhs.archived != rhs.archived { return !lhs.archived }
                if lhs.attention != rhs.attention { return lhs.attention < rhs.attention }
                return lhs.createdAt > rhs.createdAt
            }
            .map { task in
                Item(id: task.id, title: task.name,
                     subtitle: [task.project, task.branch ?? ""].filter { !$0.isEmpty }.joined(separator: " · "),
                     symbol: task.attention.symbol, tint: task.attention.color,
                     trailing: task.archived ? "archived" : task.attention.label.lowercased(), task: task) {
                    app.selectTask(task.id)
                }
            }
    }

    private var commandItems: [Item] {
        app.actions.filter(\.isEnabled).map { action in
            Item(id: action.id, title: action.title.replacingOccurrences(of: "\u{2026}", with: ""),
                 subtitle: action.group.rawValue, symbol: action.symbol, tint: .secondary,
                 trailing: action.shortcutLabel, run: action.run)
        }
    }

    var body: some View {
        let items = items
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Image(systemName: showingCommands ? "command" : "magnifyingglass")
                    .foregroundStyle(.secondary)
                TextField(showingCommands ? "Run a command" : "Jump to a task  (type > for commands)", text: $query)
                    .textFieldStyle(.plain)
                    .font(.title3)
                    .focused($fieldFocused)
                    .onSubmit { run(items) }
                    .onKeyPress(.downArrow) { move(1, items.count) }
                    .onKeyPress(.upArrow) { move(-1, items.count) }
                    .onKeyPress(.escape) {
                        app.palette = nil
                        return .handled
                    }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 11)

            Divider()

            if items.isEmpty {
                Text("No matches")
                    .foregroundStyle(.secondary)
                    .padding(.vertical, 22)
            } else {
                ScrollViewReader { proxy in
                    ScrollView {
                        LazyVStack(spacing: 1) {
                            ForEach(Array(items.enumerated()), id: \.element.id) { index, item in
                                PaletteRow(item: item, isSelected: index == selection)
                                    .id(item.id)
                                    .onTapGesture {
                                        selection = index
                                        run(items)
                                    }
                            }
                        }
                        .padding(6)
                    }
                    .frame(maxHeight: 380)
                    .onChange(of: selection) {
                        if items.indices.contains(selection) { proxy.scrollTo(items[selection].id) }
                    }
                }
            }
        }
        .frame(width: 600)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 12))
        .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(.separator))
        .shadow(color: .black.opacity(0.28), radius: 28, y: 10)
        .onAppear { fieldFocused = true }
        .onChange(of: query) { selection = 0 }
    }

    private func move(_ delta: Int, _ count: Int) -> KeyPress.Result {
        guard count > 0 else { return .handled }
        selection = (selection + delta + count) % count
        return .handled
    }

    private func run(_ items: [Item]) {
        guard items.indices.contains(selection) else { return }
        let item = items[selection]
        app.palette = nil
        item.run()
    }
}

private struct PaletteRow: View {
    let item: CommandPalette.Item
    let isSelected: Bool

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: item.symbol)
                .font(.system(size: item.symbol == "circle.fill" ? 8 : 13))
                .foregroundStyle(isSelected ? .white : item.tint)
                .frame(width: 18)
            VStack(alignment: .leading, spacing: 1) {
                Text(item.title).lineLimit(1)
                if !item.subtitle.isEmpty {
                    Text(item.subtitle)
                        .font(.caption)
                        .foregroundStyle(isSelected ? .white.opacity(0.8) : .secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
            }
            Spacer(minLength: 8)
            if let task = item.task, !isSelected {
                PRBadge(task: task)
            }
            if let trailing = item.trailing {
                Text(trailing)
                    .font(.caption)
                    .foregroundStyle(isSelected ? .white.opacity(0.85) : .secondary)
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 5)
        .foregroundStyle(isSelected ? .white : .primary)
        .background(isSelected ? Color.accentColor : .clear, in: RoundedRectangle(cornerRadius: 7))
        .contentShape(Rectangle())
    }
}

/// Dims the window and floats the palette near the top; a click outside dismisses it.
struct CommandPaletteOverlay: View {
    @Environment(AppState.self) private var app

    var body: some View {
        if let mode = app.palette {
            ZStack(alignment: .top) {
                Color.black.opacity(0.18)
                    .ignoresSafeArea()
                    .onTapGesture { app.palette = nil }
                CommandPalette(mode: mode)
                    .padding(.top, 70)
                    .id(mode)
            }
            .transition(.opacity)
        }
    }
}
