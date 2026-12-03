import ArgusKit
import SwiftUI

/// Merge-safety cleanup: tasks the daemon classified as merged can be deleted in one go.
/// The daemon cleans by scope (all safe, or everything), so the sheet offers only "all safe";
/// not-safe and not-yet-checked rows are shown for context and are never deletable here.
struct CleanupSheet: View {
    @Environment(AppState.self) private var app

    private var list: CleanupCandidateList? { app.cleanupList }
    private var sections: [CleanupSectionGroups] { CleanupGrouping.sections(list?.candidates ?? []) }

    var body: some View {
        VStack(spacing: 0) {
            header
            Divider()
            content
            Divider()
            footer
        }
        .frame(minWidth: 640, idealWidth: 720, minHeight: 480, idealHeight: 600)
        .taskConfirmationDialog(app: app, active: app.isPresentingCleanup && app.pendingConfirmation?.isSettingsAdmin != true)
    }

    private var header: some View {
        HStack(spacing: 8) {
            Text("Clean Up Merged Work").font(.title3.weight(.semibold))
            if list?.computing == true {
                ProgressView().controlSize(.small)
                Text("Checking \(list?.pendingCount ?? 0) task\(list?.pendingCount == 1 ? "" : "s")\u{2026}")
                    .foregroundStyle(.secondary)
            } else if let list {
                Text("\(list.safeCount) safe \u{00B7} \(list.candidates.count - list.safeCount - list.pendingCount) not safe \u{00B7} \(list.pendingCount) unchecked")
                    .foregroundStyle(.secondary)
            }
            Spacer()
            Button("Re-check") { app.startCleanupCompute() }
                .disabled(list?.computing == true || app.isCleaning)
        }
        .padding(12)
    }

    @ViewBuilder
    private var content: some View {
        if let error = app.cleanupError, list == nil {
            ContentUnavailableView {
                Label("Couldn't load candidates", systemImage: "exclamationmark.triangle")
            } description: {
                Text(error)
            } actions: {
                Button("Retry") { app.startCleanupCompute() }
            }
        } else if let list {
            if list.candidates.isEmpty && !list.computing {
                ContentUnavailableView(app.cleanupOutcome == nil ? "Nothing to clean up" : "All done",
                                       systemImage: "checkmark.circle",
                                       description: Text("No stuck tasks are waiting for cleanup."))
            } else {
                List {
                    if let outcome = app.cleanupOutcome { outcomeSection(outcome) }
                    ForEach(sections) { group in
                        Section {
                            ForEach(group.groups) { sub in
                                if !sub.orchestrator.isEmpty {
                                    Label(sub.orchestrator, systemImage: "point.3.connected.trianglepath.dotted")
                                        .font(.caption.weight(.semibold))
                                        .foregroundStyle(.secondary)
                                }
                                ForEach(sub.candidates) { CleanupRow(candidate: $0, section: group.section) }
                            }
                        } header: {
                            Text("\(group.section.title) (\(group.count))")
                        }
                    }
                }
            }
        } else {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private func outcomeSection(_ outcome: CleanupOutcome) -> some View {
        Section("Result") {
            Text("Removed \(outcome.removedCount) task\(outcome.removedCount == 1 ? "" : "s")" +
                 (outcome.keptCount > 0 ? "; \(outcome.keptCount) kept" : "") +
                 (outcome.skipped > 0 ? " (\(outcome.skipped) skipped: live team role)" : ""))
                .font(.callout.weight(.medium))
            ForEach(outcome.items) { item in
                HStack {
                    Image(systemName: item.status == .removed ? "checkmark.circle.fill" : "minus.circle")
                        .foregroundStyle(item.status == .removed ? .green : .secondary)
                    Text(item.candidate.name)
                    Spacer()
                    Text(item.status == .removed ? "Removed" : "Kept")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
        }
    }

    private var footer: some View {
        HStack {
            Text("Only tasks verified as merged are deleted, with their worktrees and branches.")
                .font(.caption).foregroundStyle(.secondary)
            Spacer()
            if app.isCleaning { ProgressView().controlSize(.small) }
            Button("Done") { app.closeCleanup() }.keyboardShortcut(.cancelAction)
            Button("Clean \(list?.safeCount ?? 0) Safe\u{2026}") { app.requestCleanSafe() }
                .disabled((list?.safeCount ?? 0) == 0 || list?.computing == true || app.isCleaning)
        }
        .padding(12)
    }
}

private struct CleanupRow: View {
    let candidate: CleanupCandidate
    let section: CleanupSection

    var body: some View {
        HStack(alignment: .top, spacing: 8) {
            Image(systemName: symbol).foregroundStyle(color).frame(width: 16)
            VStack(alignment: .leading, spacing: 2) {
                Text(candidate.name)
                Text([candidate.project, candidate.branch].filter { !$0.isEmpty }.joined(separator: " \u{00B7} "))
                    .font(.caption).foregroundStyle(.secondary).lineLimit(1)
                if section == .pending {
                    Text("Not yet checked").font(.caption).foregroundStyle(.secondary)
                } else if !candidate.reason.isEmpty {
                    Text(candidate.reason).font(.caption).foregroundStyle(.secondary)
                }
            }
            Spacer(minLength: 8)
            let tier = CleanupGrouping.tierLabel(candidate.tier)
            if !tier.isEmpty {
                Text(tier).font(.caption2).padding(.horizontal, 5).padding(.vertical, 1)
                    .background(color.opacity(0.15), in: Capsule()).foregroundStyle(color)
            }
        }
    }

    private var symbol: String {
        switch section {
        case .safe: return "checkmark.circle.fill"
        case .notSafe: return "exclamationmark.triangle.fill"
        case .pending: return "clock"
        }
    }

    private var color: Color {
        switch section {
        case .safe: return .green
        case .notSafe: return .orange
        case .pending: return .secondary
        }
    }
}
