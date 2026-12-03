import Foundation

/// One quota window pair for a Claude account (`accountUsageJSON`). Each
/// window is absent once it has expired or was never read.
public struct UsageWindows: Sendable, Equatable, Decodable {
    public let fiveHourPct: Double?
    /// RFC3339 timestamp.
    public let fiveHourResetsAt: String?
    public let weeklyPct: Double?
    /// RFC3339 timestamp.
    public let weeklyResetsAt: String?

    enum CodingKeys: String, CodingKey {
        case fiveHourPct = "five_hour_pct"
        case fiveHourResetsAt = "five_hour_resets_at"
        case weeklyPct = "weekly_pct"
        case weeklyResetsAt = "weekly_resets_at"
    }
}

/// One Claude account's cached reading (`claudeUsageAccountJSON`).
public struct ClaudeAccountUsage: Sendable, Equatable, Identifiable, Decodable {
    public let name: String
    public let label: String
    /// nil when the daemon holds no live reading for the account.
    public let usage: UsageWindows?

    public var id: String { name }
}

/// Codex's cached weekly reading, default account only (`codexUsageJSON`).
public struct CodexUsage: Sendable, Equatable, Decodable {
    public let weeklyPct: Double
    /// RFC3339 timestamp.
    public let weeklyResetsAt: String?
    /// RFC3339 timestamp.
    public let lastProbedAt: String?

    enum CodingKeys: String, CodingKey {
        case weeklyPct = "weekly_pct"
        case weeklyResetsAt = "weekly_resets_at"
        case lastProbedAt = "last_probed_at"
    }
}

/// `GET /api/usage` (`providerUsageJSON`): cache-only provider quota readings.
public struct ProviderUsage: Sendable, Equatable, Decodable {
    public let claude: [ClaudeAccountUsage]
    /// nil when no Codex reading is cached.
    public let codex: CodexUsage?

    enum CodingKeys: String, CodingKey { case claude, codex }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        claude = try c.decodeIfPresent([ClaudeAccountUsage].self, forKey: .claude) ?? []
        codex = try c.decodeIfPresent(CodexUsage.self, forKey: .codex)
    }
}

/// Session-level token counters (`UsageTotals`). nil is unknown, never zero;
/// `inputTokens` includes `cachedInputTokens`.
public struct UsageTotals: Sendable, Equatable, Decodable {
    public let inputTokens: Int64?
    public let cachedInputTokens: Int64?
    public let outputTokens: Int64?

    enum CodingKeys: String, CodingKey {
        case inputTokens = "input_tokens"
        case cachedInputTokens = "cached_input_tokens"
        case outputTokens = "output_tokens"
    }
}

/// One turn's counters (`UsageTurn`), listed newest first.
public struct UsageTurn: Sendable, Equatable, Identifiable, Decodable {
    public let turnID: String
    public let inputTokens: Int64?
    public let cachedInputTokens: Int64?
    public let outputTokens: Int64?

    public var id: String { turnID }

    enum CodingKeys: String, CodingKey {
        case turnID = "turn_id"
        case inputTokens = "input_tokens"
        case cachedInputTokens = "cached_input_tokens"
        case outputTokens = "output_tokens"
    }
}

/// `GET /api/tasks/{id}/usage` (`TaskUsage`). Without a measurement `totals`
/// is nil and `turns` is empty.
public struct TaskUsage: Sendable, Equatable, Decodable {
    public let taskID: String
    public let sessionID: String
    public let provider: String
    /// RFC3339 timestamp.
    public let measuredAt: String?
    public let source: String
    public let totals: UsageTotals?
    public let turns: [UsageTurn]
    /// Pass as `before` to page further back; nil on the last page.
    public let nextCursor: String?

    enum CodingKeys: String, CodingKey {
        case provider, source, totals, turns
        case taskID = "task_id"
        case sessionID = "session_id"
        case measuredAt = "measured_at"
        case nextCursor = "next_cursor"
    }
}

/// Aggregate token counts by category (`ContextCategory`); nil is unknown.
public struct ContextCategories: Sendable, Equatable, Decodable {
    public let messages: Int64?
    public let memory: Int64?
    public let tools: Int64?
    public let agents: Int64?
    public let skills: Int64?
    public let system: Int64?
    public let compaction: Int64?
}

/// The measured fill of one task's context window (`ContextUsage`).
public struct ContextUsage: Sendable, Equatable, Decodable {
    public let usedTokens: Int64?
    public let windowTokens: Int64?
    /// 0-100.
    public let percent: Double?
    public let categories: ContextCategories

    enum CodingKeys: String, CodingKey {
        case percent, categories
        case usedTokens = "used_tokens"
        case windowTokens = "window_tokens"
    }
}

/// `GET /api/tasks/{id}/context` (`TaskContext`). Without a measurement
/// `live` is false and `context` is nil.
public struct TaskContext: Sendable, Equatable, Decodable {
    public let taskID: String
    public let sessionID: String
    public let provider: String
    public let live: Bool
    /// RFC3339 timestamp.
    public let measuredAt: String?
    public let source: String
    public let context: ContextUsage?

    enum CodingKeys: String, CodingKey {
        case provider, live, source, context
        case taskID = "task_id"
        case sessionID = "session_id"
        case measuredAt = "measured_at"
    }
}
