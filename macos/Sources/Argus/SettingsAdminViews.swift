import ArgusKit
import SwiftUI

private let adminPaneSize = CGSize(width: 640, height: 460)

/// Shared chrome for a Settings list pane: title, error line, list, and an add/remove/edit bar.
private struct AdminPane<Content: View>: View {
    @Environment(AppState.self) private var app
    let title: String
    let note: String
    let loadError: String?
    let isLoading: Bool
    let canEdit: Bool
    let canDelete: Bool
    let onAdd: () -> Void
    let onEdit: () -> Void
    let onDelete: () -> Void
    let onRefresh: () -> Void
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text(title).font(.headline)
                if isLoading { ProgressView().controlSize(.small) }
                Spacer()
                Button(action: onRefresh) { Label("Refresh", systemImage: "arrow.clockwise") }
            }
            Text(note).font(.caption).foregroundStyle(.secondary)
            if let loadError {
                Text(loadError).font(.callout).foregroundStyle(.red).textSelection(.enabled)
            }
            if let error = app.settingsAdminError {
                HStack(alignment: .top) {
                    Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.red)
                    Text(error).font(.callout).textSelection(.enabled)
                    Spacer()
                    Button { app.settingsAdminError = nil } label: {
                        Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                }
            }
            content()
            HStack(spacing: 6) {
                Button(action: onAdd) { Image(systemName: "plus") }
                    .help("Add")
                Button(action: onDelete) { Image(systemName: "minus") }
                    .help("Delete")
                    .disabled(!canDelete)
                Spacer()
                Button("Edit\u{2026}", action: onEdit).disabled(!canEdit)
            }
        }
        .padding()
        .frame(width: adminPaneSize.width, height: adminPaneSize.height)
    }
}

/// The error line and Cancel/Save buttons at the foot of every editor sheet.
private struct EditorFooter: View {
    let error: String?
    let isSaving: Bool
    let canSave: Bool
    let onCancel: () -> Void
    let onSave: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let error {
                Text(error).font(.callout).foregroundStyle(.red).textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
            }
            HStack {
                if isSaving { ProgressView().controlSize(.small) }
                Spacer()
                Button("Cancel", role: .cancel, action: onCancel).keyboardShortcut(.cancelAction)
                Button("Save", action: onSave)
                    .keyboardShortcut(.defaultAction)
                    .disabled(!canSave || isSaving)
            }
        }
    }
}

/// A labeled multi-line field holding one entry per line.
private struct LinesField: View {
    let title: String
    @Binding var text: String

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title).font(.caption).foregroundStyle(.secondary)
            TextEditor(text: $text)
                .font(.system(.body, design: .monospaced))
                .frame(height: 54)
                .overlay(RoundedRectangle(cornerRadius: 4).strokeBorder(.quaternary))
        }
    }
}

// MARK: - Projects

private struct ProjectEditorItem: Identifiable {
    let id = UUID()
    let draft: ProjectDraft
    let accountEditable: Bool
}

struct ProjectsSettingsTab: View {
    @Environment(AppState.self) private var app
    @State private var projects: [ProjectConfig] = []
    @State private var defaults: AccountDefaults?
    @State private var accountNames: [String] = []
    @State private var backendNames: [String] = []
    @State private var loadError: String?
    @State private var isLoading = false
    @State private var selection: String?
    @State private var editing: ProjectEditorItem?

