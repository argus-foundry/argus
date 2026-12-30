import Foundation

/// One selectable option of a structured decision (`db.HeraBoardOption`).
public struct HeraBoardOption: Sendable, Equatable, Identifiable, Decodable {
    public let id: String
    public let label: String
    public let summary: String
    public let upside: String
    public let downside: String

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        summary = try c.decodeIfPresent(String.self, forKey: .summary) ?? ""
        upside = try c.decodeIfPresent(String.self, forKey: .upside) ?? ""
        downside = try c.decodeIfPresent(String.self, forKey: .downside) ?? ""
    }

    enum CodingKeys: String, CodingKey { case id, label, summary, upside, downside }
}

/// The options block of a structured decision (`db.HeraBoardStructure`).
public struct HeraBoardStructure: Sendable, Equatable, Decodable {
    public let options: [HeraBoardOption]
    /// An option ID, or "" when the coordinator made no recommendation.
    public let recommended: String
    public let reason: String

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        options = try c.decodeIfPresent([HeraBoardOption].self, forKey: .options) ?? []
        recommended = try c.decodeIfPresent(String.self, forKey: .recommended) ?? ""
        reason = try c.decodeIfPresent(String.self, forKey: .reason) ?? ""
    }

    enum CodingKeys: String, CodingKey { case options, recommended, reason }
}

/// Why the human returned an action or todo without doing it (`db.HeraBoardSentBack`).
public struct HeraBoardSentBack: Sendable, Equatable, Decodable {
    /// The parts of an annotation a reason can be read from.
    public struct Annotation: Sendable, Equatable, Decodable {
        public let type: String?
        public let quote: String?
        public let comment: String?
    }

    public let note: String
    public let annotations: [Annotation]
    public let images: Int

    /// Never empty, mirroring the daemon's `Reason()`.
    public var reason: String {
        let trim = { (s: String) in s.trimmingCharacters(in: .whitespacesAndNewlines) }
        if !trim(note).isEmpty { return trim(note) }
        if let comment = annotations.lazy.map({ trim($0.comment ?? "") }).first(where: { !$0.isEmpty }) {
            return comment
        }
        if let quoted = annotations.first(where: { !trim($0.quote ?? "").isEmpty }) {
            return "\(quoted.type ?? ""): \(trim(quoted.quote ?? ""))"
        }
        return images > 0 ? "see \(images) attached image(s)" : "no reason recorded"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
        annotations = try c.decodeIfPresent([Annotation].self, forKey: .annotations) ?? []
        images = try c.decodeIfPresent(Int.self, forKey: .images) ?? 0
    }

    enum CodingKeys: String, CodingKey { case note, annotations, images }
}

/// A curated human-attention item on a coordinator's board (`db.HeraBoardItem`).
public struct HeraBoardItem: Sendable, Equatable, Identifiable, Decodable {
    public let id: Int64
    public let roleID: Int64
    /// `decision` | `fyi` | `action` | `todo`.
    public let kind: String
    public let subject: String
    public let body: String
    /// RFC3339 timestamps. Echo `updatedAt` verbatim as `expectedUpdatedAt` on
    /// every write: it is the item's revision token.
    public let createdAt: String
    public let updatedAt: String
    public let read: Bool
    /// RFC3339; nil unless deferred.
    public let deferredAt: String?
    public let resolved: Bool
    public let resolvedBy: String
    public let resolutionNote: String
    public let resolutionChoice: String
    public let blocking: Bool
    public let trigger: String
    public let triggerPending: Bool
    public let command: String
    public let structured: HeraBoardStructure?
    public let residentApproval: Bool
    /// Resident approval state; "" for an ordinary item.
    public let approvalState: String
    /// Non-nil while the human has returned an action or todo: it is not done.
    public let sentBack: HeraBoardSentBack?

