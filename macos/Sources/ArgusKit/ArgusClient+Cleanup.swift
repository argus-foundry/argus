import Foundation

extension ArgusClient {
    private struct ComputeResponse: Decodable { let computing: Bool }
    private struct CleanBody: Encodable { let scope: String }

    /// `POST /api/maintenance/cleanup-candidates/compute` — starts a background
    /// merge-safety classification pass (a no-op if one is running) and returns
    /// at once. Poll ``cleanupCandidates()`` until `computing` is false. Any
    /// token. Returns whether a pass is running.
    @discardableResult
    public func computeCleanupCandidates() async throws -> Bool {
        let resp: ComputeResponse = try await sendDecoding("POST", "/api/maintenance/cleanup-candidates/compute")
        return resp.computing
    }

    /// `GET /api/maintenance/cleanup-candidates` — the stuck-task backlog with
    /// each task's cached verdict. Any token.
    public func cleanupCandidates() async throws -> CleanupCandidateList {
        try await getDecoding("/api/maintenance/cleanup-candidates")
    }

    /// `POST /api/maintenance/cleanup-candidates/clean` — deletes the tasks in
    /// `scope` along with their worktrees and branches. Master token only (403
    /// otherwise). Acts on the last cached verdicts and does not re-classify, so
    /// call ``computeCleanupCandidates()`` first. Destructive: confirm first.
    @discardableResult
    public func cleanCleanupCandidates(scope: CleanupScope) async throws -> CleanupResult {
        try await sendDecoding("POST", "/api/maintenance/cleanup-candidates/clean",
                               body: CleanBody(scope: scope.rawValue))
    }
}
