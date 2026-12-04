import ArgusKit
import SwiftUI

extension TaskAttention {
    var symbol: String {
        switch self {
        case .needsYou: return "questionmark.circle.fill"
        case .failed: return "xmark.octagon.fill"
        case .working: return "circle.fill"
        case .idle: return "moon.fill"
        case .pending: return "circle.dashed"
        case .review: return "eye.fill"
        case .done: return "checkmark.circle.fill"
        }
    }

    var color: Color {
        switch self {
        case .needsYou: return .orange
        case .failed: return .red
        case .working: return .green
        case .idle: return .secondary
        case .pending: return .secondary
        case .review: return .blue
        case .done: return .green.opacity(0.7)
        }
    }
}

/// The one glyph that says what a task wants from you; a working task pulses.
struct TaskStatusIcon: View {
    let task: ArgusTask

    var body: some View {
        let attention = task.attention
        Group {
            if task.archived && attention != .needsYou {
                Image(systemName: "archivebox")
                    .foregroundStyle(.secondary)
            } else if attention == .working {
                Image(systemName: attention.symbol)
                    .font(.system(size: 8))
                    .foregroundStyle(attention.color)
                    .symbolEffect(.pulse, options: .repeating)
            } else {
                Image(systemName: attention.symbol)
                    .foregroundStyle(attention.color)
                    .symbolRenderingMode(.hierarchical)
            }
        }
        .help(task.archived ? "Archived" : attention.label)
        .accessibilityLabel(task.archived ? "Archived" : attention.label)
    }
}

/// Compact PR review state, shown in rows and the detail header.
struct PRBadge: View {
    let task: ArgusTask
    var compact = false

    var body: some View {
        if let descriptor {
            Label(descriptor.text, systemImage: "arrow.triangle.pull")
                .labelStyle(PRBadgeStyle(compact: compact))
                .lineLimit(1)
                .fixedSize()
                .font(.caption2.weight(.medium))
                .foregroundStyle(descriptor.color)
                .padding(.horizontal, 5)
                .padding(.vertical, 1.5)
                .background(descriptor.color.opacity(0.13), in: Capsule())
                .help("Pull request: \(descriptor.text)")
        }
    }

    private var descriptor: (text: String, color: Color)? {
        switch task.prLifecycle {
        case "merged": return ("merged", .purple)
        case "closed": return ("closed", .secondary)
        default: break
        }
        switch task.prState {
        case "approved": return ("approved", .green)
        case "changes-requested": return ("changes", .red)
        case "awaiting-review": return ("review", .blue)
        case "draft": return ("draft", .secondary)
        default: return nil
        }
    }
}

private struct PRBadgeStyle: LabelStyle {
    let compact: Bool

    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: 3) {
            if !compact { configuration.icon }
            configuration.title
        }
    }
}