    public var isDeferred: Bool { deferredAt != nil }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(Int64.self, forKey: .id)
        roleID = try c.decodeIfPresent(Int64.self, forKey: .roleID) ?? 0
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        subject = try c.decodeIfPresent(String.self, forKey: .subject) ?? ""
        body = try c.decodeIfPresent(String.self, forKey: .body) ?? ""
        createdAt = try c.decodeIfPresent(String.self, forKey: .createdAt) ?? ""
        updatedAt = try c.decodeIfPresent(String.self, forKey: .updatedAt) ?? ""
        read = try c.decodeIfPresent(Bool.self, forKey: .read) ?? false
        deferredAt = try c.decodeIfPresent(String.self, forKey: .deferredAt)
        resolved = try c.decodeIfPresent(Bool.self, forKey: .resolved) ?? false
        resolvedBy = try c.decodeIfPresent(String.self, forKey: .resolvedBy) ?? ""
        resolutionNote = try c.decodeIfPresent(String.self, forKey: .resolutionNote) ?? ""
        resolutionChoice = try c.decodeIfPresent(String.self, forKey: .resolutionChoice) ?? ""
        blocking = try c.decodeIfPresent(Bool.self, forKey: .blocking) ?? false
        trigger = try c.decodeIfPresent(String.self, forKey: .trigger) ?? ""
        triggerPending = try c.decodeIfPresent(Bool.self, forKey: .triggerPending) ?? false
        command = try c.decodeIfPresent(String.self, forKey: .command) ?? ""
        structured = try c.decodeIfPresent(HeraBoardStructure.self, forKey: .structured)
        residentApproval = try c.decodeIfPresent(Bool.self, forKey: .residentApproval) ?? false
        approvalState = try c.decodeIfPresent(String.self, forKey: .approvalState) ?? ""
        sentBack = try c.decodeIfPresent(HeraBoardSentBack.self, forKey: .sentBack)
    }

    enum CodingKeys: String, CodingKey {
        case id, kind, subject, body, read, resolved, blocking, trigger, command, structured
        case roleID = "role_id"
        case createdAt = "created_at"
        case updatedAt = "updated_at"
        case deferredAt = "deferred_at"
        case resolvedBy = "resolved_by"
        case resolutionNote = "resolution_note"
        case resolutionChoice = "resolution_choice"
        case triggerPending = "trigger_pending"
        case residentApproval = "resident_approval"
        case approvalState = "approval_state"
        case sentBack = "sent_back"
    }
}

/// `GET /api/hera/roles/{id}/board`.
public struct HeraBoard: Sendable, Equatable, Decodable {
    public let items: [HeraBoardItem]
    public let unreadCount: Int
    public let deferredCount: Int

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        items = try c.decodeIfPresent([HeraBoardItem].self, forKey: .items) ?? []
        unreadCount = try c.decodeIfPresent(Int.self, forKey: .unreadCount) ?? 0
        deferredCount = try c.decodeIfPresent(Int.self, forKey: .deferredCount) ?? 0
    }

    enum CodingKeys: String, CodingKey {
        case items
        case unreadCount = "unread_count"
        case deferredCount = "deferred_count"
    }
}

/// The body of a successful read-state / defer / dismiss write.
public struct HeraBoardWriteResult: Sendable, Equatable, Decodable {
    public let item: HeraBoardItem?
    public let unreadCount: Int

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        item = try c.decodeIfPresent(HeraBoardItem.self, forKey: .item)
        unreadCount = try c.decodeIfPresent(Int.self, forKey: .unreadCount) ?? 0
    }

    enum CodingKeys: String, CodingKey {
        case item
        case unreadCount = "unread_count"
    }
}

