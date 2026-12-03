import Foundation

extension ArgusClient {
    private struct PinBody: Encodable { let pinned: Bool }
    private struct DiscardBody: Encodable {
        let path: String
        let deleteUntracked: Bool
        enum CodingKeys: String, CodingKey {
            case path
            case deleteUntracked = "delete_untracked"
        }
    }
    private struct StopAllResponse: Decodable { let stopped: Int }
    private struct ProjectNamesEnvelope: Decodable { let projects: [String] }
    private struct ProjectsEnvelope: Decodable { let projects: [ProjectInfo] }

    /// `POST /api/tasks/{id}/pin` — the targeted pin write; pinning an
    /// archived task restores it.
    @discardableResult
    public func pinTask(id: String, pinned: Bool) async throws -> PinResult {
        try await sendDecoding("POST", "/api/tasks/\(pc(id))/pin", body: PinBody(pinned: pinned))
    }

    /// `POST /api/tasks/{id}/git/discard` — reverts one worktree-relative
    /// path's local changes. An untracked file is only removed when
    /// `deleteUntracked` is true (409 otherwise).
    @discardableResult
    public func discardFile(taskID: String, path: String,
                            deleteUntracked: Bool = false) async throws -> GitDiscardResult {
        try await sendDecoding("POST", "/api/tasks/\(pc(taskID))/git/discard",
                               body: DiscardBody(path: path, deleteUntracked: deleteUntracked))
    }

    /// `POST /api/sessions/stop-all` — stops every session and moves in-progress
    /// tasks to in_review. Returns the number of tasks moved.
    @discardableResult
    public func stopAllSessions() async throws -> Int {
        let resp: StopAllResponse = try await sendDecoding("POST", "/api/sessions/stop-all")
        return resp.stopped
    }

    /// `GET /api/runtime` — the daemon's boot ID and binary staleness.
    public func daemonRuntime() async throws -> DaemonRuntime {
        try await getDecoding("/api/runtime")
    }

    /// `POST /api/daemon/restart` — replaces the daemon process with the
    /// installed binary. Master token only (403); 409 when `expectedBootID`
    /// is stale or a restart is already pending; 503 when unsupported.
    @discardableResult
    public func restartDaemon(expectedBootID: String) async throws -> DaemonRestartResult {
        try await sendDecoding("POST", "/api/daemon/restart", body: ["expected_boot_id": expectedBootID])
    }

    /// `GET /api/projects` — configured project names, sorted.
    public func projectNames() async throws -> [String] {
        let env: ProjectNamesEnvelope = try await getDecoding("/api/projects")
        return env.projects
    }

    /// `GET /api/projects/full` — full project configs, sorted by name.
    public func projects() async throws -> [ProjectInfo] {
        let env: ProjectsEnvelope = try await getDecoding("/api/projects/full")
        return env.projects
    }
}