    var body: some View {
        AdminPane(title: "Projects",
                  note: "Repositories Argus creates tasks in. Projects defined in config.toml are read-only; the daemon refuses changes to them.",
                  loadError: loadError, isLoading: isLoading,
                  canEdit: selected != nil, canDelete: selected != nil,
                  onAdd: { open(nil) }, onEdit: { open(selected) },
                  onDelete: { if let selected { app.requestDeleteProject(selected.name) } },
                  onRefresh: { _Concurrency.Task { await load() } }) {
            List(selection: $selection) {
                ForEach(projects) { p in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(p.name).fontWeight(.medium)
                        Text(p.path).font(.caption).foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle)
                        Text(summary(p)).font(.caption).foregroundStyle(.secondary)
                    }
                    .tag(p.name)
                }
            }
            .contextMenu(forSelectionType: String.self) { names in
                if let name = names.first {
                    Button("Edit\u{2026}") { open(projects.first { $0.name == name }) }
                    Button("Delete\u{2026}", role: .destructive) { app.requestDeleteProject(name) }
                }
            } primaryAction: { names in
                if let name = names.first { open(projects.first { $0.name == name }) }
            }
            .overlay {
                if projects.isEmpty && !isLoading && loadError == nil {
                    Text("No projects configured.").foregroundStyle(.secondary)
                }
            }
        }
        .task(id: app.settingsAdminRevision) { await load() }
        .sheet(item: $editing) { item in
            ProjectEditorSheet(draft: item.draft, accountEditable: item.accountEditable,
                               existingNames: projects.map(\.name), backendNames: backendNames,
                               accountNames: accountNames,
                               globalDefault: defaults?.global?.effective ?? "default")
        }
    }

    private var selected: ProjectConfig? { projects.first { $0.name == selection } }

    private func summary(_ p: ProjectConfig) -> String {
        let sandbox: String = switch p.sandbox?.enabled {
        case .some(true): "sandbox on"
        case .some(false): "sandbox off"
        case .none: "sandbox inherited"
        }
        var parts = [p.branch.isEmpty ? "default branch" : p.branch,
                     p.backend.isEmpty ? "default backend" : p.backend, sandbox]
        if let d = defaults?.projects[p.name] {
            parts.append("account \(d.explicit ?? "inherited (\(d.effective))")")
        }
        return parts.joined(separator: " \u{00B7} ")
    }

    private func open(_ project: ProjectConfig?) {
        let stored = project.flatMap { defaults?.projects[$0.name] }
        editing = ProjectEditorItem(draft: ProjectDraft(project: project, account: stored?.explicit ?? ""),
                                    accountEditable: stored?.editable ?? true)
    }

    private func load() async {
        isLoading = true
        defer { isLoading = false }
        do {
            projects = try await app.projectConfigs()
            loadError = nil
        } catch {
            loadError = "Could not load projects: \(SettingsAdminError.message(error))"
        }
        defaults = try? await app.accountDefaults()
        accountNames = ((try? await app.managedAccounts()) ?? []).map(\.name)
        backendNames = ((try? await app.backendList()) ?? []).map(\.name)
        if let selection, !projects.contains(where: { $0.name == selection }) { self.selection = nil }
    }
}

private struct ProjectEditorSheet: View {
    @Environment(AppState.self) private var app
    @Environment(\.dismiss) private var dismiss
    @State var draft: ProjectDraft
    let accountEditable: Bool
    let existingNames: [String]
    let backendNames: [String]
    let accountNames: [String]
    let globalDefault: String
    @State private var error: String?
    @State private var isSaving = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(draft.isNew ? "New Project" : "Edit \u{201C}\(draft.original?.name ?? "")\u{201D}").font(.headline)
            Form {
                TextField("Name", text: $draft.name)
                TextField("Path", text: $draft.path, prompt: Text("/path/to/repository"))
                TextField("Branch", text: $draft.branch, prompt: Text("Repository default"))
                Picker("Default backend", selection: $draft.backend) {
                    Text("Daemon default").tag("")
                    ForEach(pickerValues(backendNames, current: draft.backend), id: \.self) { Text($0).tag($0) }
                }
                Picker("Account", selection: $draft.account) {
                    Text("Global default (\(globalDefault))").tag("")
                    ForEach(pickerValues(accountNames, current: draft.account), id: \.self) { Text($0).tag($0) }
                }
                .disabled(!accountEditable)
                if !accountEditable {
                    Text("This project's account is set in config.toml.").font(.caption).foregroundStyle(.secondary)
                }
                Picker("Sandbox", selection: $draft.sandboxMode) {
                    Text("Inherit").tag(ProjectDraft.SandboxMode.inherit)
                    Text("On").tag(ProjectDraft.SandboxMode.on)
                    Text("Off").tag(ProjectDraft.SandboxMode.off)
                }
                .pickerStyle(.segmented)
                LinesField(title: "Deny read (one path per line)", text: $draft.denyRead)
                LinesField(title: "Extra write (one path per line)", text: $draft.extraWrite)
                LinesField(title: "Allow Apple Events (one bundle ID per line)", text: $draft.allowAppleEvents)
            }
            .formStyle(.grouped)
            EditorFooter(error: error, isSaving: isSaving, canSave: true,
                         onCancel: { dismiss() }, onSave: save)
        }
        .padding()
        .frame(width: 560, height: 620)
    }

    private func pickerValues(_ names: [String], current: String) -> [String] {
        current.isEmpty || names.contains(current) ? names : names + [current]
    }

    private func save() {
        if let message = draft.validationError(existingNames: existingNames) {
            error = message
            return
        }
        isSaving = true
        error = nil
        _Concurrency.Task {
            defer { isSaving = false }
            do {
                try await app.saveProject(draft)
                dismiss()
            } catch let failure as AppState.ProjectAccountError {
                let account = draft.account
                draft = ProjectDraft(project: failure.saved, account: draft.originalAccount)
                draft.account = account
                error = "The project was saved, but its account was not: \(SettingsAdminError.message(failure.underlying))"
            } catch {
                self.error = SettingsAdminError.message(error)
            }
        }
    }
}

