import ArgusKit
import SwiftUI

/// A coordinator's board: decisions waiting on the human, FYIs, actions and
/// todos. Opening an item marks it read; decisions take an answer in place.
/// State lives in ``AppState/boardSessions`` so drafts survive navigation, and
/// the board refreshes on the app's Hera pulse while it is on screen.
struct HeraBoardView: View {
    let roleID: Int64
    /// Opens the first open decision when Next Decision targets this board.
    var followsDecisionFocus = false

    @Environment(AppState.self) private var app
    @State private var expandedID: Int64?
    @State private var showDeferred = false
    @State private var handledFocus = -1

    private var session: HeraBoardSession { app.boardSession(roleID) }

    private var visible: [HeraBoardEntry] {
        session.entries.filter { showDeferred || !$0.item.isDeferred || $0.draft.isDirty }
    }

    private var hiddenDeferred: Int {
        session.entries.filter { $0.item.isDeferred && !$0.draft.isDirty }.count
    }

    var body: some View {
        VStack(spacing: 0) {
            header
            Divider()
            content
        }
        .environment(\.openURL, OpenURLAction { url in
            ["http", "https"].contains(url.scheme?.lowercased() ?? "") ? .systemAction : .discarded
        })
        .task(id: roleID) {
            expandedID = nil
            app.watchBoard(roleID)
            await app.loadBoard(roleID: roleID)
            applyFocusRequest()
            while !_Concurrency.Task.isCancelled {
                try? await _Concurrency.Task.sleep(for: .seconds(3600))
            }
            app.unwatchBoard(roleID)
        }
        .onChange(of: app.decisionFocusRequest) { applyFocusRequest() }
    }

    private var header: some View {
        HStack(spacing: 8) {
            Text("Board").font(.headline)
            if session.unreadCount > 0 {
                Text("\(session.unreadCount) unread")
                    .font(.caption)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 1)
                    .background(Color.accentColor.opacity(0.2), in: Capsule())
            }
            if session.openDecisionCount > 0 {
                Text("\(session.openDecisionCount) to decide")
                    .font(.caption)
                    .foregroundStyle(.orange)
            }
            Spacer()
            Toggle("Show deferred", isOn: $showDeferred)
                .toggleStyle(.checkbox)
                .controlSize(.small)
            Button {
                _Concurrency.Task { await app.loadBoard(roleID: roleID) }
            } label: {
                Image(systemName: "arrow.clockwise")
            }
            .buttonStyle(.borderless)
            .help("Reload the board")
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
    }

    @ViewBuilder
    private var content: some View {
        if let error = app.boardErrors[roleID], !session.loaded {
            ContentUnavailableView {
                Label("Couldn't load the board", systemImage: "exclamationmark.triangle")
            } description: {
                Text(error)
            } actions: {
                Button("Retry") { _Concurrency.Task { await app.loadBoard(roleID: roleID) } }
            }
        } else if !session.loaded {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if visible.isEmpty {
            ContentUnavailableView {
                Label("Nothing on the board", systemImage: "checkmark.seal")
            } description: {
                Text(hiddenDeferred > 0
                     ? "\(hiddenDeferred) deferred item\(hiddenDeferred == 1 ? " is" : "s are") hidden."
                     : "No decisions or updates are waiting on you.")
            }
        } else {
            List {
                ForEach(visible) { entry in
                    HeraBoardEntryView(roleID: roleID, entry: entry, isExpanded: expansion(entry))
                }
            }
            .listStyle(.inset)
        }
    }

    private func expansion(_ entry: HeraBoardEntry) -> Binding<Bool> {
        Binding(
            get: { expandedID == entry.id },
            set: { open in
                expandedID = open ? entry.id : nil
                if open { markReadOnOpen(entry.item) }
            }
        )
    }

    private func markReadOnOpen(_ item: HeraBoardItem) {
        guard !item.read, !item.resolved else { return }
        _Concurrency.Task { await app.setBoardItemRead(roleID: roleID, item, read: true, quiet: true) }
    }

    private func applyFocusRequest() {
        guard followsDecisionFocus, session.loaded, handledFocus != app.decisionFocusRequest else { return }
        handledFocus = app.decisionFocusRequest
        if let id = session.firstOpenDecisionID, let entry = session.entry(id) {
            expandedID = id
            markReadOnOpen(entry.item)
        }
    }
}

/// One board item: a summary row that expands to the full text and its controls.
private struct HeraBoardEntryView: View {
    let roleID: Int64
    let entry: HeraBoardEntry
    @Binding var isExpanded: Bool

