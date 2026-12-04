import Foundation

/// The response from `POST /api/tasks/{id}/pin`. Pinning an archived task
/// restores it, so `archived` can change too.
public struct PinResult: Sendable, Equatable, Decodable {
    public let taskID: String
    public let pinned: Bool
    public let archived: Bool

    enum CodingKeys: String, CodingKey {
        case pinned, archived
        case taskID = "task_id"
    }
}

/// The response from `POST /api/tasks/{id}/git/discard`.
public struct GitDiscardResult: Sendable, Equatable, Decodable {
    public let path: String
    public let discarded: Bool
    public let scope: String
}

/// One binary's identity in `GET /api/runtime`; nil fields are unknown.
public struct DaemonRuntimeProcess: Sendable, Equatable, Decodable {
    public let hash: String?
    /// RFC3339 timestamp; daemon only.
    public let bootedAt: String?
    public let state: String?
    /// Supervisor only.
    public let compatibility: String?

    enum CodingKeys: String, CodingKey {
        case hash, state, compatibility
        case bootedAt = "booted_at"
    }
}

/// `GET /api/runtime`: the running daemon/supervisor versus the installed binary.
public struct DaemonRuntime: Sendable, Equatable, Decodable {
    /// Echo this to ``ArgusClient/restartDaemon(expectedBootID:)``.
    public let bootID: String
    public let daemon: DaemonRuntimeProcess
    public let installed: DaemonRuntimeProcess
    public let supervisor: DaemonRuntimeProcess
    public let restartSupported: Bool

    enum CodingKeys: String, CodingKey {
        case daemon, installed, supervisor
        case bootID = "boot_id"
        case restartSupported = "restart_supported"
    }
}

/// The `202` body from `POST /api/daemon/restart`.
public struct DaemonRestartResult: Sendable, Equatable, Decodable {
    public let restartRequested: Bool
    public let bootID: String

    enum CodingKeys: String, CodingKey {
        case restartRequested = "restart_requested"
        case bootID = "boot_id"
    }
}