/// `GET /api/hera/roles/{id}/board/decide-items`: the mixed open board.
public struct HeraDecideItems: Sendable, Equatable, Decodable {
    public let roleID: Int64
    public let orchestrator: String
    public let coordinator: String
    public let decisions: Int
    public let fyis: Int
    public let actions: Int
    public let todos: Int
    public let deferredCount: Int
    public let items: [HeraBoardItem]

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        roleID = try c.decodeIfPresent(Int64.self, forKey: .roleID) ?? 0
        orchestrator = try c.decodeIfPresent(String.self, forKey: .orchestrator) ?? ""
        coordinator = try c.decodeIfPresent(String.self, forKey: .coordinator) ?? ""
        decisions = try c.decodeIfPresent(Int.self, forKey: .decisions) ?? 0
        fyis = try c.decodeIfPresent(Int.self, forKey: .fyis) ?? 0
        actions = try c.decodeIfPresent(Int.self, forKey: .actions) ?? 0
        todos = try c.decodeIfPresent(Int.self, forKey: .todos) ?? 0
        deferredCount = try c.decodeIfPresent(Int.self, forKey: .deferredCount) ?? 0
        items = try c.decodeIfPresent([HeraBoardItem].self, forKey: .items) ?? []
    }

    enum CodingKeys: String, CodingKey {
        case orchestrator, coordinator, decisions, fyis, actions, todos, items
        case roleID = "role_id"
        case deferredCount = "deferred_count"
    }
}

/// `GET /api/hera/roles/{id}/board/decisions`: open, undeferred decisions only.
public struct HeraDecisions: Sendable, Equatable, Decodable {
    public let roleID: Int64
    public let coordinator: String
    public let items: [HeraBoardItem]

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        roleID = try c.decodeIfPresent(Int64.self, forKey: .roleID) ?? 0
        coordinator = try c.decodeIfPresent(String.self, forKey: .coordinator) ?? ""
        items = try c.decodeIfPresent([HeraBoardItem].self, forKey: .items) ?? []
    }

    enum CodingKeys: String, CodingKey {
        case coordinator, items
        case roleID = "role_id"
    }
}

/// One answer in `POST .../board/answers`. A plain answer carries `choice`
/// (an option ID, or `"other"` with a non-blank `note`). `action: "comment"`
/// records feedback without resolving: it needs a note and no choice. Any
/// answer with `actionID` or `action: "comment"` is durable and must carry a
/// unique `actionID` matching `[A-Za-z0-9_-]{1,128}`; a replay of an identical
/// answer is idempotent.
public struct HeraDecisionAnswer: Sendable, Equatable, Encodable {
    public let itemID: Int64
    /// The item's `updatedAt`, verbatim.
    public let expectedUpdatedAt: String
    public let choice: String
    public let note: String
    public let action: String?
    public let actionID: String?

    public init(itemID: Int64, expectedUpdatedAt: String, choice: String, note: String = "",
                action: String? = nil, actionID: String? = nil) {
        self.itemID = itemID
        self.expectedUpdatedAt = expectedUpdatedAt
        self.choice = choice
        self.note = note
        self.action = action
        self.actionID = actionID
    }

    enum CodingKeys: String, CodingKey {
        case choice, note, action
        case itemID = "item_id"
        case expectedUpdatedAt = "expected_updated_at"
        case actionID = "action_id"
    }
}

/// The per-item outcome of an answers batch.
public struct HeraDecisionAnswerResult: Sendable, Equatable, Decodable {
    public let itemID: Int64
    public let actionID: String?
    /// `resolved` | `commented` | `conflict` | `already_resolved` | `not_found` |
    /// `invalid`. `conflict` carries the fresh `item`: re-render and re-answer.
    public let outcome: String
    public let item: HeraBoardItem?

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        itemID = try c.decode(Int64.self, forKey: .itemID)
        actionID = try c.decodeIfPresent(String.self, forKey: .actionID)
        outcome = try c.decodeIfPresent(String.self, forKey: .outcome) ?? ""
        item = try c.decodeIfPresent(HeraBoardItem.self, forKey: .item)
    }

    enum CodingKeys: String, CodingKey {
        case outcome, item
        case itemID = "item_id"
        case actionID = "action_id"
    }
}

/// `POST .../board/answers` response.
public struct HeraDecisionAnswerResponse: Sendable, Equatable, Decodable {
    public let results: [HeraDecisionAnswerResult]
    public let unreadCount: Int

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        results = try c.decodeIfPresent([HeraDecisionAnswerResult].self, forKey: .results) ?? []
        unreadCount = try c.decodeIfPresent(Int.self, forKey: .unreadCount) ?? 0
    }

    enum CodingKeys: String, CodingKey {
        case results
        case unreadCount = "unread_count"
    }
}

