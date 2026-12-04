import ArgusKit
import SwiftUI

/// The root window: sidebar, detail, status bar, and the palette floating above them.
struct ContentView: View {
    @Environment(AppState.self) private var app
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        @Bindable var app = app
        NavigationSplitView {
            Sidebar()
                .navigationSplitViewColumnWidth(min: 250, ideal: 310, max: 460)
        } detail: {
            VStack(spacing: 0) {
                Group {
                    if app.sidebarMode == .hera {
                        HeraDetailView()
                    } else {
                        DetailView()
                    }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                StatusBar()
            }
        }
        .onAppear { app.openWindowHandler = { openWindow(id: $0) } }
        .toolbar {
            ToolbarItem(placement: .navigation) {
                Button {
                    app.jumpToNextNeedsInput()
                } label: {
                    Label("\(app.needsInputTaskIDs.count)", systemImage: "questionmark.circle.fill")
                        .labelStyle(.titleAndIcon)
                        .foregroundStyle(app.needsInputTaskIDs.isEmpty ? Color.secondary : .orange)
                }
                .disabled(app.needsInputTaskIDs.isEmpty)
                .help("Jump to the next task that needs you (\u{21E7}\u{2318}J)")
            }
            ToolbarItem(placement: .navigation) {
                Button {
                    app.openDecide()
                } label: {
                    Label("\(app.pendingDecisionCount)", systemImage: "checkmark.seal.fill")
                        .labelStyle(.titleAndIcon)
                        .foregroundStyle(app.pendingDecisionCount == 0 ? Color.secondary : .orange)
                }
                .help(decideHelp)
            }
            ToolbarItem(placement: .primaryAction) {
                Button {
                    app.palette = .jump
                } label: {
                    Label("Jump to Task", systemImage: "magnifyingglass")
                }
                .help("Jump to a task (\u{2318}J)")
            }
            ToolbarItem(placement: .primaryAction) {
                Button {
                    openWindow(id: "schedules")
                } label: {
                    Label("Schedules", systemImage: "clock")
                }
                .help("Schedules (\u{21E7}\u{2318}S)")
            }
            ToolbarItem(placement: .primaryAction) {
                Button {
                    app.isPresentingNewTask = true
                } label: {
                    Label("New Task", systemImage: "plus")
                }
                .help("New Task (\u{2318}N)")
            }
        }
        .overlay(alignment: .top) {
            VStack(spacing: 8) {
                ConnectionBanner()
                ActionErrorBanner()
            }
            .padding(.horizontal)
            .padding(.top, 8)
        }
        .overlay { CommandPaletteOverlay() }
        .animation(.easeOut(duration: 0.12), value: app.palette)
        .sheet(isPresented: $app.isPresentingNewTask) {
            NewTaskSheet()
        }
        .sheet(item: $app.renamingTask) { task in
            RenameSheet(task: task)
        }
        .sheet(item: $app.renamingHera) { target in
            HeraRenameSheet(target: target)
        }
        .sheet(isPresented: $app.isPresentingDecide) {
            DecideSheet()
        }
        .sheet(isPresented: $app.isPresentingCleanup, onDismiss: { app.closeCleanup() }) {
            CleanupSheet()
        }
        .sheet(isPresented: $app.isPresentingShortcutsHelp) {
            ShortcutsHelpSheet()
        }
        .sheet(item: $app.claudeSessionPicker) { state in
            ClaudeSessionPickerSheet(state: state)
        }
        .taskConfirmationDialog(app: app, active: !app.isPresentingDecide && !app.isPresentingCleanup
            && app.pendingConfirmation?.isSettingsAdmin != true)
    }

    private var decideHelp: String {
        guard let counts = app.decisionCounts else { return "Decide: team boards" }
        return "Decide: \(DecideSheet.summary(counts)) across all teams (Next Decision \u{21E7}\u{2318}D)"
    }
}