    @Environment(AppState.self) private var app

    private var item: HeraBoardItem { entry.item }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button {
                isExpanded.toggle()
            } label: {
                summary
            }
            .buttonStyle(.plain)
            if isExpanded {
                HeraBoardItemDetail(roleID: roleID, entry: entry)
                    .padding(.leading, 22)
            }
        }
        .padding(.vertical, 3)
        .contextMenu { HeraBoardItemMenu(roleID: roleID, entry: entry) }
    }

    private var summary: some View {
        HStack(spacing: 8) {
            Image(systemName: isExpanded ? "chevron.down" : "chevron.right")
                .font(.caption2)
                .foregroundStyle(.tertiary)
                .frame(width: 10)
            Image(systemName: Self.symbol(item.kind))
                .foregroundStyle(item.kind == "decision" ? Color.orange : Color.secondary)
                .help(item.kind.capitalized)
            Text(item.subject.isEmpty ? "(untitled)" : item.subject)
                .fontWeight(item.attentionUnread ? .semibold : .regular)
                .lineLimit(isExpanded ? nil : 1)
            Spacer(minLength: 6)
            if let status = entry.status {
                HeraBoardStatusText(status: status, compact: true)
            }
            if item.sentBack != nil {
                tag("sent back", .orange)
            } else if item.blocking {
                tag("blocking", .red)
            }
            if item.triggerPending { tag("waiting", .secondary) }
            if item.isDeferred { tag("deferred", .secondary) }
            if entry.draft.isDirty && entry.status == nil { tag("draft", .accentColor) }
            if item.attentionUnread {
                Circle().fill(Color.accentColor).frame(width: 7, height: 7).help("Unread")
            }
        }
        .contentShape(Rectangle())
    }

    private func tag(_ text: String, _ color: Color) -> some View {
        Text(text)
            .font(.caption2)
            .padding(.horizontal, 5)
            .padding(.vertical, 1)
            .foregroundStyle(color)
            .background(color.opacity(0.12), in: Capsule())
    }

    static func symbol(_ kind: String) -> String {
        switch kind {
        case "decision": return "questionmark.diamond"
        case "fyi": return "info.circle"
        case "action": return "bolt"
        case "todo": return "checklist"
        default: return "circle"
        }
    }
}

/// Read, defer and dismiss controls shared by the context menu and the detail footer.
private struct HeraBoardItemMenu: View {
    let roleID: Int64
    let entry: HeraBoardEntry
    @Environment(AppState.self) private var app

    var body: some View {
        let item = entry.item
        let open = !item.resolved && entry.status != .closed && entry.status != .dismissed
        Button(item.read ? "Mark as Unread" : "Mark as Read") {
            _Concurrency.Task { await app.setBoardItemRead(roleID: roleID, item, read: !item.read) }
        }
        .disabled(!open)
        if item.isDeferrable {
            Button(item.isDeferred ? "Restore" : "Defer") {
                _Concurrency.Task { await app.setBoardItemDeferred(roleID: roleID, item, deferred: !item.isDeferred) }
            }
            .disabled(!open)
        }
        if item.isDismissable {
            Divider()
            Button("Dismiss\u{2026}", role: .destructive) {
                app.pendingConfirmation = .dismissBoardItem(roleID: roleID, item)
            }
            .disabled(!open || entry.draft.isLocked)
        }
    }
}

/// The full text of an item plus, for a decision, the answer form.
private struct HeraBoardItemDetail: View {
    let roleID: Int64
    let entry: HeraBoardEntry

    @Environment(AppState.self) private var app