// MARK: - Backends

private struct BackendEditorItem: Identifiable {
    let id = UUID()
    let draft: BackendDraft
}

struct BackendsSettingsTab: View {
    @Environment(AppState.self) private var app
    @State private var backends: [BackendInfo] = []
    @State private var loadError: String?
    @State private var isLoading = false
    @State private var selection: String?
    @State private var editing: BackendEditorItem?
    /// nil until the config snapshot loads; editing stays off until then.
    @State private var envMapped: Set<String>?

    var body: some View {
        AdminPane(title: "Backends",
                  note: "Command templates for agent CLIs. Editing needs the master API token. Saving here would erase a backend's environment variables, so backends that have them are edited in the TUI or config.toml.",
                  loadError: loadError, isLoading: isLoading,
                  canEdit: selected.map(canEdit) ?? false, canDelete: selected != nil,
                  onAdd: { editing = BackendEditorItem(draft: BackendDraft()) },
                  onEdit: { if let selected, canEdit(selected) { editing = BackendEditorItem(draft: BackendDraft(backend: selected)) } },
                  onDelete: { if let selected { app.requestDeleteBackend(selected.name) } },
                  onRefresh: { _Concurrency.Task { await load() } }) {
            List(selection: $selection) {
                ForEach(backends, id: \.name) { b in
                    VStack(alignment: .leading, spacing: 2) {
                        HStack {
                            Text(b.name).fontWeight(.medium)
                            if b.name == app.defaultBackendName {
                                Text("default").font(.caption2).foregroundStyle(.secondary)
                                    .padding(.horizontal, 4)
                                    .background(.quaternary, in: Capsule())
                            }
                            if let kind = b.kind, !kind.isEmpty {
                                Text(kind).font(.caption).foregroundStyle(.secondary)
                            }
                            if envMapped?.contains(b.name) == true {
                                Text("env vars").font(.caption2).foregroundStyle(.secondary)
                                    .padding(.horizontal, 4)
                                    .background(.quaternary, in: Capsule())
                                    .help("Has environment variables; edit it in the TUI or config.toml")
                            }
                        }
                        Text(b.command).font(.system(.caption, design: .monospaced))
                            .foregroundStyle(.secondary).lineLimit(1).truncationMode(.tail)
                        if let detail = detail(b) {
                            Text(detail).font(.caption).foregroundStyle(.secondary)
                        }
                    }
                    .tag(b.name)
                }
            }
            .contextMenu(forSelectionType: String.self) { names in
                if let b = backends.first(where: { $0.name == names.first }) {
                    Button("Edit\u{2026}") { editing = BackendEditorItem(draft: BackendDraft(backend: b)) }
                        .disabled(!canEdit(b))
                    Button("Delete\u{2026}", role: .destructive) { app.requestDeleteBackend(b.name) }
                }
            } primaryAction: { names in
                if let b = backends.first(where: { $0.name == names.first }), canEdit(b) {
                    editing = BackendEditorItem(draft: BackendDraft(backend: b))
                }
            }
            .overlay {
                if backends.isEmpty && !isLoading && loadError == nil {
                    Text("No backends configured.").foregroundStyle(.secondary)
                }
            }
        }
        .task(id: app.settingsAdminRevision) { await load() }
        .sheet(item: $editing) { item in
            BackendEditorSheet(draft: item.draft, existingNames: backends.map(\.name))
        }
    }

