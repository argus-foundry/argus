import Foundation

/// One hera role in the read-only roster (`heraRoleJSON` in
/// `internal/api/hera.go`).
public struct HeraRole: Sendable, Equatable, Identifiable, Decodable {
    public let roleID: Int64
    public let orchID: Int64
    public let name: String
    /// `coordinator` | `worker` | `freelance`.
    public let kind: String
    /// `idle` | `working` | `blocked` | `done`; "" when no status row.
    public let status: String
    /// Live binding's argus task, or "" when unbound.
    public let taskID: String
    /// Bound task's display name, or "".
    public let taskName: String
    /// Bound task's workflow status, or "".
    public let taskStatus: String
    /// Whether the role has a live binding.
    public let live: Bool
    /// Bound task carries `meta:hera.ready_to_close=true`.
    public let readyToClose: Bool
    /// Role's `archived_at` is set.
    public let archived: Bool
    /// Mirrors the same daemon-authoritative idle-detection signal that drives
    /// `GET /api/tasks` and the SSE events stream (`add-mac-hera-rail-toggle`).
    public let needsInput: Bool

    /// Unread board items addressed to this role; 0 from an older daemon.
    public let boardUnread: Int
    /// Open blocking items on this role's board, read or unread; 0 when none.
    public let boardBlockers: Int
    /// Diligence archetype, or "" when none.
    public let archetype: String
    /// `model_resolution.effective_model`; nil when unresolved.
    public let effectiveModel: String?
    /// Last observed context size; nil when never observed.
    public let context: HeraRoleContext?

    public var id: Int64 { roleID }

    /// 0-100 fill against the role kind's denominator, when known.
    public var contextPercent: Int? { context?.percent }

    enum CodingKeys: String, CodingKey {
        case roleID = "role_id"
        case orchID = "orch_id"
        case name, kind, status, live, archived, archetype, context
        case taskID = "task_id"
        case taskName = "task_name"
        case taskStatus = "task_status"
        case readyToClose = "ready_to_close"
        case needsInput = "needs_input"
        case boardUnread = "board_unread"
        case boardBlockers = "board_blockers"
        case modelResolution = "model_resolution"
    }

    private struct ModelResolution: Decodable {
        let effectiveModel: String?
        enum CodingKeys: String, CodingKey { case effectiveModel = "effective_model" }
    }

    public init(roleID: Int64, orchID: Int64, name: String, kind: String, status: String = "",
                taskID: String = "", taskName: String = "", taskStatus: String = "",
                live: Bool = false, readyToClose: Bool = false, archived: Bool = false,
                needsInput: Bool = false, boardUnread: Int = 0, boardBlockers: Int = 0, archetype: String = "",
                effectiveModel: String? = nil, context: HeraRoleContext? = nil) {
        self.roleID = roleID
        self.orchID = orchID
        self.name = name
        self.kind = kind
        self.status = status
        self.taskID = taskID
        self.taskName = taskName
        self.taskStatus = taskStatus
        self.live = live
        self.readyToClose = readyToClose
        self.archived = archived
        self.needsInput = needsInput
        self.boardUnread = boardUnread
        self.boardBlockers = boardBlockers
        self.archetype = archetype
        self.effectiveModel = effectiveModel
        self.context = context
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        roleID = try c.decode(Int64.self, forKey: .roleID)
        orchID = try c.decode(Int64.self, forKey: .orchID)
        name = try c.decode(String.self, forKey: .name)
        kind = try c.decode(String.self, forKey: .kind)
        status = try c.decode(String.self, forKey: .status)
        taskID = try c.decode(String.self, forKey: .taskID)
        taskName = try c.decode(String.self, forKey: .taskName)
        taskStatus = try c.decode(String.self, forKey: .taskStatus)
        live = try c.decode(Bool.self, forKey: .live)
        readyToClose = try c.decode(Bool.self, forKey: .readyToClose)
        archived = try c.decode(Bool.self, forKey: .archived)
        needsInput = try c.decode(Bool.self, forKey: .needsInput)
        boardUnread = try c.decodeIfPresent(Int.self, forKey: .boardUnread) ?? 0
        boardBlockers = try c.decodeIfPresent(Int.self, forKey: .boardBlockers) ?? 0
        archetype = try c.decodeIfPresent(String.self, forKey: .archetype) ?? ""
        effectiveModel = try c.decodeIfPresent(ModelResolution.self, forKey: .modelResolution)?.effectiveModel
        context = try c.decodeIfPresent(HeraRoleContext.self, forKey: .context)
    }
}

/// A role's last observed context size (`roleContextJSON`).
public struct HeraRoleContext: Sendable, Equatable, Decodable {
    public let tokens: Int
    public let denominatorTokens: Int?
    /// `worker_window` | `coordinator_recycle_budget`.
    public let denominatorKind: String
    /// 0-100; nil when the denominator is unknown.
    public let percent: Int?

    public init(tokens: Int, denominatorTokens: Int? = nil, denominatorKind: String = "", percent: Int? = nil) {
        self.tokens = tokens
        self.denominatorTokens = denominatorTokens
        self.denominatorKind = denominatorKind
        self.percent = percent
    }

    enum CodingKeys: String, CodingKey {
        case tokens, percent
        case denominatorTokens = "denominator_tokens"
        case denominatorKind = "denominator_kind"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        tokens = try c.decodeIfPresent(Int.self, forKey: .tokens) ?? 0
        denominatorTokens = try c.decodeIfPresent(Int.self, forKey: .denominatorTokens)
        denominatorKind = try c.decodeIfPresent(String.self, forKey: .denominatorKind) ?? ""
        percent = try c.decodeIfPresent(Int.self, forKey: .percent)
    }
}

/// One orchestrator with its coordinator + worker roles (`heraOrchJSON`).
/// Freelance-kind roles are hoisted into ``HeraRoster/freelance``.
public struct HeraOrchestrator: Sendable, Equatable, Identifiable, Decodable {
    public let id: Int64
    public let name: String
    public let pinned: Bool
    public let archived: Bool
    /// `active` | `backlog` | `blocked` | `done` (`add-hera-kanban-status`);
    /// always non-empty. Independent of nesting — set as-is regardless of
    /// whether this orchestrator is top-level or bridge-nested.
    public let kanbanStatus: String
    public let roles: [HeraRole]
    /// Non-nil identifies the parent orchestrator/role this orchestrator is
    /// nested beneath via a worker→coordinator bridge; both nil when this
    /// orchestrator is top-level (`add-mac-hera-rail-toggle`).
    public let bridgeParentOrchID: Int64?
    public let bridgeParentRoleID: Int64?
    /// True when any role in this orchestrator's subtree — including nested
    /// sub-orchestrators reached via bridges — currently needs input.
    public let subtreeNeedsInput: Bool

    enum CodingKeys: String, CodingKey {
        case id, name, pinned, archived, roles
        case kanbanStatus = "kanban_status"
        case bridgeParentOrchID = "bridge_parent_orch_id"
        case bridgeParentRoleID = "bridge_parent_role_id"
        case subtreeNeedsInput = "subtree_needs_input"
    }
}

/// The full read-only hera roster from `GET /api/hera` (`heraJSON`).
public struct HeraRoster: Sendable, Equatable, Decodable {
    public let orchestrators: [HeraOrchestrator]
    public let freelance: [HeraRole]
}
