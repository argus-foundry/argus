import Foundation

/// One active timer of the resident agent (`db.ResidentTimer`).
public struct ResidentTimer: Sendable, Equatable, Identifiable, Decodable {
    public let id: Int64
    public let note: String
    /// RFC3339 timestamps.
    public let createdAt: String
    public let dueAt: String
    /// Cron expression for a recurring timer; "" for a one-shot.
    public let expression: String
    /// IANA zone of `expression`; "" for a one-shot.
    public let timezone: String
    /// Name of the built-in timer this is; "" for a user-created one.
    public let builtin: String

    public var isRecurring: Bool { !expression.isEmpty }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(Int64.self, forKey: .id)
        note = try c.decodeIfPresent(String.self, forKey: .note) ?? ""
        createdAt = try c.decodeIfPresent(String.self, forKey: .createdAt) ?? ""
        dueAt = try c.decodeIfPresent(String.self, forKey: .dueAt) ?? ""
        expression = try c.decodeIfPresent(String.self, forKey: .expression) ?? ""
        timezone = try c.decodeIfPresent(String.self, forKey: .timezone) ?? ""
        builtin = try c.decodeIfPresent(String.self, forKey: .builtin) ?? ""
    }

    enum CodingKeys: String, CodingKey {
        case id, note, expression, timezone, builtin
        case createdAt = "created_at"
        case dueAt = "due_at"
    }
}
