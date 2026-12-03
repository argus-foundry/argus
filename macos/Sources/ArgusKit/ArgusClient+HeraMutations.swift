import Foundation

extension ArgusClient {
    private struct NukeOrchResponse: Decodable { let preview: HeraNukeCounts }

    /// `POST /api/hera/orchestrators/{id}/kanban` — `status` is one of
    /// active/backlog/blocked/done. Top-level orchestrators only (400 when nested).
    public func setHeraKanban(orchID: Int64, status: String) async throws {
        try await sendVoid("POST", "/api/hera/orchestrators/\(orchID)/kanban", body: ["status": status])
    }

    /// `POST /api/hera/roles/{id}/status` — `status` is one of
    /// idle/working/blocked/done.
    public func setHeraRoleStatus(roleID: Int64, status: String) async throws {
        try await sendVoid("POST", "/api/hera/roles/\(roleID)/status", body: ["status": status])
    }

    /// `GET /api/hera/orchestrators/{id}/nuke-preview` — what a nuke of this
    /// orchestrator's whole bridge subtree would act on; mutates nothing.
    public func heraNukePreview(orchID: Int64) async throws -> HeraNukePreview {
        try await getDecoding("/api/hera/orchestrators/\(orchID)/nuke-preview")
    }

    /// `POST /api/hera/orchestrators/{id}/nuke` — nukes the whole bridge
    /// subtree. Master token only (403); 409 when a graduation or reclaim is
    /// pending. Returns what was acted on.
    @discardableResult
    public func nukeHeraOrchestrator(orchID: Int64) async throws -> HeraNukeCounts {
        let resp: NukeOrchResponse = try await sendDecoding("POST", "/api/hera/orchestrators/\(orchID)/nuke")
        return resp.preview
    }

    /// `POST /api/hera/roles/{id}/nuke` — nukes one role. Master token only.
    public func nukeHeraRole(roleID: Int64) async throws {
        try await sendVoid("POST", "/api/hera/roles/\(roleID)/nuke")
    }

    /// `GET /api/tasks/{id}/hera-messages` — read-only history; never acks.
    /// `limit` is 1-500 (default 100); pass a prior page's `nextBeforeID` as
    /// `beforeID` to page back.
    public func heraMessages(taskID: String, limit: Int? = nil,
                             beforeID: Int64? = nil) async throws -> HeraMessagePage {
        var q: [URLQueryItem] = []
        if let limit, limit > 0 { q.append(.init(name: "limit", value: String(limit))) }
        if let beforeID, beforeID > 0 { q.append(.init(name: "before_id", value: String(beforeID))) }
        return try await getDecoding("/api/tasks/\(pc(taskID))/hera-messages", query: q)
    }
}