    private var selected: BackendInfo? { backends.first { $0.name == selection } }

    private func canEdit(_ b: BackendInfo) -> Bool {
        envMapped.map { !$0.contains(b.name) } ?? false
    }

    private func detail(_ b: BackendInfo) -> String? {
        var parts: [String] = []
        if let flag = b.promptFlag, !flag.isEmpty { parts.append("prompt flag \(flag)") }
        if let model = b.model, !model.isEmpty { parts.append("model \(model)") }
        return parts.isEmpty ? nil : parts.joined(separator: " \u{00B7} ")
    }

    private func load() async {
        isLoading = true
        defer { isLoading = false }
        do {
            backends = BackendDraft.editable(try await app.backendList())
            loadError = nil
        } catch {
            loadError = "Could not load backends: \(SettingsAdminError.message(error))"
        }
        do {
            envMapped = try await app.backendEnvMappedNames()
        } catch {
            envMapped = nil
            if loadError == nil {
                loadError = "Could not check backend environment variables, so editing is off: \(SettingsAdminError.message(error))"
            }
        }
        if let selection, !backends.contains(where: { $0.name == selection }) { self.selection = nil }
    }
}

private struct BackendEditorSheet: View {
    @Environment(AppState.self) private var app
    @Environment(\.dismiss) private var dismiss
    @State var draft: BackendDraft
    let existingNames: [String]
    @State private var error: String?
    @State private var isSaving = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(draft.isNew ? "New Backend" : "Edit \u{201C}\(draft.name)\u{201D}").font(.headline)
            Form {
                TextField("Name", text: $draft.name).disabled(!draft.isNew)
                TextField("Command", text: $draft.command, prompt: Text("claude --dangerously-skip-permissions"))
                    .font(.system(.body, design: .monospaced))
                TextField("Prompt flag", text: $draft.promptFlag, prompt: Text("Optional"))
                TextField("Default model", text: $draft.model, prompt: Text("Optional"))
            }
            .formStyle(.grouped)
            Text("A backend runs as a shell command on this Mac whenever a task starts.")
                .font(.caption).foregroundStyle(.secondary)
            EditorFooter(error: error, isSaving: isSaving, canSave: true,
                         onCancel: { dismiss() }, onSave: save)
        }
        .padding()
        .frame(width: 520, height: 360)
    }

    private func save() {
        if let message = draft.validationError(existingNames: existingNames) {
            error = message
            return
        }
        isSaving = true
        error = nil
        _Concurrency.Task {
            defer { isSaving = false }
            do {
                try await app.saveBackend(draft)
                dismiss()
            } catch {
                self.error = SettingsAdminError.message(error)
            }
        }
    }
}

// MARK: - Accounts

private struct AccountEditorItem: Identifiable {
    let id = UUID()
    let draft: AccountDraft
}

struct AccountsSettingsTab: View {
    @Environment(AppState.self) private var app
    @State private var accounts: [ManagedAccount] = []
    @State private var loadError: String?
    @State private var isLoading = false
    @State private var selection: String?
    @State private var editing: AccountEditorItem?

