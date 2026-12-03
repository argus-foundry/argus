import Foundation

/// What a subtree nuke would act on (`hera.NukePreview`).
public struct HeraNukeCounts: Sendable, Equatable, Decodable {
    public let orchestrators: Int
    public let agents: Int
    public let worktrees: Int
    /// Tasks kept because they are also bound outside the subtree.
    public let preserved: Int
}

/// `GET /api/hera/orchestrators/{id}/nuke-preview`.
public struct HeraNukePreview: Sendable, Equatable, Decodable {
    /// The root orchestrator's name.
    public let name: String
    public let preview: HeraNukeCounts
}

/// One hera message in a task's history (`heraMessageJSON`).
public struct HeraMessage: Sendable, Equatable, Identifiable, Decodable {
    public let id: Int64
    public let source: String
    public let fromRoleID: Int64
    public let fromName: String
    public let toRoleID: Int64
    public let toName: String
    public let body: String
    public let tldr: String
    public let inReplyTo: Int64?
    /// RFC3339 timestamp.
    public let sentAt: String
    /// RFC3339 timestamp; nil while unread.
    public let readAt: String?
    public let deliveryMode: String
    /// RFC3339 timestamp; nil while undelivered.
    public let deliveredAt: String?

    enum CodingKeys: String, CodingKey {
        case id, source, body, tldr
        case fromRoleID = "from_role_id"
        case fromName = "from_name"
        case toRoleID = "to_role_id"
        case toName = "to_name"
        case inReplyTo = "in_reply_to"
        case sentAt = "sent_at"
        case readAt = "read_at"
        case deliveryMode = "delivery_mode"
        case deliveredAt = "delivered_at"
    }
}

/// `GET /api/tasks/{id}/hera-messages`: one page, oldest first.
public struct HeraMessagePage: Sendable, Equatable, Decodable {
    public let messages: [HeraMessage]
    /// Pass as `beforeID` for the next older page; nil when none remain.
    public let nextBeforeID: Int64?

    enum CodingKeys: String, CodingKey {
        case messages
        case nextBeforeID = "next_before_id"
    }
}
