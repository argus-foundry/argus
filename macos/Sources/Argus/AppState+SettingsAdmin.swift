import ArgusKit
import Foundation
import os

/// Project, backend and account management for the Settings window.
extension AppState {
    private static let adminLog = Logger(subsystem: "argus.mac", category: "settings-admin")

    func projectConfigs() async throws -> [ProjectConfig] {
        try await withClient { try await $0.projectConfigs() }
    }

    func accountDefaults() async throws -> AccountDefaults {
        try await withClient { try await $0.accountDefaults() }
    }

    func backendList() async throws -> [BackendInfo] {
        try await withClient { try await $0.backends() }
    }

    func backendEnvMappedNames() async throws -> Set<String> {
        do {
            let names = try await withClient { BackendDraft.envMappedNames(config: try await $0.config()) }
            Self.adminLog.info("[settings] backend env mapping check ok: \(names.count) locked")
            return names
        } catch {
            Self.adminLog.error("[settings] backend env mapping check failed: \(String(describing: error), privacy: .public)")
            throw error
        }
    }

    func managedAccounts() async throws -> [ManagedAccount] {
        try await withClient { try await $0.managedAccounts() }
    }

    /// The project write landed but the account default did not.
    struct ProjectAccountError: Error {
        let saved: ProjectConfig
        let underlying: Error
    }

    /// Creates or updates a project, then applies a changed account default.
    func saveProject(_ draft: ProjectDraft) async throws {
        let label = draft.isNew ? "create" : "update"
        let name = draft.savedName
        let saved: ProjectConfig
        do {
            saved = try await withClient { client in
                if let original = draft.original {
                    return try await client.updateProject(name: original.name, draft.write)
                }
                return try await client.createProject(draft.write)
            }
            Self.adminLog.info("[settings] project \(label, privacy: .public) \(name, privacy: .public) ok")
        } catch {
            Self.adminLog.error("[settings] project \(label, privacy: .public) \(name, privacy: .public) failed: \(String(describing: error), privacy: .public)")
            throw error
        }
        if let change = draft.accountChange {
            do {
                try await withClient { try await $0.setProjectAccount(project: saved.name, account: change) }
                Self.adminLog.info("[settings] project \(saved.name, privacy: .public) account set ok")
            } catch {
                Self.adminLog.error("[settings] project \(saved.name, privacy: .public) account set failed: \(String(describing: error), privacy: .public)")
                await settingsAdminDidChange()
                throw ProjectAccountError(saved: saved, underlying: error)
            }
        }
        await settingsAdminDidChange()
    }

    func saveBackend(_ draft: BackendDraft) async throws {
        let label = draft.isNew ? "create" : "update"
        let name = draft.write.name
        do {
            try await withClient { client in
                if draft.isNew {
                    try await client.createBackend(draft.write)
                } else {
                    try await client.updateBackend(name: name, draft.write)
                }
            }
            Self.adminLog.info("[settings] backend \(label, privacy: .public) \(name, privacy: .public) ok")
        } catch {
            Self.adminLog.error("[settings] backend \(label, privacy: .public) \(name, privacy: .public) failed: \(String(describing: error), privacy: .public)")
            throw error
        }
        await settingsAdminDidChange()
    }

    func saveAccount(_ draft: AccountDraft) async throws {
        let label = draft.isNew ? "create" : "update"
        let name = draft.isNew ? draft.create.name : draft.name
        do {
            try await withClient { client in
                if draft.isNew {
                    try await client.createAccount(draft.create)
                } else if let patch = draft.patch {
                    try await client.updateAccount(name: name, patch)
                }
            }
            Self.adminLog.info("[settings] account \(label, privacy: .public) \(name, privacy: .public) ok")
        } catch {
            Self.adminLog.error("[settings] account \(label, privacy: .public) \(name, privacy: .public) failed: \(String(describing: error), privacy: .public)")
            throw error
        }
        await settingsAdminDidChange()
    }

    func requestDeleteProject(_ name: String) {
        settingsAdminError = nil
        pendingConfirmation = .deleteProject(name)
    }

    func requestDeleteBackend(_ name: String) {
        settingsAdminError = nil
        pendingConfirmation = .deleteBackend(name)
    }

    func requestDeleteAccount(_ name: String) {
        settingsAdminError = nil
        pendingConfirmation = .deleteAccount(name)
    }

    func deleteProject(_ name: String) async {
        await adminDelete("project", name) { try await $0.deleteProject(name: name) }
    }

    func deleteBackend(_ name: String) async {
        await adminDelete("backend", name) { try await $0.deleteBackend(name: name) }
    }

    func deleteAccount(_ name: String) async {
        await adminDelete("account", name) { try await $0.deleteAccount(name: name) }
    }

    private func adminDelete(_ kind: String, _ name: String,
                             _ body: (ArgusClient) async throws -> Void) async {
        do {
            try await withClient(body)
            settingsAdminError = nil
            Self.adminLog.info("[settings] \(kind, privacy: .public) delete \(name, privacy: .public) ok")
        } catch {
            settingsAdminError = "Could not delete \(kind) \u{201C}\(name)\u{201D}: \(SettingsAdminError.message(error))"
            Self.adminLog.error("[settings] \(kind, privacy: .public) delete \(name, privacy: .public) failed: \(String(describing: error), privacy: .public)")
        }
        await settingsAdminDidChange()
    }
}