    var body: some View {
        AdminPane(title: "Accounts",
                  note: "Claude and Codex logins tasks can run under. Editing needs the master API token. Accounts from config.toml and the built-in default are read-only.",
                  loadError: loadError, isLoading: isLoading,
                  canEdit: selected?.editable == true, canDelete: selected?.editable == true,
                  onAdd: { editing = AccountEditorItem(draft: AccountDraft()) },
                  onEdit: { if let selected, selected.editable { edit(selected) } },
                  onDelete: { if let selected, selected.editable { app.requestDeleteAccount(selected.name) } },
                  onRefresh: { _Concurrency.Task { await load() } }) {
            List(selection: $selection) {
                ForEach(accounts) { a in
                    AccountRow(account: a).tag(a.name)
                }
            }
            .contextMenu(forSelectionType: String.self) { names in
                if let a = accounts.first(where: { $0.name == names.first }) {
                    Button("Edit\u{2026}") { edit(a) }.disabled(!a.editable)
                    Button("Delete\u{2026}", role: .destructive) { app.requestDeleteAccount(a.name) }
                        .disabled(!a.editable)
                }
            } primaryAction: { names in
                if let a = accounts.first(where: { $0.name == names.first }), a.editable { edit(a) }
            }
        }
        .task(id: app.settingsAdminRevision) { await load() }
        .sheet(item: $editing) { item in AccountEditorSheet(draft: item.draft) }
    }

    private var selected: ManagedAccount? { accounts.first { $0.name == selection } }

    private func edit(_ account: ManagedAccount) {
        editing = AccountEditorItem(draft: AccountDraft(account: account))
    }

    private func load() async {
        isLoading = true
        defer { isLoading = false }
        do {
            accounts = try await app.managedAccounts()
            loadError = nil
        } catch {
            loadError = "Could not load accounts: \(SettingsAdminError.message(error))"
        }
        if let selection, !accounts.contains(where: { $0.name == selection }) { self.selection = nil }
    }
}

private struct AccountRow: View {
    let account: ManagedAccount

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 6) {
                Text(account.displayLabel).fontWeight(.medium)
                if account.displayLabel != account.name {
                    Text(account.name).font(.caption).foregroundStyle(.secondary)
                }
                if let tag {
                    Text(tag).font(.caption2).foregroundStyle(.secondary)
                        .padding(.horizontal, 4)
                        .background(.quaternary, in: Capsule())
                }
                Spacer()
                if let usage = account.usageSummary {
                    Text(usage).font(.caption).monospacedDigit().foregroundStyle(.secondary)
                }
            }
            if !account.signInSummary.isEmpty {
                Text(account.signInSummary).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            }
            let dirs = [account.claudeConfigDir, account.codexHome].filter { !$0.isEmpty }
            if !dirs.isEmpty {
                Text(dirs.joined(separator: " \u{00B7} ")).font(.caption).foregroundStyle(.tertiary)
                    .lineLimit(1).truncationMode(.middle)
            }
        }
    }

    private var tag: String? {
        if account.name == "default" { return "built-in" }
        if account.isConfigFileDefined { return "config.toml" }
        return nil
    }
}

private struct AccountEditorSheet: View {
    @Environment(AppState.self) private var app
    @Environment(\.dismiss) private var dismiss
    @State var draft: AccountDraft
    @State private var error: String?
    @State private var isSaving = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(draft.isNew ? "New Account" : "Edit \u{201C}\(draft.name)\u{201D}").font(.headline)
            Form {
                TextField("Name", text: $draft.name).disabled(!draft.isNew)
                TextField("Label", text: $draft.label, prompt: Text("Optional"))
                TextField("Claude config directory", text: $draft.claudeConfigDir, prompt: Text("~/.claude-work"))
                TextField("Codex home", text: $draft.codexHome, prompt: Text("~/.codex-work"))
            }
            .formStyle(.grouped)
            Text("Sign in by running the tool with that directory; Argus never stores credentials.")
                .font(.caption).foregroundStyle(.secondary)
            EditorFooter(error: error, isSaving: isSaving, canSave: draft.isNew || draft.patch != nil,
                         onCancel: { dismiss() }, onSave: save)
        }
        .padding()
        .frame(width: 520, height: 340)
    }

    private func save() {
        if let message = draft.validationError() {
            error = message
            return
        }
        isSaving = true
        error = nil
        _Concurrency.Task {
            defer { isSaving = false }
            do {
                try await app.saveAccount(draft)
                dismiss()
            } catch {
                self.error = SettingsAdminError.message(error)
            }
        }
    }
}