    private var item: HeraBoardItem { entry.item }
    private var submitting: Bool { app.boardSubmitting.contains(item.id) }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if entry.pendingUpdate != nil {
                HStack {
                    Image(systemName: "arrow.triangle.2.circlepath").foregroundStyle(.orange)
                    Text("This item changed while you were answering.")
                    Spacer()
                    Button("Show Latest") { app.acceptBoardUpdate(roleID: roleID, itemID: item.id) }
                        .disabled(entry.draft.isLocked)
                }
                .font(.callout)
                .padding(8)
                .background(.orange.opacity(0.1), in: RoundedRectangle(cornerRadius: 6))
            }
            if let sentBack = item.sentBack {
                Label {
                    Text("Sent back, not done: \(sentBack.reason)")
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                } icon: {
                    Image(systemName: "arrow.uturn.backward")
                }
                .font(.callout)
                .foregroundStyle(.orange)
            }
            if !item.body.isEmpty {
                Text(Self.rendered(item.body))
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if !item.trigger.isEmpty {
                Label(item.trigger, systemImage: "clock")
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }
            if !item.command.isEmpty {
                HStack(alignment: .top) {
                    Text(item.command)
                        .font(.system(.callout, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Button("Copy") { AppState.copyToPasteboard(item.command) }
                        .controlSize(.small)
                }
                .padding(8)
                .background(.quaternary.opacity(0.5), in: RoundedRectangle(cornerRadius: 6))
            }
            if item.kind == "decision" {
                decisionSection
            }
            if let status = entry.status {
                HeraBoardStatusText(status: status, compact: false)
            }
            footer
        }
        .padding(.bottom, 6)
    }

    @ViewBuilder
    private var decisionSection: some View {
        if item.residentApproval {
            Label("This is a resident approval. Answer it from the resident agent.", systemImage: "person.badge.key")
                .font(.callout)
                .foregroundStyle(.secondary)
        } else if item.resolved {
            resolution
        } else if entry.status != .closed || entry.draft.isDirty {
            HeraDecisionForm(roleID: roleID, entry: entry, submitting: submitting)
        }
    }

    @ViewBuilder
    private var resolution: some View {
        let label = item.structured?.options.first { $0.id == item.resolutionChoice }?.label
            ?? (item.resolutionChoice == HeraDecisionDraft.otherChoice ? "Something else" : item.resolutionChoice)
        VStack(alignment: .leading, spacing: 4) {
            if !label.isEmpty { Text("Answer: \(label)").fontWeight(.medium) }
            if !item.resolutionNote.isEmpty { Text(item.resolutionNote).textSelection(.enabled) }
            if !item.resolvedBy.isEmpty {
                Text("Resolved by \(item.resolvedBy)").font(.caption).foregroundStyle(.secondary)
            }
        }
    }

    private var footer: some View {
        HStack(spacing: 8) {
            if entry.status == .closed && entry.draft.isDirty {
                Button("Copy Note") { AppState.copyToPasteboard(entry.draft.note) }
                    .disabled(entry.draft.note.isEmpty)
                Button("Discard") { app.discardBoardEntry(roleID: roleID, itemID: item.id) }
            }
            Spacer()
            HeraBoardItemMenu(roleID: roleID, entry: entry)
        }
        .controlSize(.small)
        .buttonStyle(.bordered)
    }

    static func rendered(_ markdown: String) -> AttributedString {
        let options = AttributedString.MarkdownParsingOptions(interpretedSyntax: .inlineOnlyPreservingWhitespace)
        return (try? AttributedString(markdown: markdown, options: options)) ?? AttributedString(markdown)
    }
}

/// Option picker, note and Submit for an open decision.
private struct HeraDecisionForm: View {
    let roleID: Int64
    let entry: HeraBoardEntry
    let submitting: Bool

    @Environment(AppState.self) private var app