/// One coordinator row in the decision navigation / counts responses
/// (`heramodel.BoardCoordinator`), in rail order.
public struct HeraBoardCoordinator: Sendable, Equatable, Identifiable, Decodable {
    public let roleID: Int64
    public let parentRoleID: Int64?
    public let orchestrator: String
    public let coordinator: String
    public let decisions: Int
    public let fyis: Int
    public let actions: Int
    public let todos: Int
    public let readyActions: Int
    public let deferred: Int
    /// Sent-back actions and todos waiting on the agent; not part of ``total``.
    public let returned: Int

    public var id: Int64 { roleID }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        roleID = try c.decode(Int64.self, forKey: .roleID)
        parentRoleID = try c.decodeIfPresent(Int64.self, forKey: .parentRoleID)
        orchestrator = try c.decodeIfPresent(String.self, forKey: .orchestrator) ?? ""
        coordinator = try c.decodeIfPresent(String.self, forKey: .coordinator) ?? ""
        decisions = try c.decodeIfPresent(Int.self, forKey: .decisions) ?? 0
        fyis = try c.decodeIfPresent(Int.self, forKey: .fyis) ?? 0
        actions = try c.decodeIfPresent(Int.self, forKey: .actions) ?? 0
        todos = try c.decodeIfPresent(Int.self, forKey: .todos) ?? 0
        readyActions = try c.decodeIfPresent(Int.self, forKey: .readyActions) ?? 0
        deferred = try c.decodeIfPresent(Int.self, forKey: .deferred) ?? 0
        returned = try c.decodeIfPresent(Int.self, forKey: .returned) ?? 0
    }

    enum CodingKeys: String, CodingKey {
        case orchestrator, coordinator, decisions, fyis, actions, todos, deferred, returned
        case roleID = "role_id"
        case parentRoleID = "parent_role_id"
        case readyActions = "ready_actions"
    }
}

/// `GET /api/hera/board/decision-counts`: per-coordinator rows plus totals.
public struct HeraDecisionCounts: Sendable, Equatable, Decodable {
    public let roles: [HeraBoardCoordinator]
    public let decisions: Int
    public let fyis: Int
    public let actions: Int
    public let todos: Int
    public let readyActions: Int
    /// decisions + fyis + readyActions: the badge number.
    public let total: Int

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        roles = try c.decodeIfPresent([HeraBoardCoordinator].self, forKey: .roles) ?? []
        decisions = try c.decodeIfPresent(Int.self, forKey: .decisions) ?? 0
        fyis = try c.decodeIfPresent(Int.self, forKey: .fyis) ?? 0
        actions = try c.decodeIfPresent(Int.self, forKey: .actions) ?? 0
        todos = try c.decodeIfPresent(Int.self, forKey: .todos) ?? 0
        readyActions = try c.decodeIfPresent(Int.self, forKey: .readyActions) ?? 0
        total = try c.decodeIfPresent(Int.self, forKey: .total) ?? 0
    }

    enum CodingKeys: String, CodingKey {
        case roles, decisions, fyis, actions, todos, total
        case readyActions = "ready_actions"
    }
}

/// Why a board write was refused, derived from the HTTP status and message
/// (the client's error body drops the daemon's machine-readable `code`).
public enum HeraBoardWriteFailure: Sendable, Equatable {
    /// 409: the item changed since it was read; reload and retry.
    case revisionConflict
    /// 409: the item is already resolved.
    case alreadyResolved
    /// 404: the role or item no longer exists.
    case notFound
    /// 403: the coordinator is hidden, archived or not in the rail.
    case notVisible
    /// 400: a malformed request or a non-coordinator role.
    case invalid
}

extension ArgusError {
    /// Classifies a board write failure; nil for any other error.
    public var heraBoardWriteFailure: HeraBoardWriteFailure? {
        guard case let .http(status, body) = self else { return nil }
        switch status {
        case 400: return .invalid
        case 403: return .notVisible
        case 404: return .notFound
        case 409:
            return body.localizedCaseInsensitiveContains("resolved") ? .alreadyResolved : .revisionConflict
        default: return nil
        }
    }
}
