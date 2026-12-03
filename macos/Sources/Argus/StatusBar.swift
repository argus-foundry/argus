import ArgusKit
import SwiftUI

/// The window's footer: connection, what the fleet is doing, and account usage.
struct StatusBar: View {
    @Environment(AppState.self) private var app
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        let counts = app.attentionCounts
        HStack(spacing: 12) {
            ConnectionIndicator()
            count(counts[.needsYou] ?? 0, .needsYou)
            count(counts[.working] ?? 0, .working)
            count(counts[.idle] ?? 0, .idle)
            count(counts[.review] ?? 0, .review)
            if app.decisionCounts != nil { decisions }
            Spacer(minLength: 8)
            if app.sandboxPendingCount > 0 {
                Label("\(app.sandboxPendingCount) sandbox request\(app.sandboxPendingCount == 1 ? "" : "s")",
                      systemImage: "lock.shield")
                    .foregroundStyle(.orange)
            }
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 12) { usage }
                EmptyView()
            }
            Button {
                app.palette = .commands
            } label: {
                Text("\u{2318}K")
            }
            .buttonStyle(.plain)
            .foregroundStyle(.tertiary)
            .help("Command palette")
        }
        .font(.caption)
        .padding(.horizontal, 10)
        .frame(height: 24)
        .background(.bar)
        .overlay(alignment: .top) { Divider() }
    }

    private func count(_ value: Int, _ state: TaskAttention) -> some View {
        Button {
            app.sidebarMode = .tasks
            app.workspaceFilter.states = app.workspaceFilter.states == [state] ? [] : [state]
        } label: {
            HStack(spacing: 4) {
                Image(systemName: state.symbol)
                    .font(.system(size: state == .working ? 6 : 9))
                    .foregroundStyle(value > 0 ? state.color : Color.secondary.opacity(0.5))
                Text("\(value) \(state.label.lowercased())")
                    .monospacedDigit()
                    .lineLimit(1)
                    .fixedSize()
                    .foregroundStyle(value > 0 ? .primary : .tertiary)
            }
        }
        .buttonStyle(.plain)
        .help("Show only \(state.label.lowercased()) tasks")
    }

    private var decisions: some View {
        let value = app.pendingDecisionCount
        return Button {
            app.openDecide()
        } label: {
            HStack(spacing: 4) {
                Image(systemName: "checkmark.seal.fill")
                    .font(.system(size: 9))
                    .foregroundStyle(value > 0 ? Color.orange : Color.secondary.opacity(0.5))
                Text("\(value) to decide")
                    .monospacedDigit()
                    .lineLimit(1)
                    .fixedSize()
                    .foregroundStyle(value > 0 ? .primary : .tertiary)
            }
        }
        .buttonStyle(.plain)
        .help("Decisions waiting on you across all teams")
    }

    @ViewBuilder
    private var usage: some View {
        if let usage = app.usage {
            ForEach(usage.claude.filter { $0.usage != nil }) { account in
                if let windows = account.usage {
                    UsageMeter(name: account.label.isEmpty ? account.name : account.label,
                               fiveHour: windows.fiveHourPct, weekly: windows.weeklyPct,
                               detail: Self.resetDetail(windows))
                }
            }
            if let codex = usage.codex {
                UsageMeter(name: "codex", fiveHour: nil, weekly: codex.weeklyPct,
                           detail: codex.weeklyResetsAt.map { "Weekly resets \($0)" } ?? "")
            }
        }
    }

    private static func resetDetail(_ windows: UsageWindows) -> String {
        var parts: [String] = []
        if let at = windows.fiveHourResetsAt { parts.append("5-hour resets \(at)") }
        if let at = windows.weeklyResetsAt { parts.append("Weekly resets \(at)") }
        return parts.joined(separator: "\n")
    }
}

/// One account's five-hour and weekly usage as two thin bars.
private struct UsageMeter: View {
    let name: String
    let fiveHour: Double?
    let weekly: Double?
    let detail: String

    var body: some View {
        HStack(spacing: 5) {
            Text(name).foregroundStyle(.secondary).lineLimit(1).fixedSize()
            if let fiveHour { bar(fiveHour, label: "5h") }
            if let weekly { bar(weekly, label: "wk") }
        }
        .help(helpText)
    }

    private var helpText: String {
        var lines = ["\(name) usage"]
        if let fiveHour { lines.append("5-hour: \(Int(fiveHour.rounded()))%") }
        if let weekly { lines.append("Weekly: \(Int(weekly.rounded()))%") }
        if !detail.isEmpty { lines.append(detail) }
        return lines.joined(separator: "\n")
    }

    private func bar(_ percent: Double, label: String) -> some View {
        let fraction = min(max(percent / 100, 0), 1)
        return HStack(spacing: 3) {
            Text(label).foregroundStyle(.tertiary)
            ZStack(alignment: .leading) {
                Capsule().fill(.quaternary)
                Capsule().fill(color(percent)).frame(width: 34 * fraction)
            }
            .frame(width: 34, height: 4)
            Text("\(Int(percent.rounded()))%").monospacedDigit().fixedSize()
        }
    }

    private func color(_ percent: Double) -> Color {
        percent >= 90 ? .red : percent >= 70 ? .orange : .green
    }
}
