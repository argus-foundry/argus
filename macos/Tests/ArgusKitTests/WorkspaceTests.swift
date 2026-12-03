import Foundation
import Testing
@testable import ArgusKit

@Suite("Workspace grouping and fuzzy matching")
struct WorkspaceTests {
    static func task(_ id: String, project: String = "argus", status: String = "in_progress",
                     idle: Bool = true, needsInput: Bool = false, archived: Bool = false,
                     live: Bool = true, pinned: Bool = false, failure: TaskFailure? = nil,
                     createdAt: String = "2026-01-01T00:00:00Z") -> Task {
        Task(id: id, name: id, status: status, idle: idle, needsInput: needsInput, project: project,
             branch: "argus/\(id)", backend: nil, elapsed: nil, createdAt: createdAt, archived: archived,
             worktreePath: nil, prompt: nil, prState: nil, live: live, pinned: pinned, failure: failure)
    }

    @Test("attention ranks needs-you over failure over live activity over workflow status")
    func attention() {
        #expect(Self.task("a", needsInput: true, failure: TaskFailure(reason: "x")).attention == .needsYou)
        #expect(Self.task("a", failure: TaskFailure(reason: "x")).attention == .failed)
        #expect(Self.task("a", idle: false).attention == .working)
        #expect(Self.task("a", status: "in_review", idle: false).attention == .working)
        #expect(Self.task("a", status: "complete", idle: false).attention == .done)
        #expect(Self.task("a").attention == .idle)
        #expect(Self.task("a", live: false).attention == .idle)
        #expect(Self.task("a", status: "pending", live: false).attention == .pending)
        #expect(Self.task("a", status: "in_review", live: false).attention == .review)
    }

    @Test("an absent live field falls back to in-progress-and-not-idle")
    func liveFallback() throws {
        let json = #"{"id":"1","name":"n","status":"in_progress","project":"p","created_at":"t"}"#
        let decoded = try JSONDecoder().decode(Task.self, from: Data(json.utf8))
        #expect(decoded.live)
        #expect(!decoded.pinned)
        #expect(decoded.failure == nil)
    }

    @Test("sections: needs-you, pinned, projects alphabetically, archived last; each task appears once")
    func sections() {
        let tasks = [
            Self.task("idle-b", project: "beta"),
            Self.task("ask", project: "beta", needsInput: true),
            Self.task("pin", project: "alpha", pinned: true),
            Self.task("rev", project: "alpha", status: "in_review", live: false),
            Self.task("done", project: "alpha", status: "complete", live: false),
            Self.task("work", project: "alpha", idle: false),
            Self.task("old", project: "alpha", archived: true),
            Self.task("loose", project: ""),
        ]
        let sections = WorkspaceBuilder.build(tasks: tasks)
        #expect(sections.map(\.title) == ["Needs you", "Pinned", TaskGrouping.noProjectLabel, "alpha", "beta", "Archived"])
        let alpha = sections[3]
        #expect(alpha.active.map(\.id) == ["work"])
        #expect(alpha.review.map(\.id) == ["rev"])
        #expect(alpha.done.map(\.id) == ["done"])
        #expect(alpha.workingCount == 1)
        let all = sections.flatMap { $0.active + $0.review + $0.done }.map(\.id)
        #expect(Set(all).count == tasks.count && all.count == tasks.count)
    }

    @Test("within a group, more urgent first, then newest first")
    func ordering() {
        let tasks = [
            Self.task("old-idle", createdAt: "2026-01-01T00:00:00Z"),
            Self.task("new-idle", createdAt: "2026-02-01T00:00:00Z"),
            Self.task("working", idle: false, createdAt: "2025-01-01T00:00:00Z"),
        ]
        #expect(WorkspaceBuilder.build(tasks: tasks)[0].active.map(\.id) == ["working", "new-idle", "old-idle"])
    }

    @Test("filter narrows by text, state and hera-managed")
    func filter() {
        let tasks = [Self.task("fix-login", project: "web"), Self.task("api-work", project: "api", idle: false)]
        func ids(_ filter: WorkspaceFilter, hera: Set<String> = []) -> [String] {
            WorkspaceBuilder.build(tasks: tasks, filter: filter, heraManaged: hera).flatMap(\.active).map(\.id)
        }
        #expect(ids(WorkspaceFilter(text: "LOGIN")) == ["fix-login"])
        #expect(ids(WorkspaceFilter(text: "api")) == ["api-work"])
        #expect(ids(WorkspaceFilter(states: [.working])) == ["api-work"])
        #expect(ids(WorkspaceFilter(showHeraManaged: false), hera: ["api-work"]) == ["fix-login"])
        #expect(!WorkspaceFilter().isNarrowing)
        #expect(WorkspaceFilter(text: " x ").isNarrowing)
    }

    @Test("visible order skips collapsed sections and closed folds; forceOpen shows everything")
    func visibleOrder() {
        let tasks = [
            Self.task("a"),
            Self.task("r", status: "in_review", live: false),
            Self.task("d", status: "complete", live: false),
            Self.task("z", archived: true),
        ]
        let sections = WorkspaceBuilder.build(tasks: tasks)
        var folds = WorkspaceFolds()
        #expect(WorkspaceBuilder.visibleOrder(sections, folds: folds) == ["a"])
        folds.openFolds.insert(WorkspaceFolds.reviewFold("project:argus"))
        #expect(WorkspaceBuilder.visibleOrder(sections, folds: folds) == ["a", "r"])
        #expect(WorkspaceBuilder.visibleOrder(sections, folds: folds, forceOpen: true) == ["a", "r", "d", "z"])
        folds.collapsedSections.insert("project:argus")
        #expect(WorkspaceBuilder.visibleOrder(sections, folds: folds).isEmpty)
    }

    @Test("revealing opens exactly what hides the task")
    func revealing() {
        let tasks = [Self.task("a"), Self.task("d", status: "complete", live: false), Self.task("z", archived: true)]
        let sections = WorkspaceBuilder.build(tasks: tasks)
        let closed = WorkspaceFolds(collapsedSections: ["project:argus", "§archived"])
        let forDone = WorkspaceBuilder.revealing("d", in: sections, folds: closed)
        #expect(WorkspaceBuilder.visibleOrder(sections, folds: forDone) == ["a", "d"])
        let forArchived = WorkspaceBuilder.revealing("z", in: sections, folds: closed)
        #expect(WorkspaceBuilder.visibleOrder(sections, folds: forArchived) == ["z"])
    }

    @Test("counts exclude archived tasks")
    func counts() {
        let counts = WorkspaceBuilder.counts([Self.task("a"), Self.task("b", idle: false), Self.task("z", archived: true)])
        #expect(counts[.idle] == 1)
        #expect(counts[.working] == 1)
        #expect(counts.values.reduce(0, +) == 2)
    }

    @Test("fuzzy: subsequence required, word starts and runs rank higher, empty query keeps order")
    func fuzzy() {
        #expect(FuzzyMatch.score("xyz", in: "fix-login") == nil)
        #expect(FuzzyMatch.score("", in: "anything") == 0)
        #expect(FuzzyMatch.score("FL", in: "fix-login") != nil)
        let ranked = FuzzyMatch.rank(["refill-tool", "fix-login", "ful"], query: "fl") { $0 }
        #expect(ranked.first == "fix-login")
        #expect(FuzzyMatch.rank(["b", "a"], query: " ") { $0 } == ["b", "a"])
        #expect(FuzzyMatch.rank(["login", "fix-login"], query: "login") { $0 }.first == "login")
    }
}
