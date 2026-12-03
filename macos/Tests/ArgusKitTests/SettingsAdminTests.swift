import Foundation
import Testing
@testable import ArgusKit

@Suite("Settings editors")
struct SettingsAdminTests {
    private func decode<T: Decodable>(_ type: T.Type, _ json: String) throws -> T {
        try JSONDecoder().decode(type, from: Data(json.utf8))
    }

    private func project() throws -> ProjectConfig {
        try decode(ProjectConfig.self, #"""
        {"name":"argus","path":"/src/argus","branch":"main","backend":"claude","profile":"strict",
         "sandbox":{"enabled":false,"deny_read":["/secret"],"extra_write":[],"allow_apple_events":["com.apple.Notes"]}}
        """#)
    }

    @Test("lines parse trims and drops blanks")
    func lines() {
        #expect(SettingsLines.parse(" a \n\n b\r\n  \n") == ["a", "b"])
        #expect(SettingsLines.join(["a", "b"]) == "a\nb")
    }

    @Test("project draft round-trips an existing project into a full PUT body")
    func projectEditBody() throws {
        let draft = ProjectDraft(project: try project(), account: "work")
        #expect(draft.sandboxMode == .off)
        let body = draft.write
        #expect(body.name == "argus")
        #expect(body.branch == "main")
        #expect(body.backend == "claude")
        #expect(body.profile == nil)
        #expect(body.newName == nil)
        #expect(body.sandbox == ProjectSandboxOverride(enabled: false, denyRead: ["/secret"],
                                                       allowAppleEvents: ["com.apple.Notes"]))
        #expect(draft.accountChange == nil)
    }

    @Test("project draft rename sets new_name and keeps the path name")
    func projectRename() throws {
        var draft = ProjectDraft(project: try project())
        draft.name = " renamed "
        #expect(draft.write.name == "argus")
        #expect(draft.write.newName == "renamed")
        #expect(draft.savedName == "renamed")
    }

    @Test("inherit with no lists clears the sandbox override; blanks clear optional fields")
    func projectClears() throws {
        var draft = ProjectDraft(project: try project())
        draft.sandboxMode = .inherit
        draft.denyRead = ""
        draft.allowAppleEvents = "  "
        draft.branch = " "
        draft.backend = ""
        #expect(draft.sandbox == nil)
        #expect(draft.write.branch == nil)
        #expect(draft.write.backend == nil)
        draft.extraWrite = "/tmp/x"
        #expect(draft.sandbox == ProjectSandboxOverride(enabled: nil, extraWrite: ["/tmp/x"]))
    }

    @Test("project account change distinguishes set, clear and unchanged")
    func projectAccount() throws {
        var draft = ProjectDraft(project: try project(), account: "work")
        draft.account = ""
        #expect(draft.accountChange == .some(nil))
        draft.account = "personal"
        #expect(draft.accountChange == .some("personal"))
        draft.account = "work"
        #expect(draft.accountChange == nil)
    }

    @Test("project validation mirrors the daemon and guards create overwrites")
    func projectValidation() throws {
        var draft = ProjectDraft()
        #expect(draft.validationError(existingNames: []) != nil)
        draft.name = "argus"
        #expect(draft.validationError(existingNames: []) != nil)
        draft.path = "/src"
        #expect(draft.validationError(existingNames: ["argus"]) != nil)
        #expect(draft.validationError(existingNames: ["other"]) == nil)
        let edit = ProjectDraft(project: try project())
        #expect(edit.validationError(existingNames: ["argus"]) == nil)
    }

    @Test("backend draft validates and omits blank optionals")
    func backendDraft() {
        var draft = BackendDraft()
        #expect(draft.validationError(existingNames: []) != nil)
        draft.name = "dynamic"
        draft.command = "x"
        #expect(draft.validationError(existingNames: []) != nil)
        draft.name = "claude"
        #expect(draft.validationError(existingNames: ["claude"]) != nil)
        draft.name = "fast"
        draft.promptFlag = " "
        draft.model = " haiku "
        #expect(draft.validationError(existingNames: ["claude"]) == nil)
        #expect(draft.write == BackendWrite(name: "fast", command: "x", promptFlag: nil, model: "haiku"))
        let edit = BackendDraft(backend: BackendInfo(name: "claude", command: "claude"))
        #expect(edit.validationError(existingNames: ["claude"]) == nil)
        #expect(BackendDraft.editable([BackendInfo(name: "claude", command: "c"),
                                       BackendInfo(name: "dynamic", command: "")]).map(\.name) == ["claude"])
    }

    @Test("backends with a stored env_vars mapping are detected from the config snapshot")
    func envMappedBackends() throws {
        let config = try decode(JSONValue.self, #"""
        {"Backends":{
          "claude":{"Command":"claude","EnvVars":{"OPENAI_API_KEY":"op://vault/item/key"}},
          "codex":{"Command":"codex","EnvVars":null},
          "pi":{"Command":"pi","EnvVars":{}},
          "bare":{"Command":"x"}}}
        """#)
        #expect(BackendDraft.envMappedNames(config: config) == ["claude"])
        #expect(BackendDraft.envMappedNames(config: .object([:])).isEmpty)
    }

    @Test("account draft patches only changed fields")
    func accountDraft() throws {
        let account = try decode(ManagedAccount.self, #"""
        {"name":"work","label":"Work","claude_config_dir":"~/.claude-work","codex_home":"","editable":true}
        """#)
        var draft = AccountDraft(account: account)
        #expect(draft.patch == nil)
        draft.codexHome = "~/.codex-work"
        #expect(draft.patch == AccountPatch(codexHome: "~/.codex-work"))
        draft.label = ""
        #expect(draft.patch == AccountPatch(label: "", codexHome: "~/.codex-work"))
        var fresh = AccountDraft()
        #expect(fresh.validationError() != nil)
        fresh.name = " home "
        #expect(fresh.validationError() == nil)
        #expect(fresh.create.name == "home")
    }

    @Test("account summaries describe sign-in, usage and config.toml origin")
    func accountSummaries() throws {
        let a = try decode(ManagedAccount.self, #"""
        {"name":"work","supports":{"claude":true,"codex":true},"logged_in":true,"email":"me@example.com",
         "plan":"max","codex_logged_in":false,"usage":{"five_hour_pct":41.6,"weekly_pct":10},
         "source":{"label":"config_file","claude_config_dir":"config_file","codex_home":"config_file"}}
        """#)
        #expect(a.signInSummary == "Claude: me@example.com (max) \u{00B7} Codex: not signed in")
        #expect(a.usageSummary == "5h 42% \u{00B7} week 10%")
        #expect(a.isConfigFileDefined)
        let b = try decode(ManagedAccount.self, #"{"name":"x","label":"X","supports":{"claude":true}}"#)
        #expect(b.signInSummary == "Claude: not signed in")
        #expect(b.usageSummary == nil)
        #expect(!b.isConfigFileDefined)
        #expect(b.displayLabel == "X")
    }

    @Test("errors render the daemon message, references and the master-token hint")
    func errorMessages() {
        #expect(SettingsAdminError.message(ArgusError.http(status: 400, body: "name and path are required"))
                == "Name and path are required")
        #expect(SettingsAdminError.message(ArgusError.http(status: 403, body: "forbidden"))
                == "forbidden (this needs the master API token)")
        let refs = ArgusError.http(status: 409, body: #"{"error":"account work is still referenced","references":{"tasks":["t1"],"default":true}}"#)
        #expect(SettingsAdminError.message(refs) == "Still in use by tasks: t1; the global default. Clear those first.")
        let bare = ArgusError.http(status: 409, body: #"{"error":"account is read-only","references":{}}"#)
        #expect(SettingsAdminError.message(bare) == "Account is read-only")
    }
}

extension ClientRequestTests {
    @Test("accountDefaults decodes the global and per-project defaults")
    func accountDefaultsRead() async throws {
        MockURLProtocol.stubJSON(body: Data(#"""
        {"global":{"explicit":null,"effective":"default","source":"builtin","editable":true},
         "projects":{"argus":{"explicit":"work","effective":"work","source":"database","editable":true}}}
        """#.utf8))
        let c = ArgusClient(config: ArgusConfig(baseURL: URL(string: "http://127.0.0.1:7743")!, token: "t"),
                            session: MockURLProtocol.makeSession())
        let d = try await c.accountDefaults()
        #expect(MockURLProtocol.lastRequest?.url?.path == "/api/account-defaults")
        #expect(d.global?.effective == "default")
        #expect(d.global?.explicit == nil)
        #expect(d.projects["argus"]?.explicit == "work")
    }

    @Test("path components with reserved characters are encoded exactly once")
    func pathEncodedOnce() async throws {
        MockURLProtocol.stubJSON(body: Data(#"{"deleted":"my project"}"#.utf8))
        let c = ArgusClient(config: ArgusConfig(baseURL: URL(string: "http://127.0.0.1:7743")!, token: "t"),
                            session: MockURLProtocol.makeSession())
        _ = try await c.deleteProject(name: "my project/x")
        let url = try #require(MockURLProtocol.lastRequest?.url)
        #expect(url.absoluteString == "http://127.0.0.1:7743/api/projects/my%20project%2Fx")
    }
}
