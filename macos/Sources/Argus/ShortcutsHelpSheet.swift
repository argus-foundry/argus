import SwiftUI

/// A sheet listing the app's keyboard shortcuts, opened via Shift+Cmd+/
/// (mirrors the standard macOS "Show Help" idiom) or the toolbar's "?"
/// button. Mirrors the existing sheet-presentation pattern (``RenameSheet``
/// + its own `.sheet(item:)` mount point) — see ``ContentView``'s
/// `.sheet(isPresented: $app.isPresentingShortcutsHelp)`.
///
/// The list below is a hardcoded static array rather than an introspection
/// of a centralized dispatch table, per design.md D1 (this app has no such
/// table — every shortcut is attached directly to its own button/menu
/// item). Appending a row for a later stage's shortcut is a one-line edit
/// to ``ShortcutsHelpSheet/sections``.
struct ShortcutsHelpSheet: View {
    @Environment(\.dismiss) private var dismiss

    struct Shortcut: Identifiable {
        let id = UUID()
        let action: String
        let chord: String
    }

    struct Section: Identifiable {
        let id = UUID()
        let title: String
        let shortcuts: [Shortcut]
    }

    @Environment(AppState.self) private var app

    /// Menu-bar shortcuts come straight from ``AppState/actions``; only the chords the
    /// terminal itself intercepts are listed by hand.
    private var sections: [Section] {
        var sections = AppAction.Group.allCases.map { group in
            Section(title: group.rawValue, shortcuts: app.actions.compactMap { action in
                guard action.group == group, let chord = action.shortcutLabel else { return nil }
                return Shortcut(action: action.title.replacingOccurrences(of: "\u{2026}", with: ""), chord: chord)
            })
        }
        sections.append(Section(title: "Terminal", shortcuts: [
            Shortcut(action: "Previous / Next Task", chord: "\u{2318}\u{2191} / \u{2318}\u{2193}"),
            Shortcut(action: "Previous / Next Tab", chord: "\u{2318}\u{2190} / \u{2318}\u{2192}"),
            Shortcut(action: "Scroll Terminal", chord: "\u{21E7}\u{2191}/\u{2193}/PgUp/PgDn/End"),
            Shortcut(action: "Copy Visible Output", chord: "\u{21E7}\u{2318}C"),
        ]))
        return sections.filter { !$0.shortcuts.isEmpty }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Keyboard Shortcuts")
                    .font(.title3.bold())
                Spacer()
                Button("Done") { dismiss() }
                    .keyboardShortcut(.defaultAction)
            }
            .padding()

            Divider()

            ScrollView {
                VStack(alignment: .leading, spacing: 20) {
                    ForEach(sections) { section in
                        VStack(alignment: .leading, spacing: 6) {
                            Text(section.title)
                                .font(.headline)
                                .foregroundStyle(.secondary)
                            ForEach(section.shortcuts) { shortcut in
                                HStack {
                                    Text(shortcut.action)
                                    Spacer(minLength: 24)
                                    Text(shortcut.chord)
                                        .font(.system(.body, design: .monospaced))
                                        .foregroundStyle(.secondary)
                                }
                            }
                        }
                    }
                }
                .padding()
            }
        }
        .frame(width: 420, height: 480)
    }
}