    private var item: HeraBoardItem { entry.item }
    private var draft: HeraDecisionDraft { entry.draft }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let reason = item.structured?.reason, !reason.isEmpty {
                Text("Recommendation: \(reason)")
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }
            ForEach(item.structured?.options ?? []) { option in
                choiceRow(id: option.id, title: option.label.isEmpty ? option.id : option.label,
                          recommended: option.id == item.structured?.recommended) {
                    if !option.summary.isEmpty { Text(option.summary) }
                    if !option.upside.isEmpty { Text("+ \(option.upside)").foregroundStyle(.green) }
                    if !option.downside.isEmpty { Text("\u{2212} \(option.downside)").foregroundStyle(.red) }
                }
            }
            choiceRow(id: HeraDecisionDraft.otherChoice, title: "Something else", recommended: false) {
                Text("Describe it in the note.")
            }
            choiceRow(id: "", title: "Comment only", recommended: false) {
                Text("Send the note and leave the decision open.")
            }
            TextEditor(text: Binding(
                get: { draft.note },
                set: { app.setBoardNote(roleID: roleID, itemID: item.id, $0) }
            ))
            .font(.body)
            .frame(minHeight: 60, maxHeight: 140)
            .scrollContentBackground(.hidden)
            .padding(4)
            .background(.background, in: RoundedRectangle(cornerRadius: 6))
            .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.quaternary))
            .disabled(!entry.isEditable)
            HStack {
                if let problem = draft.problem(for: item), draft.isDirty, !draft.isLocked {
                    Text(Self.describe(problem)).font(.caption).foregroundStyle(.secondary)
                } else if draft.isLocked {
                    Text("Waiting to confirm. Retry sends the same response.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                if draft.note.utf8.count > HeraDecisionDraft.noteByteLimit * 3 / 4 {
                    Text("\(draft.note.utf8.count) / \(HeraDecisionDraft.noteByteLimit) bytes")
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(draft.note.utf8.count > HeraDecisionDraft.noteByteLimit ? .red : .secondary)
                }
                if submitting { ProgressView().controlSize(.small) }
                Button(draft.isLocked ? "Retry" : draft.isCommentOnly ? "Send Comment" : "Submit Answer") {
                    _Concurrency.Task { await app.submitDecision(roleID: roleID, itemID: item.id) }
                }
                .buttonStyle(.borderedProminent)
                .disabled(!entry.canSubmit || submitting)
            }
        }
    }

    private func choiceRow<Detail: View>(id: String, title: String, recommended: Bool,
                                         @ViewBuilder detail: () -> Detail) -> some View {
        let blankNote = draft.note.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        let selected = id.isEmpty ? draft.choice.isEmpty && !blankNote : draft.choice == id
        return Button {
            app.setBoardChoice(roleID: roleID, itemID: item.id, id)
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Image(systemName: selected ? "largecircle.fill.circle" : "circle")
                    .foregroundStyle(selected ? Color.accentColor : Color.secondary)
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Text(title).fontWeight(.medium)
                        if recommended {
                            Text("Recommended")
                                .font(.caption2)
                                .padding(.horizontal, 5)
                                .foregroundStyle(.green)
                                .background(.green.opacity(0.12), in: Capsule())
                        }
                    }
                    VStack(alignment: .leading, spacing: 1, content: detail)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Spacer(minLength: 0)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!entry.isEditable)
    }

    private static func describe(_ problem: HeraDecisionDraft.Problem) -> String {
        switch problem {
        case .notAnswerable: return "This item can't be answered here."
        case .needsChoice: return "Pick an option or write a comment."
        case .needsNote: return "Say what you want in the note."
        case .noteTooLong: return "The note is over 4 KiB."
        case .unknownOption: return "That option is no longer offered. Pick again."
        }
    }
}

/// The outcome of the human's last action on an item.
private struct HeraBoardStatusText: View {
    let status: HeraBoardEntry.Status
    let compact: Bool

    var body: some View {
        Text(compact ? short : long)
            .font(compact ? .caption2 : .callout)
            .foregroundStyle(color)
            .lineLimit(compact ? 1 : nil)
    }

    private var short: String {
        switch status {
        case .answered: return "Answered"
        case .commented: return "Comment sent"
        case .dismissed: return "Dismissed"
        case .conflict: return "Changed"
        case .closed: return "Closed"
        case .invalid: return "Not saved"
        case .unconfirmed: return "Unconfirmed"
        }
    }

    private var long: String {
        switch status {
        case .answered: return "Answer sent."
        case .commented: return "Comment sent. The decision stays open."
        case .dismissed: return "Dismissed."
        case .conflict: return "The item changed before your answer landed. Your note is kept; choose again."
        case .closed: return "This was closed elsewhere, so your response was not saved."
        case .invalid: return "The daemon didn't accept this response. Check it and try again."
        case .unconfirmed(let reason): return "Not confirmed: \(reason)"
        }
    }

    private var color: Color {
        switch status {
        case .answered, .commented, .dismissed: return .green
        case .conflict, .unconfirmed: return .orange
        case .closed, .invalid: return .red
        }
    }
}
