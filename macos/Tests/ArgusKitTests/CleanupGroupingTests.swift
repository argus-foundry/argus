import Foundation
import Testing
@testable import ArgusKit

@Suite("Cleanup grouping")
struct CleanupGroupingTests {
    static func candidate(_ id: String, name: String? = nil, safe: Bool = false, pending: Bool = false,
                          orch: String = "", tier: String = "") -> CleanupCandidate {
        let json = """
        {"task_id":"\(id)","name":"\(name ?? id)","safe":\(safe),"pending":\(pending),\
        "orchestrator":"\(orch)","tier":"\(tier)"}
        """
        return try! JSONDecoder().decode(CleanupCandidate.self, from: Data(json.utf8))
    }

    @Test("sections are ordered safe, not safe, pending and empty ones are dropped")
    func order() {
        let list = [Self.candidate("p", pending: true), Self.candidate("u"), Self.candidate("s", safe: true)]
        #expect(CleanupGrouping.sections(list).map(\.section) == [.safe, .notSafe, .pending])
        #expect(CleanupGrouping.sections([Self.candidate("s", safe: true)]).map(\.section) == [.safe])
        #expect(CleanupGrouping.sections([]).isEmpty)
    }

    @Test("a pending candidate is never counted as not safe")
    func pendingNotUnsafe() {
        let list = [Self.candidate("p", safe: false, pending: true)]
        #expect(CleanupGrouping.section(of: list[0]) == .pending)
    }

    @Test("ungrouped tasks come first, then coordinators alphabetically, tasks by name")
    func grouping() {
        let list = [
            Self.candidate("1", name: "zeta", safe: true, orch: "beta"),
            Self.candidate("2", name: "alpha", safe: true, orch: "beta"),
            Self.candidate("3", name: "x", safe: true, orch: "Alpha"),
            Self.candidate("4", name: "solo", safe: true),
        ]
        let groups = CleanupGrouping.sections(list)[0].groups
        #expect(groups.map(\.orchestrator) == ["", "Alpha", "beta"])
        #expect(groups[2].candidates.map(\.name) == ["alpha", "zeta"])
        #expect(CleanupGrouping.sections(list)[0].count == 4)
    }

    @Test("outcome marks safe tasks removed or kept from the refreshed list")
    func outcome() {
        let before = [Self.candidate("a", safe: true), Self.candidate("b", safe: true), Self.candidate("c")]
        let after = [Self.candidate("b", safe: true), Self.candidate("c")]
        let result = try! JSONDecoder().decode(CleanupResult.self, from: Data(#"{"cleaned":1,"skipped":1}"#.utf8))
        let outcome = CleanupOutcome.diff(before: before, after: after, result: result)
        #expect(outcome.items.map(\.status) == [.removed, .kept])
        #expect(outcome.removedCount == 1 && outcome.keptCount == 1)
        #expect(outcome.cleaned == 1 && outcome.skipped == 1)
    }

    @Test("tier labels")
    func tier() {
        #expect(CleanupGrouping.tierLabel("") == "")
        #expect(CleanupGrouping.tierLabel("b") == "Tier B")
    }
}
