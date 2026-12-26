import ArgusKit
import SwiftUI

/// Every visible team's board in one place: coordinators in rail order on the
/// left, the selected coordinator's board on the right.
struct DecideSheet: View {
    @Environment(AppState.self) private var app
    @Environment(\.dismiss) private var dismiss

    private var rows: [HeraBoardCoordinator] { app.decisionCounts?.roles ?? [] }

    var body: some View {
        @Bindable var app = app
        VStack(spacing: 0) {
            HStack {
                Text("Decide").font(.title3.weight(.semibold))
                if let counts = app.decisionCounts {
                    Text(Self.summary(counts)).foregroundStyle(.secondary)
                }
                Spacer()
                Button("Next Decision") { app.nextDecision() }
                    .disabled(app.pendingDecisionCount == 0)
                Button("Done") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding(12)
            Divider()
            HStack(spacing: 0) {
                coordinatorList
                    .frame(width: 260)
                Divider()
                if let roleID = app.decideRoleID {
                    HeraBoardView(roleID: roleID, followsDecisionFocus: true)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    ContentUnavailableView("Pick a coordinator", systemImage: "point.3.filled.connected.trianglepath.dotted")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }
        }
        .frame(minWidth: 880, idealWidth: 1000, minHeight: 560, idealHeight: 680)
        .task { await app.refreshDecisionCounts() }
        .taskConfirmationDialog(app: app, active: app.pendingConfirmation?.isSettingsAdmin != true)
    }

    @ViewBuilder
    private var coordinatorList: some View {
        @Bindable var app = app
        if rows.isEmpty {
            if let error = app.lastDecisionCountsError, app.decisionCounts == nil {
                ContentUnavailableView {
                    Label("Couldn't load boards", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(error)
                } actions: {
                    Button("Retry") { _Concurrency.Task { await app.refreshDecisionCounts() } }
                }
            } else if app.decisionCounts == nil {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ContentUnavailableView("No team boards", systemImage: "checkmark.seal",
                                       description: Text("Hidden and archived teams are not listed."))
            }
        } else {
            List(selection: $app.decideRoleID) {
                ForEach(rows) { row in
                    DecideCoordinatorRow(row: row).tag(row.roleID)
                }
            }
            .listStyle(.sidebar)
        }
    }

    static func summary(_ counts: HeraDecisionCounts) -> String {
        var parts = ["\(counts.decisions) decision\(counts.decisions == 1 ? "" : "s")",
                     "\(counts.fyis) FYI\(counts.fyis == 1 ? "" : "s")"]
        if counts.readyActions > 0 { parts.append("\(counts.readyActions) ready action\(counts.readyActions == 1 ? "" : "s")") }
        return parts.joined(separator: " \u{00B7} ")
    }
}

private struct DecideCoordinatorRow: View {
    let row: HeraBoardCoordinator

    var body: some View {
        HStack(spacing: 6) {
            VStack(alignment: .leading, spacing: 1) {
                Text(row.orchestrator.isEmpty ? row.coordinator : row.orchestrator)
                    .lineLimit(1)
                if !row.orchestrator.isEmpty, !row.coordinator.isEmpty {
                    Text(row.coordinator)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
            }
            .padding(.leading, row.parentRoleID == nil ? 0 : 12)
            Spacer(minLength: 4)
            if row.decisions > 0 { count(row.decisions, .orange, "decisions") }
            if row.fyis > 0 { count(row.fyis, .blue, "FYIs") }
            if row.readyActions > 0 { count(row.readyActions, .purple, "ready actions") }
        }
        .opacity(row.total == 0 ? 0.55 : 1)
        .help("\(row.decisions) decisions, \(row.fyis) FYIs, \(row.actions) actions, \(row.todos) todos, \(row.deferred) deferred, \(row.returned) sent back")
    }

    private func count(_ value: Int, _ color: Color, _ label: String) -> some View {
        Text("\(value)")
            .font(.caption2.monospacedDigit())
            .padding(.horizontal, 5)
            .padding(.vertical, 1)
            .foregroundStyle(color)
            .background(color.opacity(0.15), in: Capsule())
            .accessibilityLabel("\(value) \(label)")
    }
}
