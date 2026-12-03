import Foundation

/// One stuck task in the merge-safety cleanup list (`cleanupCandidateJSON`).
public struct CleanupCandidate: Sendable, Equatable, Identifiable, Decodable {
    public let taskID: String
    public let name: String
    public let project: String
    public let branch: String
    /// True only for a confirmed-safe verdict. Also false while `pending`.
    public let safe: Bool
    /// The classifier tier that produced the verdict; "" while pending.
    public let tier: String
    public let reason: String
    /// No verdict cached yet: show as "not yet checked", never as unsafe.
    public let pending: Bool
    /// Originating Hera orchestrator name; "" when the task never held a role.
    public let orchestrator: String

    public var id: String { taskID }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        taskID = try c.decode(String.self, forKey: .taskID)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        safe = try c.decodeIfPresent(Bool.self, forKey: .safe) ?? false
        tier = try c.decodeIfPresent(String.self, forKey: .tier) ?? ""
        reason = try c.decodeIfPresent(String.self, forKey: .reason) ?? ""
        pending = try c.decodeIfPresent(Bool.self, forKey: .pending) ?? false
        orchestrator = try c.decodeIfPresent(String.self, forKey: .orchestrator) ?? ""
    }

    enum CodingKeys: String, CodingKey {
        case name, project, branch, safe, tier, reason, pending, orchestrator
        case taskID = "task_id"
    }
}

/// `GET /api/maintenance/cleanup-candidates`.
public struct CleanupCandidateList: Sendable, Equatable, Decodable {
    public let candidates: [CleanupCandidate]
    /// A classification pass is running; poll again until false.
    public let computing: Bool

    public var pendingCount: Int { candidates.filter(\.pending).count }
    public var safeCount: Int { candidates.filter { $0.safe && !$0.pending }.count }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        candidates = try c.decodeIfPresent([CleanupCandidate].self, forKey: .candidates) ?? []
        computing = try c.decodeIfPresent(Bool.self, forKey: .computing) ?? false
    }

    enum CodingKeys: String, CodingKey { case candidates, computing }
}

/// Which cached verdicts `POST .../clean` deletes.
public enum CleanupScope: String, Sendable, Equatable {
    /// Only candidates whose cached verdict is safe.
    case safe
    /// Every current candidate, including pending and unsafe ones.
    case all
}

/// `POST /api/maintenance/cleanup-candidates/clean` response.
public struct CleanupResult: Sendable, Equatable, Decodable {
    public let cleaned: Int
    /// Tasks left alone because they hold a live Hera binding.
    public let skipped: Int

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        cleaned = try c.decodeIfPresent(Int.self, forKey: .cleaned) ?? 0
        skipped = try c.decodeIfPresent(Int.self, forKey: .skipped) ?? 0
    }

    enum CodingKeys: String, CodingKey { case cleaned, skipped }
}
