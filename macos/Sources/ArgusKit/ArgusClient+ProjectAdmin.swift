import Foundation

extension ArgusClient {
    private struct ProjectsEnvelope: Decodable { let projects: [ProjectConfig] }
    private struct DeletedResponse: Decodable { let deleted: String }

    private struct AccountSelection: Encodable {
        let account: String?
        // The daemon treats a missing key as an error and an explicit null as
        // "clear", so nil must be written out.
        func encode(to encoder: Encoder) throws {
            var c = encoder.container(keyedBy: CodingKeys.self)
            if let account { try c.encode(account, forKey: .account) } else { try c.encodeNil(forKey: .account) }
        }
        enum CodingKeys: String, CodingKey { case account }
    }

    // MARK: - Projects (any token)

    /// `GET /api/projects/full` with the typed model (adds `profile` and a typed
    /// sandbox over ``projects()``). Sorted by name.
    public func projectConfigs() async throws -> [ProjectConfig] {
        let env: ProjectsEnvelope = try await getDecoding("/api/projects/full")
        return env.projects
    }

    /// `POST /api/projects` — 201 with the stored project. `name` and `path`
    /// are required (400), as are valid `extra_write` paths and a known
    /// `profile`; 409 when config.toml defines the project. Posting an existing
    /// name overwrites it rather than conflicting.
    @discardableResult
    public func createProject(_ project: ProjectWrite) async throws -> ProjectConfig {
        try await sendDecoding("POST", "/api/projects", body: project)
    }

    /// `PUT /api/projects/{name}` — replaces the record (see ``ProjectWrite``).
    /// 404 when unknown; 409 when config.toml defines it or `newName` exists.
    @discardableResult
    public func updateProject(name: String, _ project: ProjectWrite) async throws -> ProjectConfig {
        try await sendDecoding("PUT", "/api/projects/\(pc(name))", body: project)
    }

    /// `DELETE /api/projects/{name}` — returns the deleted name. Unlike the
    /// other writes it does not 404 for an unknown name and does not check
    /// config.toml. Destructive: confirm first.
    @discardableResult
    public func deleteProject(name: String) async throws -> String {
        let resp: DeletedResponse = try await sendDecoding("DELETE", "/api/projects/\(pc(name))")
        return resp.deleted
    }

    /// `PUT /api/projects/{name}/account` — sets (or, with nil, clears) the
    /// project's default account. 404 unknown project, 400 unknown or invalid
    /// account, 409 when config.toml defines it.
    @discardableResult
    public func setProjectAccount(project: String, account: String?) async throws -> AccountDefault {
        try await sendDecoding("PUT", "/api/projects/\(pc(project))/account", body: AccountSelection(account: account))
    }

    // MARK: - Backends (master token only)

    /// `POST /api/backends` — 201 with the stored backend. Master token only
    /// (403): a backend is a command template. `name` and `command` are
    /// required and `dynamic` is reserved (400). Posting an existing name
    /// overwrites it.
    @discardableResult
    public func createBackend(_ backend: BackendWrite) async throws -> BackendInfo {
        try await sendDecoding("POST", "/api/backends", body: backend)
    }

    /// `PUT /api/backends/{name}` — replaces the definition. Master token only.
    /// The body's `name` is ignored in favor of the path.
    @discardableResult
    public func updateBackend(name: String, _ backend: BackendWrite) async throws -> BackendInfo {
        try await sendDecoding("PUT", "/api/backends/\(pc(name))", body: backend)
    }

    /// `DELETE /api/backends/{name}` — returns the deleted name. Master token
    /// only. Destructive: confirm first.
    @discardableResult
    public func deleteBackend(name: String) async throws -> String {
        let resp: DeletedResponse = try await sendDecoding("DELETE", "/api/backends/\(pc(name))")
        return resp.deleted
    }

    // MARK: - Accounts (writes need the master token)

    /// `GET /api/accounts` with the typed edit metadata (adds `source`,
    /// `editable`, `codexLoggedIn` and `usage` over ``accounts(project:)``).
    /// Default account first; any token.
    public func managedAccounts(project: String? = nil) async throws -> [ManagedAccount] {
        let query = (project?.isEmpty ?? true) ? [] : [URLQueryItem(name: "project", value: project)]
        return try await getDecoding("/api/accounts", query: query)
    }

    /// `POST /api/accounts` — 201. Master token only (403). 400 for an invalid
    /// or reserved name or directory; 409 when the name exists.
    @discardableResult
    public func createAccount(_ account: AccountCreate) async throws -> ManagedAccount {
        try await sendDecoding("POST", "/api/accounts", body: account)
    }

    /// `PATCH /api/accounts/{name}` — partial update. Master token only. 400 for
    /// the built-in default, an empty patch or invalid values; 404 unknown;
    /// 409 when config.toml defines the account (read-only).
    @discardableResult
    public func updateAccount(name: String, _ patch: AccountPatch) async throws -> ManagedAccount {
        try await sendDecoding("PATCH", "/api/accounts/\(pc(name))", body: patch)
    }

    /// `DELETE /api/accounts/{name}` — 204. Master token only. 409 when the
    /// account is still referenced (read ``ArgusError/accountReferences``) or
    /// defined in config.toml; 400 for the built-in default; 404 unknown.
    /// Destructive: confirm first.
    public func deleteAccount(name: String) async throws {
        try await sendVoid("DELETE", "/api/accounts/\(pc(name))")
    }
}
