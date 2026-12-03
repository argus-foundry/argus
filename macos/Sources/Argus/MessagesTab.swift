import ArgusKit
import SwiftUI

/// A task's messages: Hera traffic to and from its roles, plus its task inbox. Read-only;
/// viewing never acknowledges anything.
struct MessagesTab: View {
    let task: ArgusTask
    @Environment(AppState.self) private var app

    @State private var entries: [Entry] = []
    @State private var phase: Phase = .loading

    enum Phase: Equatable { case loading, loaded, failed(String) }

    struct Entry: Identifiable {
        let id: String
        let from: String
        let to: String
        let body: String
        let tldr: String
        let sentAt: String
        let unread: Bool
    }

    var body: some View {
        Group {
            switch phase {
            case .loading where entries.isEmpty:
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            case .failed(let message) where entries.isEmpty:
                ContentUnavailableView {
                    Label("Couldn't load messages", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(message)
                } actions: {
                    Button("Retry") { _Concurrency.Task { await load() } }
                }
            default:
                if entries.isEmpty {
                    ContentUnavailableView("No messages", systemImage: "tray",
                                           description: Text("Messages between this task and other agents appear here."))
                } else {
                    List(entries) { entry in
                        MessageRow(entry: entry)
                    }
                    .listStyle(.inset)
                }
            }
        }
        .task(id: task.id) {
            entries = []
            phase = .loading
            await load()
            while !_Concurrency.Task.isCancelled {
                try? await _Concurrency.Task.sleep(for: .seconds(10))
                if _Concurrency.Task.isCancelled { break }
                await load()
            }
        }
    }

    private func load() async {
        var merged: [Entry] = []
        var failure: String?
        do {
            merged += try await app.heraMessages(taskID: task.id).map {
                Entry(id: "hera-\($0.id)", from: $0.fromName, to: $0.toName, body: $0.body, tldr: $0.tldr,
                      sentAt: $0.sentAt, unread: $0.readAt == nil)
            }
        } catch is CancellationError {
            return
        } catch {
            failure = AppState.describe(error)
        }
        if let inbox = try? await app.inbox(taskID: task.id) {
            merged += inbox.messages.map {
                Entry(id: "task-\($0.id)", from: $0.from, to: $0.to, body: $0.body, tldr: "",
                      sentAt: $0.createdAt, unread: $0.isUnread)
            }
            failure = nil
        }
        entries = merged.sorted { $0.sentAt > $1.sentAt }
        phase = failure.map(Phase.failed) ?? .loaded
    }
}

private struct MessageRow: View {
    let entry: MessagesTab.Entry
    @State private var expanded = false

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                if entry.unread {
                    Circle().fill(Color.accentColor).frame(width: 6, height: 6)
                }
                Text(entry.from).fontWeight(.medium)
                Image(systemName: "arrow.right").font(.caption2).foregroundStyle(.tertiary)
                Text(entry.to).foregroundStyle(.secondary)
                Spacer()
                Text(entry.sentAt.replacingOccurrences(of: "T", with: " ").prefix(16))
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.tertiary)
            }
            Text(expanded || entry.tldr.isEmpty ? entry.body : entry.tldr)
                .font(.callout)
                .lineLimit(expanded ? nil : 3)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.vertical, 3)
        .contentShape(Rectangle())
        .onTapGesture { expanded.toggle() }
    }
}
