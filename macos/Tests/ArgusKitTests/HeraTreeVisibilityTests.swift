import Foundation
import Testing
@testable import ArgusKit

@Suite("HeraTree visibility")
struct HeraTreeVisibilityTests {
    private func role(_ id: Int64, orch: Int64, kind: String = "worker", live: Bool = false,
                      needsInput: Bool = false, unread: Int = 0, archived: Bool = false,
                      blockers: Int = 0) -> String {
        """
        {"role_id":\(id),"orch_id":\(orch),"name":"r\(id)","kind":"\(kind)","status":"","task_id":"",
         "task_name":"","task_status":"","live":\(live),"ready_to_close":false,"archived":\(archived),
         "needs_input":\(needsInput),"board_unread":\(unread),"board_blockers":\(blockers)}
        """
    }

    private func orch(_ id: Int64, roles: [String], archived: Bool = false, kanban: String = "active",
                      parentRole: Int64? = nil) -> String {
        let parent = parentRole.map(String.init) ?? "null"
        return """
        {"id":\(id),"name":"o\(id)","pinned":false,"archived":\(archived),"kanban_status":"\(kanban)",
         "roles":[\(roles.joined(separator: ","))],"bridge_parent_orch_id":null,
         "bridge_parent_role_id":\(parent),"subtree_needs_input":false}
        """
    }

    private func roster(_ orchs: [String], freelance: [String] = []) -> HeraRoster {
        let json = "{\"orchestrators\":[\(orchs.joined(separator: ","))],\"freelance\":[\(freelance.joined(separator: ","))]}"
        return try! JSONDecoder().decode(HeraRoster.self, from: Data(json.utf8))
    }

    private func ids(_ nodes: [HeraTreeNode]) -> [String] { nodes.map(\.id) }

    @Test("Live, needs-input and unread roles are ongoing; the rest are finished")
    func classification() {
        let r = roster([orch(1, roles: [
            role(1, orch: 1, live: true), role(2, orch: 1, needsInput: true),
            role(3, orch: 1, unread: 2), role(4, orch: 1), role(5, orch: 1, kind: "coordinator"),
        ])])
        let node = HeraTreeBuilder.build(r, options: .sidebar(showHidden: false)).sections[0].orchestrators[0]
        #expect(ids(node.children) == ["role-1", "role-2", "role-3"])
        #expect(ids(node.finished) == ["role-4", "role-5"])
    }

    @Test("A read blocker keeps a role in view, apart from unread")
    func blockers() {
        let r = roster([orch(1, roles: [role(1, orch: 1, kind: "coordinator", blockers: 2), role(2, orch: 1)])])
        #expect(r.orchestrators[0].roles[0].boardBlockers == 2)
        #expect(r.orchestrators[0].roles[0].boardUnread == 0)
        #expect(r.orchestrators[0].roles[1].boardBlockers == 0)
        let node = HeraTreeBuilder.build(r, options: .sidebar(showHidden: false)).sections[0].orchestrators[0]
        #expect(ids(node.children) == ["role-1"])
    }

    @Test("Default options keep every role and fold nothing")
    func defaultsKeepEverything() {
        let r = roster([orch(1, roles: [role(1, orch: 1), role(2, orch: 1, archived: true)], archived: false),
                        orch(2, roles: [], archived: true)])
        let tree = HeraTreeBuilder.build(r)
        #expect(tree.sections[0].orchestrators.count == 2)
        #expect(tree.sections[0].orchestrators[0].children.count == 2)
        #expect(tree.sections[0].orchestrators[0].finished.isEmpty)
    }

    @Test("Hidden teams and roles are dropped unless showHidden")
    func hidden() {
        let r = roster([
            orch(1, roles: [role(1, orch: 1, live: true), role(2, orch: 1, live: true, archived: true)]),
            orch(2, roles: [role(3, orch: 2, live: true)], archived: true),
        ], freelance: [role(9, orch: 1, kind: "freelance", live: true, archived: true)])
        let hidden = HeraTreeBuilder.build(r, options: .sidebar(showHidden: false))
        #expect(hidden.sections.count == 1)
        #expect(ids(hidden.sections[0].orchestrators) == ["orch-1"])
        #expect(ids(hidden.sections[0].orchestrators[0].children) == ["role-1"])
        #expect(hidden.freelance.isEmpty && hidden.freelanceFinished.isEmpty)

        let shown = HeraTreeBuilder.build(r, options: .sidebar(showHidden: true))
        #expect(ids(shown.sections[0].orchestrators) == ["orch-1", "orch-2"])
        #expect(ids(shown.sections[0].orchestrators[0].children) == ["role-1", "role-2"])
        #expect(shown.freelance.count == 1)
    }

    @Test("A section whose teams are all hidden disappears")
    func emptySectionDropped() {
        let r = roster([orch(1, roles: [], archived: true, kanban: "done")])
        #expect(HeraTreeBuilder.build(r, options: .sidebar(showHidden: false)).isEmpty)
    }

    @Test("A finished role stays visible when a bridged sub-team beneath it is ongoing")
    func nestedOngoingKeepsParent() {
        let r = roster([
            orch(1, roles: [role(1, orch: 1, kind: "coordinator")]),
            orch(2, roles: [role(2, orch: 2, live: true)], parentRole: 1),
        ])
        let top = HeraTreeBuilder.build(r, options: .sidebar(showHidden: false)).sections[0].orchestrators[0]
        #expect(ids(top.children) == ["role-1"])
        #expect(top.finished.isEmpty)
        #expect(ids(top.children[0].children) == ["orch-2"])
    }

    @Test("A finished role with only finished sub-teams folds with them")
    func nestedFinishedFolds() {
        let r = roster([
            orch(1, roles: [role(1, orch: 1, kind: "coordinator")]),
            orch(2, roles: [role(2, orch: 2)], parentRole: 1),
        ])
        let top = HeraTreeBuilder.build(r, options: .sidebar(showHidden: false)).sections[0].orchestrators[0]
        #expect(top.children.isEmpty)
        #expect(ids(top.finished) == ["role-1"])
        #expect(ids(top.finished[0].children) == ["orch-2"])
    }

    @Test("Freelance roles split into ongoing and finished")
    func freelanceSplit() {
        let r = roster([], freelance: [role(1, orch: 1, kind: "freelance", live: true),
                                       role(2, orch: 1, kind: "freelance")])
        let tree = HeraTreeBuilder.build(r, options: .sidebar(showHidden: false))
        #expect(tree.freelance.map(\.roleID) == [1])
        #expect(tree.freelanceFinished.map(\.roleID) == [2])
        #expect(!tree.isEmpty)
    }

    @Test("Finished folds default closed and toggle independently of collapse state")
    func foldState() {
        var state = HeraFoldState()
        let id = HeraFoldState.finishedFold(orchID: 7)
        #expect(!state.isOpen(id))
        state.setOpen(id, true)
        #expect(state.isOpen(id))
        #expect(!state.isCollapsed(id))
        state.setOpen(id, false)
        #expect(!state.isOpen(id))
    }
}
