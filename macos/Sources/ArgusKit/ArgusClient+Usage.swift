import Foundation

extension ArgusClient {
    /// `GET /api/usage` — cached provider quota readings; never starts a probe.
    public func usage() async throws -> ProviderUsage {
        try await getDecoding("/api/usage")
    }

    /// `GET /api/tasks/{id}/usage` — token counters for the task's current
    /// session (or `sessionID`). `limit` is capped at 200 server-side; pass a
    /// prior page's `nextCursor` as `before`.
    public func taskUsage(taskID: String, limit: Int? = nil, before: String? = nil,
                          sessionID: String? = nil) async throws -> TaskUsage {
        var q: [URLQueryItem] = []
        if let limit, limit > 0 { q.append(.init(name: "limit", value: String(limit))) }
        if let before, !before.isEmpty { q.append(.init(name: "before", value: before)) }
        if let sessionID, !sessionID.isEmpty { q.append(.init(name: "session_id", value: sessionID)) }
        return try await getDecoding("/api/tasks/\(pc(taskID))/usage", query: q)
    }

    /// `GET /api/tasks/{id}/context` — the task's measured context-window fill.
    public func taskContext(taskID: String) async throws -> TaskContext {
        try await getDecoding("/api/tasks/\(pc(taskID))/context")
    }
}
