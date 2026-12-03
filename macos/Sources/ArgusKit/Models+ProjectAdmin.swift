import Foundation

/// A project's sandbox override (`projectSandboxOverride`). `enabled` nil means
/// inherit the global setting.
public struct ProjectSandboxOverride: Sendable, Equatable, Codable {
    public var enabled: Bool?
    public var denyRead: [String]
    public var extraWrite: [String]
    /// Bundle IDs; entries that are not valid bundle IDs are silently dropped
    /// by the daemon on write.
    public var allowAppleEvents: [String]

    public init(enabled: Bool? = nil, denyRead: [String] = [], extraWrite: [String] = [],
                allowAppleEvents: [String] = []) {
        self.enabled = enabled
        self.denyRead = denyRead
        self.extraWrite = extraWrite
        self.allowAppleEvents = allowAppleEvents
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        enabled = try c.decodeIfPresent(Bool.self, forKey: .enabled)
        denyRead = try c.decodeIfPresent([String].self, forKey: .denyRead) ?? []
        extraWrite = try c.decodeIfPresent([String].self, forKey: .extraWrite) ?? []
        allowAppleEvents = try c.decodeIfPresent([String].self, forKey: .allowAppleEvents) ?? []
    }

    enum CodingKeys: String, CodingKey {
        case enabled
        case denyRead = "deny_read"
        case extraWrite = "extra_write"
        case allowAppleEvents = "allow_apple_events"
    }
}

/// A project as returned by every project endpoint (`projectJSON`). Unlike
/// ``ProjectInfo`` it carries `profile` and a typed sandbox override.
public struct ProjectConfig: Sendable, Equatable, Identifiable, Decodable {
    public let name: String
    public let path: String
    public let branch: String
    public let backend: String
    /// Diligence profile name; "" for none.
    public let profile: String
    /// nil when the project has no sandbox override at all.
    public let sandbox: ProjectSandboxOverride?

    public var id: String { name }

    public init(name: String, path: String, branch: String = "", backend: String = "",
                profile: String = "", sandbox: ProjectSandboxOverride? = nil) {
        self.name = name
        self.path = path
        self.branch = branch
        self.backend = backend
        self.profile = profile
        self.sandbox = sandbox
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decode(String.self, forKey: .name)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        backend = try c.decodeIfPresent(String.self, forKey: .backend) ?? ""
        profile = try c.decodeIfPresent(String.self, forKey: .profile) ?? ""
        sandbox = try c.decodeIfPresent(ProjectSandboxOverride.self, forKey: .sandbox)
    }

    enum CodingKeys: String, CodingKey { case name, path, branch, backend, profile, sandbox }
}

/// The body of `POST /api/projects` and `PUT /api/projects/{name}`.
///
/// A PUT replaces the whole record: an omitted `branch`, `backend` or `sandbox`
/// is cleared, so send the current values for anything that should stay. Only
/// `profile` is preserved when omitted (nil); pass "" to clear it.
public struct ProjectWrite: Sendable, Equatable, Encodable {
    public var name: String
    public var path: String
    public var branch: String?
    public var backend: String?
    public var profile: String?
    public var sandbox: ProjectSandboxOverride?
    /// PUT only: renames the project (409 when the new name exists).
    public var newName: String?

    public init(name: String, path: String, branch: String? = nil, backend: String? = nil,
                profile: String? = nil, sandbox: ProjectSandboxOverride? = nil, newName: String? = nil) {
        self.name = name
        self.path = path
        self.branch = branch
        self.backend = backend
        self.profile = profile
        self.sandbox = sandbox
        self.newName = newName
    }

    enum CodingKeys: String, CodingKey {
        case name, path, branch, backend, profile, sandbox
        case newName = "new_name"
    }
}

/// The body of `POST /api/backends` and `PUT /api/backends/{name}`. A PUT
/// replaces the whole definition (an omitted `model` or `promptFlag` clears it).
public struct BackendWrite: Sendable, Equatable, Encodable {
    public var name: String
    public var command: String
    public var promptFlag: String?
    public var model: String?

    public init(name: String, command: String, promptFlag: String? = nil, model: String? = nil) {
        self.name = name
        self.command = command
        self.promptFlag = promptFlag
        self.model = model
    }

    enum CodingKeys: String, CodingKey {
        case name, command, model
        case promptFlag = "prompt_flag"
    }
}

/// Where each editable field of an account comes from: `builtin`, `database`
/// or `config_file` (`accountSourceJSON`).
public struct AccountSource: Sendable, Equatable, Decodable {
    public let label: String
    public let claudeConfigDir: String
    public let codexHome: String

    public init(label: String = "", claudeConfigDir: String = "", codexHome: String = "") {
        self.label = label
        self.claudeConfigDir = claudeConfigDir
        self.codexHome = codexHome
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        claudeConfigDir = try c.decodeIfPresent(String.self, forKey: .claudeConfigDir) ?? ""
        codexHome = try c.decodeIfPresent(String.self, forKey: .codexHome) ?? ""
    }

    enum CodingKeys: String, CodingKey {
        case label
        case claudeConfigDir = "claude_config_dir"
        case codexHome = "codex_home"
    }
}

