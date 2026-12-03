import Foundation

/// A cleanup candidate's bucket, mirroring the TUI popup's PENDING / NOT SAFE / SAFE sections.
public enum CleanupSection: String, Sendable, CaseIterable {
    case safe
    case notSafe
    case pending

    public var title: String {
        switch self {
        case .safe: return "Safe to clean"
        case .notSafe: return "Not safe"
        case .pending: return "Not yet checked"
        }
    }
}

public struct CleanupGroup: Sendable, Equatable, Identifiable {
    /// Originating coordinator; empty for tasks that never held a Hera role.
    public let orchestrator: String
    public let candidates: [CleanupCandidate]
    public var id: String { orchestrator }
}

public struct CleanupSectionGroups: Sendable, Equatable, Identifiable {
    public let section: CleanupSection
    public let groups: [CleanupGroup]
    public var id: CleanupSection { section }
    public var count: Int { groups.reduce(0) { $0 + $1.candidates.count } }
}

public enum CleanupGrouping {
    public static func section(of candidate: CleanupCandidate) -> CleanupSection {
        if candidate.pending { return .pending }
        return candidate.safe ? .safe : .notSafe
    }

    /// Non-empty sections in a fixed order (safe, not safe, pending); within each, ungrouped
    /// tasks first and then one group per coordinator alphabetically; candidates by name.
    public static func sections(_ candidates: [CleanupCandidate]) -> [CleanupSectionGroups] {
        CleanupSection.allCases.compactMap { section in
            let members = candidates.filter { Self.section(of: $0) == section }
            guard !members.isEmpty else { return nil }
            let byOrch = Dictionary(grouping: members, by: \.orchestrator)
            let keys = byOrch.keys.sorted { a, b in
                if a.isEmpty != b.isEmpty { return a.isEmpty }
                return a.localizedCaseInsensitiveCompare(b) == .orderedAscending
            }
            let groups = keys.map { key in
                CleanupGroup(orchestrator: key, candidates: (byOrch[key] ?? []).sorted {
                    $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending
                })
            }
            return CleanupSectionGroups(section: section, groups: groups)
        }
    }

    /// Short label for a classifier tier, "" when there is none.
    public static func tierLabel(_ tier: String) -> String {
        tier.isEmpty ? "" : "Tier \(tier.uppercased())"
    }
}

/// What happened to each task that was safe when a clean was requested.
public struct CleanupOutcome: Sendable, Equatable {
    public enum Status: Sendable, Equatable { case removed, kept }
    public struct Item: Sendable, Equatable, Identifiable {
        public let candidate: CleanupCandidate
        public let status: Status
        public var id: String { candidate.taskID }
    }

    public let items: [Item]
    /// Counts the daemon reported.
    public let cleaned: Int
    public let skipped: Int

    public var removedCount: Int { items.filter { $0.status == .removed }.count }
    public var keptCount: Int { items.filter { $0.status == .kept }.count }

    /// The daemon reports only counts, so a task that was safe before and is absent from the
    /// refreshed list was removed; one still listed was kept (a live Hera binding, or it changed).
    public static func diff(before: [CleanupCandidate], after: [CleanupCandidate],
                            result: CleanupResult) -> CleanupOutcome {
        let remaining = Set(after.map(\.taskID))
        let items = before.filter { $0.safe && !$0.pending }.map {
            Item(candidate: $0, status: remaining.contains($0.taskID) ? .kept : .removed)
        }
        return CleanupOutcome(items: items, cleaned: result.cleaned, skipped: result.skipped)
    }
}
