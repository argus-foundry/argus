import Foundation

/// The account defaults from `GET /api/account-defaults`: the global default
/// plus one entry per configured project.
public struct AccountDefaults: Sendable, Equatable, Decodable {
    public let global: AccountDefault?
    public let projects: [String: AccountDefault]

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        global = try c.decodeIfPresent(AccountDefault.self, forKey: .global)
        projects = try c.decodeIfPresent([String: AccountDefault].self, forKey: .projects) ?? [:]
    }

    enum CodingKeys: String, CodingKey { case global, projects }
}

extension ArgusClient {
    /// `GET /api/account-defaults` — any token.
    public func accountDefaults() async throws -> AccountDefaults {
        try await getDecoding("/api/account-defaults")
    }
}

/// Splits a one-entry-per-line text field into trimmed, non-empty entries.
public enum SettingsLines {
    public static func parse(_ text: String) -> [String] {
        text.split(whereSeparator: \.isNewline)
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty }
    }

    public static func join(_ entries: [String]) -> String {
        entries.joined(separator: "\n")
    }
}

/// The editable state of the Settings project editor.
public struct ProjectDraft: Sendable, Equatable {
    public enum SandboxMode: String, Sendable, CaseIterable { case inherit, on, off }

    public var name: String
    public var path: String
    public var branch: String
    public var backend: String
    public var sandboxMode: SandboxMode
    public var denyRead: String
    public var extraWrite: String
    public var allowAppleEvents: String
    /// The stored project account; "" means none (inherit the global default).
    public var account: String

    /// The project being edited; nil when creating.
    public let original: ProjectConfig?
    public let originalAccount: String

    public var isNew: Bool { original == nil }

    public init(project: ProjectConfig? = nil, account: String = "") {
        original = project
        originalAccount = account
        self.account = account
        name = project?.name ?? ""
        path = project?.path ?? ""
        branch = project?.branch ?? ""
        backend = project?.backend ?? ""
        let sandbox = project?.sandbox
        switch sandbox?.enabled {
        case .some(true): sandboxMode = .on
        case .some(false): sandboxMode = .off
        case .none: sandboxMode = .inherit
        }
        denyRead = SettingsLines.join(sandbox?.denyRead ?? [])
        extraWrite = SettingsLines.join(sandbox?.extraWrite ?? [])
        allowAppleEvents = SettingsLines.join(sandbox?.allowAppleEvents ?? [])
    }

    private var trimmedName: String { name.trimmingCharacters(in: .whitespacesAndNewlines) }

    /// The checks the daemon itself makes (name and path required), plus a
    /// duplicate-name guard on create because the daemon silently overwrites
    /// an existing project there.
    public func validationError(existingNames: [String]) -> String? {
        if trimmedName.isEmpty { return "A project name is required." }
        if path.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return "A path is required." }
        if isNew, existingNames.contains(trimmedName) {
            return "A project named \u{201C}\(trimmedName)\u{201D} already exists."
        }
        return nil
    }

    /// The sandbox override to send; nil clears any override.
    public var sandbox: ProjectSandboxOverride? {
        let deny = SettingsLines.parse(denyRead)
        let write = SettingsLines.parse(extraWrite)
        let events = SettingsLines.parse(allowAppleEvents)
        if sandboxMode == .inherit, deny.isEmpty, write.isEmpty, events.isEmpty { return nil }
        let enabled: Bool? = switch sandboxMode {
        case .inherit: nil
        case .on: true
        case .off: false
        }
        return ProjectSandboxOverride(enabled: enabled, denyRead: deny, extraWrite: write, allowAppleEvents: events)
    }

    /// The POST/PUT body. A PUT replaces the record, so every editable field is
    /// sent; `profile` is left out so the daemon keeps the stored one.
    public var write: ProjectWrite {
        let trimmedPath = path.trimmingCharacters(in: .whitespacesAndNewlines)
        let trimmedBranch = branch.trimmingCharacters(in: .whitespacesAndNewlines)
        var body = ProjectWrite(name: original?.name ?? trimmedName, path: trimmedPath,
                                branch: trimmedBranch.isEmpty ? nil : trimmedBranch,
                                backend: backend.isEmpty ? nil : backend,
                                sandbox: sandbox)
        if let original, trimmedName != original.name { body.newName = trimmedName }
        return body
    }

    /// The name the project has after saving.
    public var savedName: String { trimmedName }

    /// The account write to make after saving: `.some(nil)` clears, `.some(x)`
    /// sets, and nil means the account was not changed.
    public var accountChange: String?? {
        guard account != originalAccount else { return nil }
        return .some(account.isEmpty ? nil : account)
    }
}

/// The editable state of the Settings backend editor. The REST contract has
/// no environment variables, so neither does this; see ``envMappedNames(config:)``.
public struct BackendDraft: Sendable, Equatable {
    public var name: String
    public var command: String
    public var promptFlag: String
    public var model: String
    public let isNew: Bool

    public static let reservedName = "dynamic"

    public init(backend: BackendInfo? = nil) {
        isNew = backend == nil
        name = backend?.name ?? ""
        command = backend?.command ?? ""
        promptFlag = backend?.promptFlag ?? ""
        model = backend?.model ?? ""
    }

