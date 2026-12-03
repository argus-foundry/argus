import Foundation

/// What a task wants from the user right now, ordered most urgent first.
public enum TaskAttention: Int, Sendable, Comparable, CaseIterable {
    case needsYou, failed, working, idle, pending, review, done

    public static func < (lhs: TaskAttention, rhs: TaskAttention) -> Bool {
        lhs.rawValue < rhs.rawValue
    }

    public var label: String {
        switch self {
        case .needsYou: return "Needs you"
        case .failed: return "Failed"
        case .working: return "Working"
        case .idle: return "Idle"
        case .pending: return "Pending"
        case .review: return "In review"
        case .done: return "Done"
        }
    }

    /// States shown at the top of a project group; `review` and `done` fold away beneath them.
    public var isActive: Bool { self < .review }
}

extension Task {
    public var attention: TaskAttention {
        if needsInput { return .needsYou }
        if failure != nil { return .failed }
        if live && !idle && taskStatus != .complete { return .working }
        switch taskStatus {
        case .inProgress: return .idle
        case .pending: return .pending
        case .inReview: return .review
        case .complete: return .done
        case .other: return .idle
        }
    }
}

public struct WorkspaceFilter: Sendable, Equatable {
    public var text: String
    /// Empty means every state.
    public var states: Set<TaskAttention>
    public var showHeraManaged: Bool

    public init(text: String = "", states: Set<TaskAttention> = [], showHeraManaged: Bool = true) {
        self.text = text
        self.states = states
        self.showHeraManaged = showHeraManaged
    }

    public var isNarrowing: Bool {
        !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || !states.isEmpty
    }

    func matches(_ task: Task, heraManaged: Set<String>) -> Bool {
        if !showHeraManaged && heraManaged.contains(task.id) { return false }
        if !states.isEmpty && !states.contains(task.attention) { return false }
        let needle = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if needle.isEmpty { return true }
        return task.name.localizedCaseInsensitiveContains(needle)
            || task.project.localizedCaseInsensitiveContains(needle)
            || (task.branch ?? "").localizedCaseInsensitiveContains(needle)
    }
}

public struct WorkspaceSection: Sendable, Equatable, Identifiable {
    public enum Kind: Sendable, Equatable, Hashable {
        case needsYou
        case pinned
        case project(String)
        case archived
    }

    public let kind: Kind
    /// Rows always shown while the section is expanded.
    public let active: [Task]
    public let review: [Task]
    public let done: [Task]

    public var id: String {
        switch kind {
        case .needsYou: return "§needs-you"
        case .pinned: return "§pinned"
        case .archived: return "§archived"
        case .project(let name): return "project:\(name)"
        }
    }

    public var title: String {
        switch kind {
        case .needsYou: return "Needs you"
        case .pinned: return "Pinned"
        case .archived: return "Archived"
        case .project(let name): return name
        }
    }

    public var count: Int { active.count + review.count + done.count }

    /// Tasks in this section that are running right now.
    public var workingCount: Int { active.filter { $0.attention == .working }.count }
}

/// Which collapsible parts of the sidebar are open. Sections default open; the review and
/// done folds inside a project default closed.
public struct WorkspaceFolds: Sendable, Equatable {
    public var collapsedSections: Set<String>
    public var openFolds: Set<String>

    public init(collapsedSections: Set<String> = ["§archived"], openFolds: Set<String> = []) {
        self.collapsedSections = collapsedSections
        self.openFolds = openFolds
    }

    public static func reviewFold(_ sectionID: String) -> String { sectionID + "#review" }
    public static func doneFold(_ sectionID: String) -> String { sectionID + "#done" }
}

public enum WorkspaceBuilder {
    public static func build(tasks: [Task], filter: WorkspaceFilter = WorkspaceFilter(),
                             heraManaged: Set<String> = []) -> [WorkspaceSection] {
        let visible = tasks.filter { filter.matches($0, heraManaged: heraManaged) }
        var needsYou: [Task] = []
        var pinned: [Task] = []
        var archived: [Task] = []
        var byProject: [String: [Task]] = [:]
        for task in visible {
            if task.archived {
                archived.append(task)
            } else if task.attention == .needsYou {
                needsYou.append(task)
            } else if task.pinned {
                pinned.append(task)
            } else {
                let project = task.project.isEmpty ? TaskGrouping.noProjectLabel : task.project
                byProject[project, default: []].append(task)
            }
        }

        var sections: [WorkspaceSection] = []
        if !needsYou.isEmpty {
            sections.append(WorkspaceSection(kind: .needsYou, active: sorted(needsYou), review: [], done: []))
        }
        if !pinned.isEmpty {
            sections.append(WorkspaceSection(kind: .pinned, active: sorted(pinned), review: [], done: []))
        }
        for project in byProject.keys.sorted(by: { $0.localizedCaseInsensitiveCompare($1) == .orderedAscending }) {
            let all = sorted(byProject[project] ?? [])
            sections.append(WorkspaceSection(
                kind: .project(project),
                active: all.filter { $0.attention.isActive },
                review: all.filter { $0.attention == .review },
                done: all.filter { $0.attention == .done }))
        }
        if !archived.isEmpty {
            sections.append(WorkspaceSection(kind: .archived, active: sorted(archived), review: [], done: []))
        }
        return sections
    }

    /// Row ids top to bottom exactly as the sidebar shows them, for keyboard navigation.
    /// A narrowing filter opens every fold so matches are never hidden.
    public static func visibleOrder(_ sections: [WorkspaceSection], folds: WorkspaceFolds,
                                    forceOpen: Bool = false) -> [String] {
        var ids: [String] = []
        for section in sections {
            if !forceOpen && folds.collapsedSections.contains(section.id) { continue }
            ids += section.active.map(\.id)
            if forceOpen || folds.openFolds.contains(WorkspaceFolds.reviewFold(section.id)) {
                ids += section.review.map(\.id)
            }
            if forceOpen || folds.openFolds.contains(WorkspaceFolds.doneFold(section.id)) {
                ids += section.done.map(\.id)
            }
        }
        return ids
    }

    /// Opens whatever currently hides `taskID` so selecting it also reveals it.
    public static func revealing(_ taskID: String, in sections: [WorkspaceSection],
                                 folds: WorkspaceFolds) -> WorkspaceFolds {
        var folds = folds
        for section in sections {
            if section.active.contains(where: { $0.id == taskID }) {
                folds.collapsedSections.remove(section.id)
            } else if section.review.contains(where: { $0.id == taskID }) {
                folds.collapsedSections.remove(section.id)
                folds.openFolds.insert(WorkspaceFolds.reviewFold(section.id))
            } else if section.done.contains(where: { $0.id == taskID }) {
                folds.collapsedSections.remove(section.id)
                folds.openFolds.insert(WorkspaceFolds.doneFold(section.id))
            }
        }
        return folds
    }

    public static func counts(_ tasks: [Task]) -> [TaskAttention: Int] {
        var counts: [TaskAttention: Int] = [:]
        for task in tasks where !task.archived {
            counts[task.attention, default: 0] += 1
        }
        return counts
    }

    private static func sorted(_ tasks: [Task]) -> [Task] {
        tasks.sorted {
            if $0.attention != $1.attention { return $0.attention < $1.attention }
            if $0.createdAt != $1.createdAt { return $0.createdAt > $1.createdAt }
            return $0.id > $1.id
        }
    }
}