/// An account with its edit metadata (`accountJSON` in full). Superset of
/// ``Account``, which omits `source`, `editable`, `codexLoggedIn` and `usage`.
public struct ManagedAccount: Sendable, Equatable, Identifiable, Decodable {
    public let name: String
    public let label: String
    public let claudeConfigDir: String
    public let codexHome: String
    public let supports: AccountSupports
    public let isDefault: Bool
    public let loggedIn: Bool
    public let email: String?
    public let org: String?
    public let plan: String?
    /// nil when unknown or the account has no Codex home.
    public let codexLoggedIn: Bool?
    public let source: AccountSource
    /// False for the built-in default and any account defined in config.toml.
    public let editable: Bool
    /// nil without a live reading. Only present on the list response.
    public let usage: UsageWindows?

    public var id: String { name }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decode(String.self, forKey: .name)
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        claudeConfigDir = try c.decodeIfPresent(String.self, forKey: .claudeConfigDir) ?? ""
        codexHome = try c.decodeIfPresent(String.self, forKey: .codexHome) ?? ""
        supports = try c.decodeIfPresent(AccountSupports.self, forKey: .supports) ?? AccountSupports()
        isDefault = try c.decodeIfPresent(Bool.self, forKey: .isDefault) ?? false
        loggedIn = try c.decodeIfPresent(Bool.self, forKey: .loggedIn) ?? false
        email = try c.decodeIfPresent(String.self, forKey: .email)
        org = try c.decodeIfPresent(String.self, forKey: .org)
        plan = try c.decodeIfPresent(String.self, forKey: .plan)
        codexLoggedIn = try c.decodeIfPresent(Bool.self, forKey: .codexLoggedIn)
        source = try c.decodeIfPresent(AccountSource.self, forKey: .source) ?? AccountSource()
        editable = try c.decodeIfPresent(Bool.self, forKey: .editable) ?? false
        usage = try c.decodeIfPresent(UsageWindows.self, forKey: .usage)
    }

    enum CodingKeys: String, CodingKey {
        case name, label, supports, email, org, plan, source, editable, usage
        case claudeConfigDir = "claude_config_dir"
        case codexHome = "codex_home"
        case isDefault = "is_default"
        case loggedIn = "logged_in"
        case codexLoggedIn = "codex_logged_in"
    }
}

/// The body of `POST /api/accounts`. At least one of the two directories is
/// needed for the account to run anything.
public struct AccountCreate: Sendable, Equatable, Encodable {
    public var name: String
    public var label: String
    public var claudeConfigDir: String
    public var codexHome: String

    public init(name: String, label: String = "", claudeConfigDir: String = "", codexHome: String = "") {
        self.name = name
        self.label = label
        self.claudeConfigDir = claudeConfigDir
        self.codexHome = codexHome
    }

    enum CodingKeys: String, CodingKey {
        case name, label
        case claudeConfigDir = "claude_config_dir"
        case codexHome = "codex_home"
    }
}

/// The body of `PATCH /api/accounts/{name}`: only non-nil fields change, and ""
/// clears a field. All-nil is a 400.
public struct AccountPatch: Sendable, Equatable, Encodable {
    public var label: String?
    public var claudeConfigDir: String?
    public var codexHome: String?

    public init(label: String? = nil, claudeConfigDir: String? = nil, codexHome: String? = nil) {
        self.label = label
        self.claudeConfigDir = claudeConfigDir
        self.codexHome = codexHome
    }

    enum CodingKeys: String, CodingKey {
        case label
        case claudeConfigDir = "claude_config_dir"
        case codexHome = "codex_home"
    }
}

/// What still points at an account; the 409 body of `DELETE /api/accounts/{name}`.
public struct AccountReferences: Sendable, Equatable, Decodable {
    public let artifactProjects: [String]
    public let resident: Bool
    public let tasks: [String]
    public let isGlobalDefault: Bool
    public let projects: [String]
    public let tiers: [String]

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        artifactProjects = try c.decodeIfPresent([String].self, forKey: .artifactProjects) ?? []
        resident = try c.decodeIfPresent(Bool.self, forKey: .resident) ?? false
        tasks = try c.decodeIfPresent([String].self, forKey: .tasks) ?? []
        isGlobalDefault = try c.decodeIfPresent(Bool.self, forKey: .isGlobalDefault) ?? false
        projects = try c.decodeIfPresent([String].self, forKey: .projects) ?? []
        tiers = try c.decodeIfPresent([String].self, forKey: .tiers) ?? []
    }

    enum CodingKeys: String, CodingKey {
        case resident, tasks, projects, tiers
        case artifactProjects = "artifact_projects"
        case isGlobalDefault = "default"
    }
}

extension ArgusError {
    /// The blocking references of a refused account delete (409); nil for any
    /// other error.
    public var accountReferences: AccountReferences? {
        guard case let .http(status, body) = self, status == 409 else { return nil }
        struct Envelope: Decodable { let references: AccountReferences? }
        return (try? JSONDecoder().decode(Envelope.self, from: Data(body.utf8)))?.references
    }
}

/// The stored selection and resolved default for a project's account
/// (`accountDefaultJSON`).
public struct AccountDefault: Sendable, Equatable, Decodable {
    /// The stored choice; nil when none is set.
    public let explicit: String?
    /// The account a new task resolves to.
    public let effective: String
    /// `config_file` | `database` | `builtin` | `inherited`.
    public let source: String
    /// False when config.toml defines it.
    public let editable: Bool

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        explicit = try c.decodeIfPresent(String.self, forKey: .explicit)
        effective = try c.decodeIfPresent(String.self, forKey: .effective) ?? ""
        source = try c.decodeIfPresent(String.self, forKey: .source) ?? ""
        editable = try c.decodeIfPresent(Bool.self, forKey: .editable) ?? false
    }

    enum CodingKeys: String, CodingKey { case explicit, effective, source, editable }
}
