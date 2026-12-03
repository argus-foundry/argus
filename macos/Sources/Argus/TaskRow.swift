import ArgusKit
import SwiftUI

/// A sidebar row: status glyph, name, and a quiet second line of context.
struct TaskRow: View {
    @Environment(AppState.self) private var app
    let task: ArgusTask
    /// Rows outside their project group (Needs you, Pinned, Archived) name the project.
    var showsProject = false

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            TaskStatusIcon(task: task)
                .frame(width: 16)
            VStack(alignment: .leading, spacing: 1) {
                Text(task.name)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .fontWeight(task.attention == .needsYou ? .semibold : .regular)
                Text(subtitle)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            Spacer(minLength: 4)
            if app.heraManagedTaskIDs.contains(task.id) {
                Image(systemName: "point.3.connected.trianglepath.dotted")
                    .font(.caption2)
                    .foregroundStyle(.purple)
                    .help("Managed by a Hera team")
            }
            if task.pinned {
                Image(systemName: "pin.fill")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
            PRBadge(task: task, compact: true)
        }
        .padding(.vertical, 1)
        .contextMenu {
            TaskActionMenuItems(task: task)
        }
    }

    private var subtitle: String {
        var parts: [String] = []
        if showsProject && !task.project.isEmpty { parts.append(task.project) }
        if let failure = task.failure, !failure.reason.isEmpty {
            parts.append(failure.reason)
        } else if let branch = task.branch, !branch.isEmpty {
            parts.append(branch.hasPrefix("argus/") ? String(branch.dropFirst(6)) : branch)
        }
        if let elapsed = task.elapsed, !elapsed.isEmpty { parts.append(elapsed) }
        return parts.isEmpty ? task.attention.label : parts.joined(separator: " · ")
    }
}