    public func validationError(existingNames: [String]) -> String? {
        let n = name.trimmingCharacters(in: .whitespacesAndNewlines)
        if n.isEmpty { return "A backend name is required." }
        if command.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return "A command is required." }
        if n == Self.reservedName { return "\u{201C}\(Self.reservedName)\u{201D} is reserved." }
        if isNew, existingNames.contains(n) { return "A backend named \u{201C}\(n)\u{201D} already exists." }
        return nil
    }

    /// The POST/PUT body; a PUT replaces the definition, so blank optional
    /// fields are omitted to clear them.
    public var write: BackendWrite {
        func opt(_ s: String) -> String? {
            let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
            return t.isEmpty ? nil : t
        }
        return BackendWrite(name: name.trimmingCharacters(in: .whitespacesAndNewlines),
                            command: command.trimmingCharacters(in: .whitespacesAndNewlines),
                            promptFlag: opt(promptFlag), model: opt(model))
    }

    /// Backends the editor lists: everything except the built-in router.
    public static func editable(_ backends: [BackendInfo]) -> [BackendInfo] {
        backends.filter { $0.name != reservedName }
    }

    /// Backends whose `GET /api/config` entry carries a non-empty `EnvVars`
    /// mapping. A PUT cannot carry that mapping and the daemon's write replaces
    /// the whole row, so saving one of these from here would erase it.
    public static func envMappedNames(config: JSONValue) -> Set<String> {
        guard let backends = config["Backends"]?.objectValue else { return [] }
        return Set(backends.compactMap { name, backend in
            guard let env = backend["EnvVars"]?.objectValue, !env.isEmpty else { return nil }
            return name
        })
    }
}

/// The editable state of the Settings account editor.
public struct AccountDraft: Sendable, Equatable {
    public var name: String
    public var label: String
    public var claudeConfigDir: String
    public var codexHome: String
    public let original: ManagedAccount?

    public var isNew: Bool { original == nil }

    public init(account: ManagedAccount? = nil) {
        original = account
        name = account?.name ?? ""
        label = account?.label ?? ""
        claudeConfigDir = account?.claudeConfigDir ?? ""
        codexHome = account?.codexHome ?? ""
    }

    public func validationError() -> String? {
        if isNew, name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return "An account name is required." }
        return nil
    }

    public var create: AccountCreate {
        AccountCreate(name: name.trimmingCharacters(in: .whitespacesAndNewlines), label: label,
                      claudeConfigDir: claudeConfigDir, codexHome: codexHome)
    }

    /// Only the fields that changed; nil when nothing did (the daemon rejects
    /// an empty patch).
    public var patch: AccountPatch? {
        guard let original else { return nil }
        var p = AccountPatch()
        if label != original.label { p.label = label }
        if claudeConfigDir != original.claudeConfigDir { p.claudeConfigDir = claudeConfigDir }
        if codexHome != original.codexHome { p.codexHome = codexHome }
        return p == AccountPatch() ? nil : p
    }
}

extension ManagedAccount {
    /// Label for lists; falls back to the name.
    public var displayLabel: String { label.isEmpty ? name : label }

    /// True when config.toml defines the account, so it is read-only here.
    public var isConfigFileDefined: Bool {
        source.label == "config_file" || source.claudeConfigDir == "config_file" || source.codexHome == "config_file"
    }

    /// One line describing who the account is signed in as.
    public var signInSummary: String {
        var parts: [String] = []
        if supports.claude || isDefault {
            if loggedIn {
                let who = email.flatMap { $0.isEmpty ? nil : $0 } ?? "signed in"
                let extra = [org, plan].compactMap { $0 }.filter { !$0.isEmpty }
                parts.append("Claude: " + (extra.isEmpty ? who : "\(who) (\(extra.joined(separator: ", ")))"))
            } else {
                parts.append("Claude: not signed in")
            }
        }
        if let codexLoggedIn {
            parts.append(codexLoggedIn ? "Codex: signed in" : "Codex: not signed in")
        }
        return parts.joined(separator: " \u{00B7} ")
    }

    /// Five-hour and weekly usage, or nil without a reading.
    public var usageSummary: String? {
        guard let usage else { return nil }
        var parts: [String] = []
        if let p = usage.fiveHourPct { parts.append("5h \(Int(p.rounded()))%") }
        if let p = usage.weeklyPct { parts.append("week \(Int(p.rounded()))%") }
        return parts.isEmpty ? nil : parts.joined(separator: " \u{00B7} ")
    }
}

/// Renders a Settings write failure for inline display.
public enum SettingsAdminError {
    public static func message(_ error: Error) -> String {
        guard let e = error as? ArgusError else { return String(describing: error) }
        if let refs = e.accountReferences {
            var uses: [String] = []
            if !refs.tasks.isEmpty { uses.append("tasks: " + refs.tasks.joined(separator: ", ")) }
            if !refs.projects.isEmpty { uses.append("projects: " + refs.projects.joined(separator: ", ")) }
            if !refs.artifactProjects.isEmpty {
                uses.append("artifact projects: " + refs.artifactProjects.joined(separator: ", "))
            }
            if !refs.tiers.isEmpty { uses.append("routing tiers: " + refs.tiers.joined(separator: ", ")) }
            if refs.isGlobalDefault { uses.append("the global default") }
            if refs.resident { uses.append("the resident agent") }
            if !uses.isEmpty { return "Still in use by " + uses.joined(separator: "; ") + ". Clear those first." }
        }
        switch e {
        case let .http(403, body):
            return body.isEmpty ? "This needs the master API token." : "\(body) (this needs the master API token)"
        case let .http(_, body) where !body.isEmpty:
            struct Envelope: Decodable { let error: String }
            let text = (try? JSONDecoder().decode(Envelope.self, from: Data(body.utf8)))?.error ?? body
            return text.prefix(1).uppercased() + text.dropFirst()
        case let .http(status, _):
            return "The daemon refused the change (HTTP \(status))."
        case let .transport(msg):
            return "Cannot reach the daemon (\(msg))."
        case let .decoding(msg), let .invalidResponse(msg):
            return msg
        case let .tokenUnavailable(path):
            return "No API token at \(path)."
        }
    }
}
