import Foundation
import Testing
@testable import ArgusKit

// Client tests join ClientRequestTests' serialized suite: MockURLProtocol is
// process-global state, so a separate suite would race it.
extension ClientRequestTests {
    private func parityClient() -> ArgusClient {
        ArgusClient(config: ArgusConfig(baseURL: URL(string: "http://127.0.0.1:7743")!, token: "t"),
                    session: MockURLProtocol.makeSession())
    }

    private func stub(_ json: String, status: Int = 200) {
        MockURLProtocol.stubJSON(status: status, body: Data(json.utf8))
    }

    private func bodyObject() throws -> [String: Any] {
        let body = try #require(MockURLProtocol.lastBody)
        return try #require(try JSONSerialization.jsonObject(with: body) as? [String: Any])
    }

    private func expectRequest(_ method: String, _ path: String, query: String? = nil) {
        let req = MockURLProtocol.lastRequest
        #expect(req?.httpMethod == method)
        #expect(req?.url?.path == path)
        #expect(req?.url?.query == query)
    }

    @Test("pinTask posts only `pinned` and decodes the resulting flags")
    func pinTaskRequest() async throws {
        stub(#"{"task_id":"t1","pinned":true,"archived":false}"#)
        let r = try await parityClient().pinTask(id: "t1", pinned: true)
        expectRequest("POST", "/api/tasks/t1/pin")
        let obj = try bodyObject()
        #expect(obj.count == 1)
        #expect(obj["pinned"] as? Bool == true)
        #expect(r == PinResult(taskID: "t1", pinned: true, archived: false))
    }

    @Test("usage hits /api/usage and decodes accounts with and without readings")
    func usageRequest() async throws {
        stub(#"""
        {"claude":[
          {"name":"default","label":"default","usage":{"five_hour_pct":42.5,"five_hour_resets_at":"2026-12-02T18:00:00Z","weekly_pct":71,"weekly_resets_at":"2026-12-06T00:00:00Z"}},
          {"name":"work","label":"Work","usage":{"weekly_pct":3}},
          {"name":"idle","label":"idle"}],
         "codex":{"weekly_pct":100,"last_probed_at":"2026-12-02T12:00:00Z"}}
        """#)
        let u = try await parityClient().usage()
        expectRequest("GET", "/api/usage")
        #expect(u.claude.count == 3)
        #expect(u.claude[0].usage?.fiveHourPct == 42.5)
        #expect(u.claude[0].usage?.fiveHourResetsAt == "2026-12-02T18:00:00Z")
        #expect(u.claude[0].usage?.weeklyPct == 71)
        #expect(u.claude[1].label == "Work")
        #expect(u.claude[1].usage?.fiveHourPct == nil)
        #expect(u.claude[1].usage?.weeklyResetsAt == nil)
        #expect(u.claude[2].usage == nil)
        #expect(u.codex?.weeklyPct == 100)
        #expect(u.codex?.weeklyResetsAt == nil)
        #expect(u.codex?.lastProbedAt == "2026-12-02T12:00:00Z")
    }

    @Test("usage decodes a null codex reading")
    func usageNoCodex() async throws {
        stub(#"{"claude":[],"codex":null}"#)
        let u = try await parityClient().usage()
        #expect(u.claude.isEmpty)
        #expect(u.codex == nil)
    }

    @Test("taskUsage sends paging query items and decodes totals and turns")
    func taskUsageRequest() async throws {
        stub(#"""
        {"task_id":"t1","session_id":"s1","provider":"anthropic","measured_at":"2026-12-02T12:00:00.5Z","source":"bridge",
         "totals":{"input_tokens":1200,"cached_input_tokens":900,"output_tokens":null},
         "turns":[{"turn_id":"u2","input_tokens":700,"cached_input_tokens":null,"output_tokens":50}],
         "next_cursor":"MTIzOnUy"}
        """#)
        let u = try await parityClient().taskUsage(taskID: "t1", limit: 1, before: "abc", sessionID: "s1")
        expectRequest("GET", "/api/tasks/t1/usage", query: "limit=1&before=abc&session_id=s1")
        #expect(u.taskID == "t1")
        #expect(u.sessionID == "s1")
        #expect(u.measuredAt == "2026-12-02T12:00:00.5Z")
        #expect(u.totals?.inputTokens == 1200)
        #expect(u.totals?.cachedInputTokens == 900)
        #expect(u.totals?.outputTokens == nil)
        #expect(u.turns.count == 1)
        #expect(u.turns[0].turnID == "u2")
        #expect(u.turns[0].cachedInputTokens == nil)
        #expect(u.turns[0].outputTokens == 50)
        #expect(u.nextCursor == "MTIzOnUy")
    }

    @Test("taskUsage decodes the unmeasured shape with no query")
    func taskUsageEmpty() async throws {
        stub(#"{"task_id":"t1","session_id":"","provider":"anthropic","measured_at":null,"source":"bridge","totals":null,"turns":[],"next_cursor":null}"#)
        let u = try await parityClient().taskUsage(taskID: "t1")
        expectRequest("GET", "/api/tasks/t1/usage")
        #expect(u.totals == nil)
        #expect(u.turns.isEmpty)
        #expect(u.measuredAt == nil)
        #expect(u.nextCursor == nil)
    }

    @Test("taskContext decodes a measurement and the unmeasured shape")
    func taskContextRequest() async throws {
        stub(#"""
        {"task_id":"t1","session_id":"s1","provider":"anthropic","live":true,"measured_at":"2026-12-02T12:00:00Z","source":"bridge",
         "context":{"used_tokens":50000,"window_tokens":200000,"percent":25.5,
          "categories":{"messages":30000,"memory":null,"tools":9000,"agents":null,"skills":1000,"system":10000,"compaction":null}}}
        """#)
        let c = try await parityClient().taskContext(taskID: "t1")
        expectRequest("GET", "/api/tasks/t1/context")
        #expect(c.live == true)
        #expect(c.context?.usedTokens == 50000)
        #expect(c.context?.windowTokens == 200000)
        #expect(c.context?.percent == 25.5)
        #expect(c.context?.categories.messages == 30000)
        #expect(c.context?.categories.memory == nil)
        #expect(c.context?.categories.system == 10000)

        stub(#"{"task_id":"t1","session_id":"","provider":"anthropic","live":false,"measured_at":null,"source":"bridge","context":null}"#)
        let empty = try await parityClient().taskContext(taskID: "t1")
        #expect(empty.live == false)
        #expect(empty.context == nil)
        #expect(empty.measuredAt == nil)
    }

    @Test("setHeraKanban posts the status to the orchestrator")
    func heraKanbanRequest() async throws {
        stub(#"{"ok":true}"#)
        try await parityClient().setHeraKanban(orchID: 7, status: "backlog")
        expectRequest("POST", "/api/hera/orchestrators/7/kanban")
        #expect(try bodyObject() as? [String: String] == ["status": "backlog"])
    }

    @Test("setHeraRoleStatus posts the status to the role")
    func heraRoleStatusRequest() async throws {
        stub(#"{"ok":true}"#)
        try await parityClient().setHeraRoleStatus(roleID: 12, status: "done")
        expectRequest("POST", "/api/hera/roles/12/status")
        #expect(try bodyObject() as? [String: String] == ["status": "done"])
    }

    @Test("heraNukePreview decodes the name and counts")
    func heraNukePreviewRequest() async throws {
        stub(#"{"name":"build","preview":{"orchestrators":2,"agents":5,"worktrees":4,"preserved":1}}"#)
        let p = try await parityClient().heraNukePreview(orchID: 7)
        expectRequest("GET", "/api/hera/orchestrators/7/nuke-preview")
        #expect(p.name == "build")
        #expect(p.preview == HeraNukeCounts(orchestrators: 2, agents: 5, worktrees: 4, preserved: 1))
    }

    @Test("nukeHeraOrchestrator posts without a body and returns the counts")
    func heraNukeOrchRequest() async throws {
        stub(#"{"ok":true,"preview":{"orchestrators":1,"agents":2,"worktrees":2,"preserved":0}}"#)
        let counts = try await parityClient().nukeHeraOrchestrator(orchID: 7)
        expectRequest("POST", "/api/hera/orchestrators/7/nuke")
        #expect(MockURLProtocol.lastBody == nil)
        #expect(counts.agents == 2)
    }

    @Test("nukeHeraRole posts without a body")
    func heraNukeRoleRequest() async throws {
        stub(#"{"ok":true}"#)
        try await parityClient().nukeHeraRole(roleID: 12)
        expectRequest("POST", "/api/hera/roles/12/nuke")
        #expect(MockURLProtocol.lastBody == nil)
    }

    @Test("a refused nuke surfaces the HTTP status")
    func heraNukeRefused() async throws {
        stub(#"{"error":"master token required"}"#, status: 403)
        await #expect(throws: ArgusError.http(status: 403, body: "master token required")) {
            try await parityClient().nukeHeraRole(roleID: 12)
        }
    }

    @Test("heraMessages pages by before_id and decodes nullable fields")
    func heraMessagesRequest() async throws {
        stub(#"""
        {"messages":[
          {"id":41,"source":"hera","from_role_id":3,"from_name":"coord","to_role_id":9,"to_name":"worker-a",
           "body":"line one\nline two","tldr":"do it","in_reply_to":null,"sent_at":"2026-12-02T10:00:00.123456789Z",
           "read_at":null,"delivery_mode":"notify","delivered_at":null},
          {"id":42,"source":"hera","from_role_id":9,"from_name":"worker-a","to_role_id":3,"to_name":"(deleted role)",
           "body":"done","tldr":"","in_reply_to":41,"sent_at":"2026-12-02T10:05:00Z",
           "read_at":"2026-12-02T10:06:00Z","delivery_mode":"inbox","delivered_at":"2026-12-02T10:05:01Z"}],
         "next_before_id":41}
        """#)
        let page = try await parityClient().heraMessages(taskID: "t1", limit: 2, beforeID: 50)
        expectRequest("GET", "/api/tasks/t1/hera-messages", query: "limit=2&before_id=50")
        #expect(page.messages.count == 2)
        #expect(page.messages[0].id == 41)
        #expect(page.messages[0].body == "line one\nline two")
        #expect(page.messages[0].inReplyTo == nil)
        #expect(page.messages[0].readAt == nil)
        #expect(page.messages[0].deliveredAt == nil)
        #expect(page.messages[1].inReplyTo == 41)
        #expect(page.messages[1].toName == "(deleted role)")
        #expect(page.messages[1].readAt == "2026-12-02T10:06:00Z")
        #expect(page.messages[1].deliveryMode == "inbox")
        #expect(page.nextBeforeID == 41)
    }

    @Test("heraMessages decodes the last page with no query")
    func heraMessagesLastPage() async throws {
        stub(#"{"messages":[],"next_before_id":null}"#)
        let page = try await parityClient().heraMessages(taskID: "t1")
        expectRequest("GET", "/api/tasks/t1/hera-messages")
        #expect(page.messages.isEmpty)
        #expect(page.nextBeforeID == nil)
    }

    @Test("discardFile posts path and delete_untracked, leaving scope to the daemon")
    func discardFileRequest() async throws {
        stub(#"{"path":"a/b.go","discarded":true,"scope":"local"}"#)
        let r = try await parityClient().discardFile(taskID: "t1", path: "a/b.go", deleteUntracked: true)
        expectRequest("POST", "/api/tasks/t1/git/discard")
        let obj = try bodyObject()
        #expect(obj.count == 2)
        #expect(obj["path"] as? String == "a/b.go")
        #expect(obj["delete_untracked"] as? Bool == true)
        #expect(r == GitDiscardResult(path: "a/b.go", discarded: true, scope: "local"))
    }

    @Test("discardFile defaults delete_untracked to false and surfaces a refusal")
    func discardFileRefused() async throws {
        stub(#"{"error":"file is not in HEAD; set delete_untracked to remove it","code":"untracked_requires_delete"}"#, status: 409)
        await #expect(throws: ArgusError.http(status: 409, body: "file is not in HEAD; set delete_untracked to remove it")) {
            _ = try await parityClient().discardFile(taskID: "t1", path: "new.txt")
        }
        #expect(try bodyObject()["delete_untracked"] as? Bool == false)
    }

    @Test("stopAllSessions posts without a body and returns the count")
    func stopAllRequest() async throws {
        stub(#"{"stopped":3}"#)
        let n = try await parityClient().stopAllSessions()
        expectRequest("POST", "/api/sessions/stop-all")
        #expect(MockURLProtocol.lastBody == nil)
        #expect(n == 3)
    }

    @Test("daemonRuntime decodes nullable hashes and the boot id")
    func daemonRuntimeRequest() async throws {
        stub(#"""
        {"boot_id":"b-1","daemon":{"hash":"abc","booted_at":"2026-12-02T09:00:00Z","state":"current"},
         "installed":{"hash":null},"supervisor":{"hash":"def","state":"unknown","compatibility":"compatible"},
         "restart_supported":true}
        """#)
        let rt = try await parityClient().daemonRuntime()
        expectRequest("GET", "/api/runtime")
        #expect(rt.bootID == "b-1")
        #expect(rt.daemon.hash == "abc")
        #expect(rt.daemon.bootedAt == "2026-12-02T09:00:00Z")
        #expect(rt.daemon.state == "current")
        #expect(rt.installed.hash == nil)
        #expect(rt.supervisor.compatibility == "compatible")
        #expect(rt.restartSupported == true)
    }

    @Test("restartDaemon posts expected_boot_id and decodes the 202 body")
    func restartDaemonRequest() async throws {
        stub(#"{"restart_requested":true,"boot_id":"b-1"}"#, status: 202)
        let r = try await parityClient().restartDaemon(expectedBootID: "b-1")
        expectRequest("POST", "/api/daemon/restart")
        #expect(try bodyObject() as? [String: String] == ["expected_boot_id": "b-1"])
        #expect(r == DaemonRestartResult(restartRequested: true, bootID: "b-1"))
    }

    @Test("restartDaemon surfaces a stale boot id as a 409")
    func restartDaemonStale() async throws {
        stub(#"{"error":"boot_id_changed","boot_id":"b-2"}"#, status: 409)
        await #expect(throws: ArgusError.http(status: 409, body: "boot_id_changed")) {
            _ = try await parityClient().restartDaemon(expectedBootID: "b-1")
        }
    }

    @Test("projectNames unwraps the names envelope")
    func projectNamesRequest() async throws {
        stub(#"{"projects":["argus","web"]}"#)
        let names = try await parityClient().projectNames()
        expectRequest("GET", "/api/projects")
        #expect(names == ["argus", "web"])
    }

    @Test("projects hits /api/projects/full and decodes sparse entries")
    func projectsRequest() async throws {
        stub(#"""
        {"projects":[
          {"name":"argus","path":"/src/argus","branch":"master","backend":"claude","profile":"strict",
           "sandbox":{"enabled":null,"deny_read":[],"extra_write":["/tmp/x"],"allow_apple_events":[]}},
          {"name":"web","path":"/src/web","profile":""}]}
        """#)
        let ps = try await parityClient().projects()
        expectRequest("GET", "/api/projects/full")
        #expect(ps.count == 2)
        #expect(ps[0].branch == "master")
        #expect(ps[0].sandbox != nil)
        #expect(ps[1].name == "web")
        #expect(ps[1].backend == nil)
        #expect(ps[1].sandbox == nil)
    }
}

extension ModelDecodeTests {
    private func parityDecode<T: Decodable>(_ type: T.Type, _ json: String) throws -> T {
        try JSONDecoder().decode(T.self, from: Data(json.utf8))
    }

    // Shape: internal/api/hera.go heraRoleJSON with tiering fields.
    @Test("HeraRole decodes board_unread, archetype, effective model and context")
    func heraRoleTiering() throws {
        let role = try parityDecode(HeraRole.self, #"""
        {"board_unread":3,"role_id":10,"orch_id":1,"name":"w","kind":"worker","status":"working",
         "task_id":"t1","task_name":"T","task_status":"in_progress","live":true,"ready_to_close":false,
         "archived":false,"needs_input":false,"cost_usd":1.25,"archetype":"code_slice",
         "model_resolution":{"requested_model":"","effective_model":"opus","effort":"high","source":"profile","basis":"current_config","profile":"default","warning":null},
         "context":{"tokens":80000,"denominator_tokens":200000,"denominator_kind":"worker_window","percent":40,"observed_at":null}}
        """#)
        #expect(role.boardUnread == 3)
        #expect(role.archetype == "code_slice")
        #expect(role.effectiveModel == "opus")
        #expect(role.context == HeraRoleContext(tokens: 80000, denominatorTokens: 200000,
                                               denominatorKind: "worker_window", percent: 40))
        #expect(role.contextPercent == 40)
    }

    @Test("HeraRole decodes null model and context, and an unknown denominator")
    func heraRoleTieringNulls() throws {
        let unresolved = try parityDecode(HeraRole.self, #"""
        {"board_unread":0,"role_id":10,"orch_id":1,"name":"w","kind":"worker","status":"",
         "task_id":"","task_name":"","task_status":"","live":false,"ready_to_close":false,
         "archived":false,"needs_input":false,"archetype":"",
         "model_resolution":{"requested_model":"","effective_model":null,"effort":"","source":"","basis":"","profile":"","warning":null},
         "context":null}
        """#)
        #expect(unresolved.effectiveModel == nil)
        #expect(unresolved.context == nil)
        #expect(unresolved.contextPercent == nil)

        let noBudget = try parityDecode(HeraRoleContext.self,
            #"{"tokens":500,"denominator_tokens":null,"denominator_kind":"coordinator_recycle_budget","percent":null,"observed_at":null}"#)
        #expect(noBudget.tokens == 500)
        #expect(noBudget.denominatorTokens == nil)
        #expect(noBudget.percent == nil)
    }

    @Test("HeraRole from an older daemon defaults the tiering fields")
    func heraRoleOlderDaemon() throws {
        let role = try parityDecode(HeraRole.self, #"""
        {"role_id":10,"orch_id":1,"name":"w","kind":"worker","status":"idle",
         "task_id":"","task_name":"","task_status":"","live":false,"ready_to_close":false,
         "archived":false,"needs_input":false}
        """#)
        #expect(role == HeraRole(roleID: 10, orchID: 1, name: "w", kind: "worker", status: "idle"))
        #expect(role.boardUnread == 0)
        #expect(role.archetype == "")
    }
}
