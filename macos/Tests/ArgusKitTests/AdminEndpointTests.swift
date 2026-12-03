import Foundation
import Testing
@testable import ArgusKit

extension ClientRequestTests {
    private func adminClient() -> ArgusClient {
        ArgusClient(config: ArgusConfig(baseURL: URL(string: "http://127.0.0.1:7743")!, token: "t"),
                    session: MockURLProtocol.makeSession())
    }

    private func adminStub(_ json: String, status: Int = 200) {
        MockURLProtocol.stubJSON(status: status, body: Data(json.utf8))
    }

    private func adminBody() throws -> [String: Any] {
        let body = try #require(MockURLProtocol.lastBody)
        return try #require(try JSONSerialization.jsonObject(with: body) as? [String: Any])
    }

    private func adminExpect(_ method: String, _ path: String, query: String? = nil) {
        let req = MockURLProtocol.lastRequest
        #expect(req?.httpMethod == method)
        #expect(req?.url?.path == path)
        #expect(req?.url?.query == query)
    }

    private static let boardItemJSON = #"""
    {"id":7,"role_id":3,"kind":"decision","subject":"Pick one","body":"Which?",
     "created_at":"2026-12-02T10:00:00Z","updated_at":"2026-12-02T10:05:00.123456789Z",
     "read":false,"deferred_at":null,"resolved":false,"resolved_by":"","resolution_note":"",
     "resolution_choice":"","blocking":true,"trigger":"","trigger_pending":false,"command":"",
     "structured":{"options":[{"id":"a","label":"A","summary":"s","upside":"u","downside":"d"},
                              {"id":"b","label":"B","summary":"","upside":"","downside":""}],
                   "recommended":"a","reason":"because"}}
    """#

    // MARK: Hera rail verbs

    @Test("hera archive, pin and rename hit the kind-specific paths")
    func heraRailVerbs() async throws {
        let c = adminClient()
        adminStub(#"{"ok":true}"#)
        try await c.setHeraArchived(.orchestrator(5), archived: true)
        adminExpect("POST", "/api/hera/orchestrators/5/archive")
        try await c.setHeraArchived(.role(9), archived: false)
        adminExpect("POST", "/api/hera/roles/9/unarchive")
        try await c.setHeraPinned(.role(9), pinned: true)
        adminExpect("POST", "/api/hera/roles/9/pin")
        try await c.setHeraPinned(.orchestrator(5), pinned: false)
        adminExpect("POST", "/api/hera/orchestrators/5/unpin")
        try await c.renameHera(.orchestrator(5), to: "Renamed")
        adminExpect("POST", "/api/hera/orchestrators/5/rename")
        #expect(try adminBody()["name"] as? String == "Renamed")
    }

    @Test("hera rename surfaces a name conflict as a 409")
    func heraRenameConflict() async throws {
        adminStub(#"{"error":"hera: name already in use"}"#, status: 409)
        await #expect(throws: ArgusError.http(status: 409, body: "hera: name already in use")) {
            try await adminClient().renameHera(.role(1), to: "dup")
        }
    }

    // MARK: Hera board

    @Test("heraBoard decodes items, structured options and counts")
    func heraBoardRead() async throws {
        adminStub(#"{"items":[\#(Self.boardItemJSON)],"unread_count":2,"deferred_count":1}"#)
        let b = try await adminClient().heraBoard(roleID: 3, includeResolved: true)
        adminExpect("GET", "/api/hera/roles/3/board", query: "include_resolved=true")
        #expect(b.unreadCount == 2)
        #expect(b.deferredCount == 1)
        let item = try #require(b.items.first)
        #expect(item.id == 7)
        #expect(item.updatedAt == "2026-12-02T10:05:00.123456789Z")
        #expect(item.isDeferred == false)
        #expect(item.blocking)
        #expect(item.structured?.options.map(\.id) == ["a", "b"])
        #expect(item.structured?.recommended == "a")
    }

    @Test("heraBoard sends no query by default and tolerates null structured")
    func heraBoardDefaults() async throws {
        adminStub(#"{"items":[{"id":1,"kind":"fyi","deferred_at":"2026-12-02T11:00:00Z","structured":null}],"unread_count":0,"deferred_count":1}"#)
        let b = try await adminClient().heraBoard(roleID: 3)
        adminExpect("GET", "/api/hera/roles/3/board", query: nil)
        #expect(b.items[0].structured == nil)
        #expect(b.items[0].isDeferred)
    }

    @Test("board read-state, defer and dismiss send the revision token")
    func heraBoardWrites() async throws {
        let c = adminClient()
        let ok = #"{"item":\#(Self.boardItemJSON),"unread_count":4}"#
        adminStub(ok)
        let r = try await c.setHeraBoardItemRead(roleID: 3, itemID: 7, read: true, expectedUpdatedAt: "T1")
        adminExpect("PUT", "/api/hera/roles/3/board/7/read-state")
        var obj = try adminBody()
        #expect(obj["read"] as? Bool == true)
        #expect(obj["expected_updated_at"] as? String == "T1")
        #expect(r.unreadCount == 4)
        #expect(r.item?.id == 7)

        _ = try await c.setHeraBoardItemDeferred(roleID: 3, itemID: 7, deferred: true, expectedUpdatedAt: "T2")
        adminExpect("PUT", "/api/hera/roles/3/board/7/defer")
        obj = try adminBody()
        #expect(obj["deferred"] as? Bool == true)
        #expect(obj["expected_updated_at"] as? String == "T2")

        _ = try await c.dismissHeraBoardItem(roleID: 3, itemID: 7, expectedUpdatedAt: "T3", note: "later")
        adminExpect("POST", "/api/hera/roles/3/board/7/dismiss")
        obj = try adminBody()
        #expect(obj["note"] as? String == "later")
        #expect(obj["expected_updated_at"] as? String == "T3")
    }

    @Test("board write failures classify by status and message")
    func heraBoardFailures() async throws {
        let c = adminClient()
        adminStub(#"{"error":"board item changed since it was read","code":"revision_conflict"}"#, status: 409)
        do {
            _ = try await c.dismissHeraBoardItem(roleID: 3, itemID: 7, expectedUpdatedAt: "old")
            Issue.record("expected a throw")
        } catch let e as ArgusError {
            #expect(e.heraBoardWriteFailure == .revisionConflict)
        }
        adminStub(#"{"error":"board item already resolved","code":"item_resolved"}"#, status: 409)
        do {
            _ = try await c.dismissHeraBoardItem(roleID: 3, itemID: 7, expectedUpdatedAt: "old")
            Issue.record("expected a throw")
        } catch let e as ArgusError {
            #expect(e.heraBoardWriteFailure == .alreadyResolved)
        }
        #expect(ArgusError.http(status: 404, body: "x").heraBoardWriteFailure == .notFound)
        #expect(ArgusError.http(status: 403, body: "x").heraBoardWriteFailure == .notVisible)
        #expect(ArgusError.http(status: 400, body: "x").heraBoardWriteFailure == .invalid)
        #expect(ArgusError.http(status: 500, body: "x").heraBoardWriteFailure == nil)
        #expect(ArgusError.transport("x").heraBoardWriteFailure == nil)
    }

    @Test("decide-items and decisions decode, with include_deferred only when asked")
    func heraDecideReads() async throws {
        let c = adminClient()
        adminStub(#"{"role_id":3,"orchestrator":"O","coordinator":"C","decisions":1,"fyis":0,"actions":2,"todos":0,"deferred_count":1,"items":[\#(Self.boardItemJSON)]}"#)
        let d = try await c.heraDecideItems(roleID: 3, includeDeferred: true)
        adminExpect("GET", "/api/hera/roles/3/board/decide-items", query: "include_deferred=true")
        #expect(d.orchestrator == "O")
        #expect(d.coordinator == "C")
        #expect(d.actions == 2)
        #expect(d.deferredCount == 1)
        #expect(d.items.count == 1)

        _ = try await c.heraDecideItems(roleID: 3)
        adminExpect("GET", "/api/hera/roles/3/board/decide-items", query: nil)

        adminStub(#"{"role_id":3,"coordinator":"C","items":[\#(Self.boardItemJSON)]}"#)
        let ds = try await c.heraDecisions(roleID: 3)
        adminExpect("GET", "/api/hera/roles/3/board/decisions")
        #expect(ds.coordinator == "C")
        #expect(ds.items.count == 1)
    }

    @Test("answers encode choice, note and the optional durable fields; results decode outcomes")
    func heraAnswers() async throws {
        adminStub(#"""
        {"results":[{"item_id":7,"outcome":"resolved"},
                    {"item_id":8,"outcome":"conflict","item":\#(Self.boardItemJSON)},
                    {"item_id":9,"action_id":"act-1","outcome":"commented"}],
         "unread_count":3}
        """#)
        let resp = try await adminClient().answerHeraDecisions(roleID: 3, answers: [
            HeraDecisionAnswer(itemID: 7, expectedUpdatedAt: "T1", choice: "a"),
            HeraDecisionAnswer(itemID: 9, expectedUpdatedAt: "T2", choice: "", note: "hmm",
                               action: "comment", actionID: "act-1"),
        ])
        adminExpect("POST", "/api/hera/roles/3/board/answers")
        let answers = try #require(try adminBody()["answers"] as? [[String: Any]])
        #expect(answers.count == 2)
        #expect(answers[0]["item_id"] as? Int == 7)
        #expect(answers[0]["choice"] as? String == "a")
        #expect(answers[0]["note"] as? String == "")
        #expect(answers[0]["action"] == nil)
        #expect(answers[0]["action_id"] == nil)
        #expect(answers[1]["action"] as? String == "comment")
        #expect(answers[1]["action_id"] as? String == "act-1")
        #expect(resp.unreadCount == 3)
        #expect(resp.results.map(\.outcome) == ["resolved", "conflict", "commented"])
        #expect(resp.results[1].item?.id == 7)
        #expect(resp.results[2].actionID == "act-1")
    }

    @Test("decision navigation and counts decode coordinator rows and totals")
    func heraDecisionNavCounts() async throws {
        let row = #"{"role_id":3,"parent_role_id":null,"orchestrator":"O","coordinator":"C","decisions":1,"fyis":2,"actions":3,"todos":4,"ready_actions":1,"deferred":5}"#
        adminStub(#"{"roles":[\#(row)]}"#)
        let nav = try await adminClient().heraDecisionNavigation()
        adminExpect("GET", "/api/hera/board/decision-navigation")
        #expect(nav.count == 1)
        #expect(nav[0].parentRoleID == nil)
        #expect(nav[0].readyActions == 1)
        #expect(nav[0].deferred == 5)

        adminStub(#"{"roles":[\#(row)],"decisions":1,"fyis":2,"actions":3,"todos":4,"ready_actions":1,"total":4}"#)
        let counts = try await adminClient().heraDecisionCounts()
        adminExpect("GET", "/api/hera/board/decision-counts")
        #expect(counts.total == 4)
        #expect(counts.roles.first?.coordinator == "C")

        adminStub(#"{"roles":null}"#)
        #expect(try await adminClient().heraDecisionNavigation().isEmpty)
    }

    // MARK: Cleanup

    @Test("cleanup compute, list and clean use the maintenance paths")
    func cleanupFlow() async throws {
        let c = adminClient()
        adminStub(#"{"computing":true}"#)
        #expect(try await c.computeCleanupCandidates() == true)
        adminExpect("POST", "/api/maintenance/cleanup-candidates/compute")

        adminStub(#"""
        {"candidates":[
         {"task_id":"a","name":"A","project":"p","branch":"b1","safe":true,"tier":"A","reason":"merged","pending":false,"orchestrator":"orch"},
         {"task_id":"b","name":"B","project":"p","branch":"b2","safe":false,"reason":"not yet classified","pending":true},
         {"task_id":"c","name":"C","project":"p","branch":"b3","safe":false,"tier":"B","reason":"open PR","pending":false}],
         "computing":false}
        """#)
        let list = try await c.cleanupCandidates()
        adminExpect("GET", "/api/maintenance/cleanup-candidates")
        #expect(list.computing == false)
        #expect(list.candidates.count == 3)
        #expect(list.safeCount == 1)
        #expect(list.pendingCount == 1)
        #expect(list.candidates[0].orchestrator == "orch")
        #expect(list.candidates[1].tier == "")

        adminStub(#"{"cleaned":2,"skipped":1}"#)
        let res = try await c.cleanCleanupCandidates(scope: .safe)
        adminExpect("POST", "/api/maintenance/cleanup-candidates/clean")
        #expect(try adminBody()["scope"] as? String == "safe")
        #expect(res.cleaned == 2)
        #expect(res.skipped == 1)
        _ = try await c.cleanCleanupCandidates(scope: .all)
        #expect(try adminBody()["scope"] as? String == "all")
    }

    @Test("cleanup clean surfaces the master-token 403")
    func cleanupCleanForbidden() async throws {
        adminStub(#"{"error":"master token required"}"#, status: 403)
        await #expect(throws: ArgusError.http(status: 403, body: "master token required")) {
            try await adminClient().cleanCleanupCandidates(scope: .safe)
        }
    }

    // MARK: Projects

    @Test("projectConfigs decodes profile and a typed sandbox override")
    func projectConfigsRead() async throws {
        adminStub(#"""
        {"projects":[{"name":"argus","path":"/r/argus","branch":"master","backend":"claude","profile":"default",
          "sandbox":{"enabled":null,"deny_read":[],"extra_write":["/x"],"allow_apple_events":["com.apple.Notes"]}},
         {"name":"web","path":"/r/web","profile":""}]}
        """#)
        let ps = try await adminClient().projectConfigs()
        adminExpect("GET", "/api/projects/full")
        #expect(ps[0].profile == "default")
        #expect(ps[0].sandbox?.enabled == nil)
        #expect(ps[0].sandbox?.extraWrite == ["/x"])
        #expect(ps[0].sandbox?.allowAppleEvents == ["com.apple.Notes"])
        #expect(ps[1].backend == "")
        #expect(ps[1].sandbox == nil)
    }

    @Test("createProject posts the record and omits unset fields")
    func createProjectRequest() async throws {
        adminStub(#"{"name":"new","path":"/r/new","profile":""}"#, status: 201)
        let p = try await adminClient().createProject(ProjectWrite(name: "new", path: "/r/new"))
        adminExpect("POST", "/api/projects")
        let obj = try adminBody()
        #expect(obj["name"] as? String == "new")
        #expect(obj["path"] as? String == "/r/new")
        #expect(obj["profile"] == nil)
        #expect(obj["sandbox"] == nil)
        #expect(obj["new_name"] == nil)
        #expect(p.name == "new")
    }

    @Test("updateProject encodes sandbox, rename and an explicit empty profile")
    func updateProjectRequest() async throws {
        adminStub(#"{"name":"renamed","path":"/r/a","profile":""}"#)
        let w = ProjectWrite(name: "a", path: "/r/a", branch: "main", backend: "codex", profile: "",
                             sandbox: ProjectSandboxOverride(enabled: false, extraWrite: ["/x"]),
                             newName: "renamed")
        let p = try await adminClient().updateProject(name: "a", w)
        adminExpect("PUT", "/api/projects/a")
        let obj = try adminBody()
        #expect(obj["new_name"] as? String == "renamed")
        #expect(obj["profile"] as? String == "")
        let sb = try #require(obj["sandbox"] as? [String: Any])
        #expect(sb["enabled"] as? Bool == false)
        #expect(sb["extra_write"] as? [String] == ["/x"])
        #expect(sb["deny_read"] as? [String] == [])
        #expect(p.name == "renamed")
    }

    @Test("updateProject maps a config.toml conflict to a 409")
    func updateProjectConflict() async throws {
        adminStub(#"{"error":"project is defined in config.toml"}"#, status: 409)
        await #expect(throws: ArgusError.http(status: 409, body: "project is defined in config.toml")) {
            try await adminClient().updateProject(name: "a", ProjectWrite(name: "a", path: "/r"))
        }
    }

    @Test("deleteProject returns the deleted name")
    func deleteProjectRequest() async throws {
        adminStub(#"{"deleted":"a"}"#)
        let name = try await adminClient().deleteProject(name: "a")
        adminExpect("DELETE", "/api/projects/a")
        #expect(name == "a")
    }

    @Test("setProjectAccount writes an explicit null to clear")
    func setProjectAccountRequest() async throws {
        adminStub(#"{"explicit":"work","effective":"work","source":"database","editable":true}"#)
        let d = try await adminClient().setProjectAccount(project: "argus", account: "work")
        adminExpect("PUT", "/api/projects/argus/account")
        #expect(try adminBody()["account"] as? String == "work")
        #expect(d.explicit == "work")
        #expect(d.effective == "work")
        #expect(d.source == "database")
        #expect(d.editable)

        adminStub(#"{"explicit":null,"effective":"default","source":"inherited","editable":true}"#)
        let cleared = try await adminClient().setProjectAccount(project: "argus", account: nil)
        let obj = try adminBody()
        #expect(obj.keys.contains("account"))
        #expect(obj["account"] is NSNull)
        #expect(cleared.explicit == nil)
        #expect(cleared.source == "inherited")
    }

    // MARK: Backends

    @Test("backend create, update and delete use the master-gated paths")
    func backendCrud() async throws {
        let c = adminClient()
        adminStub(#"{"name":"mine","command":"mycli","prompt_flag":"-p","model":"m","kind":"","label":"mine","skill_prefix":"/","session_switcher":false}"#, status: 201)
        let b = try await c.createBackend(BackendWrite(name: "mine", command: "mycli", promptFlag: "-p", model: "m"))
        adminExpect("POST", "/api/backends")
        var obj = try adminBody()
        #expect(obj["name"] as? String == "mine")
        #expect(obj["command"] as? String == "mycli")
        #expect(obj["prompt_flag"] as? String == "-p")
        #expect(obj["model"] as? String == "m")
        #expect(b.label == "mine")

        _ = try await c.updateBackend(name: "mine", BackendWrite(name: "mine", command: "mycli2"))
        adminExpect("PUT", "/api/backends/mine")
        obj = try adminBody()
        #expect(obj["command"] as? String == "mycli2")
        #expect(obj["model"] == nil)

        adminStub(#"{"deleted":"mine"}"#)
        #expect(try await c.deleteBackend(name: "mine") == "mine")
        adminExpect("DELETE", "/api/backends/mine")
    }

    @Test("backend writes surface the master-token 403")
    func backendForbidden() async throws {
        adminStub(#"{"error":"master token required"}"#, status: 403)
        await #expect(throws: ArgusError.http(status: 403, body: "master token required")) {
            try await adminClient().deleteBackend(name: "x")
        }
    }

    // MARK: Accounts

    private static let accountJSON = #"""
    {"name":"work","label":"Work","claude_config_dir":"/c","codex_home":"","supports":{"claude":true,"codex":false},
     "is_default":false,"logged_in":true,"email":"a@b.c","org":"O","plan":"max","codex_logged_in":null,
     "source":{"label":"database","claude_config_dir":"database","codex_home":"database"},"editable":true,
     "usage":{"weekly_pct":12.5,"weekly_resets_at":"2026-12-06T00:00:00Z"}}
    """#

    @Test("managedAccounts decodes source, editable and usage")
    func managedAccountsRead() async throws {
        adminStub("[\(Self.accountJSON),{\"name\":\"default\",\"label\":\"default\",\"is_default\":true,\"source\":{\"label\":\"builtin\",\"claude_config_dir\":\"builtin\",\"codex_home\":\"builtin\"},\"editable\":false,\"codex_logged_in\":true}]")
        let accts = try await adminClient().managedAccounts(project: "argus")
        adminExpect("GET", "/api/accounts", query: "project=argus")
        #expect(accts[0].editable)
        #expect(accts[0].source.label == "database")
        #expect(accts[0].usage?.weeklyPct == 12.5)
        #expect(accts[0].usage?.fiveHourPct == nil)
        #expect(accts[0].codexLoggedIn == nil)
        #expect(accts[0].supports == AccountSupports(claude: true, codex: false))
        #expect(accts[1].editable == false)
        #expect(accts[1].codexLoggedIn == true)
        #expect(accts[1].usage == nil)
    }

    @Test("createAccount and updateAccount send only the documented fields")
    func accountWrites() async throws {
        let c = adminClient()
        adminStub(Self.accountJSON, status: 201)
        let a = try await c.createAccount(AccountCreate(name: "work", label: "Work", claudeConfigDir: "/c"))
        adminExpect("POST", "/api/accounts")
        var obj = try adminBody()
        #expect(Set(obj.keys) == ["name", "label", "claude_config_dir", "codex_home"])
        #expect(a.name == "work")

        adminStub(Self.accountJSON)
        _ = try await c.updateAccount(name: "work", AccountPatch(label: "W"))
        adminExpect("PATCH", "/api/accounts/work")
        obj = try adminBody()
        #expect(Set(obj.keys) == ["label"])

        _ = try await c.updateAccount(name: "work", AccountPatch(codexHome: ""))
        obj = try adminBody()
        #expect(obj["codex_home"] as? String == "")
    }

    @Test("deleteAccount sends DELETE and a 409 exposes the blocking references")
    func accountDelete() async throws {
        let c = adminClient()
        MockURLProtocol.stubJSON(status: 204, body: Data())
        try await c.deleteAccount(name: "work")
        adminExpect("DELETE", "/api/accounts/work")

        adminStub(#"{"error":"account work is still referenced; clear the references first","references":{"tasks":["t1"],"default":true,"projects":["argus"],"resident":true}}"#, status: 409)
        do {
            try await c.deleteAccount(name: "work")
            Issue.record("expected a throw")
        } catch let e as ArgusError {
            let refs = try #require(e.accountReferences)
            #expect(refs.tasks == ["t1"])
            #expect(refs.isGlobalDefault)
            #expect(refs.projects == ["argus"])
            #expect(refs.resident)
            #expect(refs.tiers.isEmpty)
        }
        #expect(ArgusError.http(status: 409, body: "read-only").accountReferences == nil)
        #expect(ArgusError.http(status: 500, body: "{}").accountReferences == nil)
    }

    // MARK: Resident

    @Test("residentTimers decodes one-shot, recurring and builtin timers")
    func residentTimersRead() async throws {
        adminStub(#"""
        {"timers":[{"id":1,"note":"ping","created_at":"2026-12-02T10:00:00Z","due_at":"2026-12-02T11:00:00Z"},
                   {"id":2,"note":"daily","created_at":"2026-12-01T10:00:00Z","due_at":"2026-12-03T09:00:00Z",
                    "expression":"0 9 * * *","timezone":"America/New_York","builtin":"dream"}]}
        """#)
        let ts = try await adminClient().residentTimers()
        adminExpect("GET", "/api/resident/timers")
        #expect(ts.count == 2)
        #expect(ts[0].isRecurring == false)
        #expect(ts[0].builtin == "")
        #expect(ts[1].isRecurring)
        #expect(ts[1].timezone == "America/New_York")
        #expect(ts[1].builtin == "dream")
    }

    @Test("residentTimers treats a null list as empty")
    func residentTimersNull() async throws {
        adminStub(#"{"timers":null}"#)
        #expect(try await adminClient().residentTimers().isEmpty)
    }
}
