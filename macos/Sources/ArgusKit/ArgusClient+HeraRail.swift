import Foundation

/// Which Hera entity a rail verb targets.
public enum HeraTarget: Sendable, Equatable {
    case orchestrator(Int64)
    case role(Int64)

    var path: String {
        switch self {
        case .orchestrator(let id): return "/api/hera/orchestrators/\(id)"
        case .role(let id): return "/api/hera/roles/\(id)"
        }
    }
}

extension ArgusClient {
    /// `POST /api/hera/{orchestrators|roles}/{id}/archive` (or `unarchive`).
    /// Archiving a role is workers-only (400 otherwise) and also stops that
    /// worker's live session in the background; unarchiving never restarts it.
    public func setHeraArchived(_ target: HeraTarget, archived: Bool) async throws {
        try await sendVoid("POST", target.path + (archived ? "/archive" : "/unarchive"))
    }

    /// `POST /api/hera/{orchestrators|roles}/{id}/pin` (or `unpin`).
    public func setHeraPinned(_ target: HeraTarget, pinned: Bool) async throws {
        try await sendVoid("POST", target.path + (pinned ? "/pin" : "/unpin"))
    }

    /// `POST /api/hera/{orchestrators|roles}/{id}/rename`. The name is trimmed
    /// server-side and must be 1-100 characters with no control characters
    /// (400); a name already in use is a 409.
    public func renameHera(_ target: HeraTarget, to name: String) async throws {
        try await sendVoid("POST", target.path + "/rename", body: ["name": name])
    }
}
