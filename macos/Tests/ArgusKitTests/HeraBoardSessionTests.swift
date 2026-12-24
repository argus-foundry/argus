import Foundation
import Testing
@testable import ArgusKit

@Suite("HeraBoardSession")
struct HeraBoardSessionTests {
    static func makeItem(_ id: Int64, kind: String = "decision", updatedAt: String = "2026-12-02T10:00:00Z",
                     read: Bool = false, deferred: Bool = false, resolved: Bool = false,
                     blocking: Bool = false, triggerPending: Bool = false,
                     resident: Bool = false, options: [String] = ["a", "b"]) -> HeraBoardItem {
        let opts = options.map { #"{"id":"\#($0)","label":"\#($0.uppercased())"}"# }.joined(separator: ",")
        let json = """
        {"id":\(id),"role_id":3,"kind":"\(kind)","subject":"S\(id)","body":"B",
         "created_at":"2026-12-02T09:00:00Z","updated_at":"\(updatedAt)","read":\(read),
         "deferred_at":\(deferred ? "\"2026-12-02T09:30:00Z\"" : "null"),"resolved":\(resolved),
         "blocking":\(blocking),"trigger_pending":\(triggerPending),"resident_approval":\(resident),
         "structured":{"options":[\(opts)],"recommended":"a","reason":"r"}}
        """
        return try! JSONDecoder().decode(HeraBoardItem.self, from: Data(json.utf8))
    }

    static func board(_ items: [HeraBoardItem], unread: Int = 0) -> HeraBoard {
        let encoded = items.map { i in
            """
            {"id":\(i.id),"role_id":3,"kind":"\(i.kind)","subject":"\(i.subject)","updated_at":"\(i.updatedAt)",
             "read":\(i.read),"resolved":\(i.resolved),"blocking":\(i.blocking),"trigger_pending":\(i.triggerPending),
             "deferred_at":\(i.deferredAt.map { "\"\($0)\"" } ?? "null"),
             "structured":{"options":[{"id":"a","label":"A"},{"id":"b","label":"B"}]}}
            """
        }.joined(separator: ",")
        let json = #"{"items":[\#(encoded)],"unread_count":\#(unread),"deferred_count":0}"#
        return try! JSONDecoder().decode(HeraBoard.self, from: Data(json.utf8))
    }

    static func response(_ results: [String]) -> HeraDecisionAnswerResponse {
        let json = #"{"results":[\#(results.joined(separator: ","))],"unread_count":1}"#
        return try! JSONDecoder().decode(HeraDecisionAnswerResponse.self, from: Data(json.utf8))
    }

    static func loaded(_ items: [HeraBoardItem]) -> HeraBoardSession {
        var s = HeraBoardSession()
        s.applySnapshot(board(items, unread: 2))
        return s
    }

    // MARK: Ordering and attention

    @Test("a sent-back action is quiet, not blocking, and offers no defer or dismiss")
    func sentBack() throws {
        let json = #"{"id":9,"role_id":3,"kind":"action","subject":"S","blocking":true,"sent_back":{"by":"a","annotations":[{"type":"COMMENT","quote":"q","comment":"no access"}],"at":"2026-12-02T10:00:00Z"}}"#
        let item = try JSONDecoder().decode(HeraBoardItem.self, from: Data(json.utf8))
        #expect(item.sentBack?.reason == "no access")
        #expect(item.attentionUnread == false)
        #expect(item.isDeferrable == false)
        #expect(item.isDismissable == false)
        #expect(HeraBoardOrdering.band(item) == 1)
    }

    @Test("dismiss is offered only for kinds the daemon accepts")
    func dismissable() {
        #expect(Self.makeItem(1, kind: "decision").isDismissable)
        #expect(Self.makeItem(2, kind: "fyi").isDismissable)
        #expect(!Self.makeItem(3, kind: "action").isDismissable)
        #expect(!Self.makeItem(4, kind: "todo").isDismissable)
        #expect(Self.makeItem(3, kind: "action").isDeferrable)
    }

    @Test("items order by band then id")
    func ordering() {
        let items = [Self.makeItem(5, kind: "todo"), Self.makeItem(4), Self.makeItem(3, kind: "action", blocking: true),
                     Self.makeItem(2, kind: "fyi", triggerPending: true), Self.makeItem(1, kind: "fyi")]
        #expect(HeraBoardOrdering.ordered(items).map(\.id) == [3, 1, 4, 2, 5])
    }

    @Test("attention unread mirrors the daemon rule")
    func attentionUnread() {
        #expect(Self.makeItem(1).attentionUnread)
        #expect(!Self.makeItem(1, read: true).attentionUnread)
        #expect(!Self.makeItem(1, deferred: true).attentionUnread)
        #expect(!Self.makeItem(1, kind: "todo").attentionUnread)
        #expect(!Self.makeItem(1, triggerPending: true).attentionUnread)
        #expect(!Self.makeItem(1, resolved: true).attentionUnread)
    }

    // MARK: Draft validation

    @Test("draft validation follows the answers contract")
    func draftValidation() {
        let decision = Self.makeItem(1)
        #expect(HeraDecisionDraft().problem(for: decision) == .needsChoice)
        #expect(HeraDecisionDraft(note: "just a thought").problem(for: decision) == nil)
        #expect(HeraDecisionDraft(choice: "a").problem(for: decision) == nil)
        #expect(HeraDecisionDraft(choice: "zzz").problem(for: decision) == .unknownOption)
        #expect(HeraDecisionDraft(choice: "other").problem(for: decision) == .needsNote)
        #expect(HeraDecisionDraft(choice: "other", note: " x ").problem(for: decision) == nil)
        let long = String(repeating: "é", count: 2049)
        #expect(HeraDecisionDraft(choice: "a", note: long).problem(for: decision) == .noteTooLong)
        #expect(HeraDecisionDraft(choice: "a").problem(for: Self.makeItem(1, kind: "fyi")) == .notAnswerable)
        #expect(HeraDecisionDraft(choice: "a").problem(for: Self.makeItem(1, resident: true)) == .notAnswerable)
    }

    @Test("action ids satisfy the daemon pattern")
    func actionIDs() {
        let id = HeraBoardActionID.make()
        #expect(id.count == 32)
        #expect(HeraBoardActionID.isValid(id))
        #expect(!HeraBoardActionID.isValid("has space"))
        #expect(HeraBoardActionID.make() != id)
    }

    // MARK: Submissions

    @Test("prepare freezes a payload with an action id and the item revision")
    func prepareFreezes() {
        var s = Self.loaded([Self.makeItem(1, updatedAt: "R1")])
        s.setChoice(1, "a")
        s.setNote(1, "go")
        let sent = s.prepareAnswers([1]) { "act-1" }
        #expect(sent == [HeraDecisionAnswer(itemID: 1, expectedUpdatedAt: "R1", choice: "a", note: "go",
                                            action: "answer", actionID: "act-1")])
        #expect(s.entry(1)?.draft.isLocked == true)
        s.setNote(1, "changed")
        #expect(s.entry(1)?.draft.note == "go")
    }

    @Test("comment-only drafts send the comment action")
    func commentOnly() {
        var s = Self.loaded([Self.makeItem(1)])
        s.setNote(1, "thoughts")
        let sent = s.prepareAnswers([1]) { "c1" }
        #expect(sent.first?.action == "comment")
        #expect(sent.first?.choice == "")
    }

    @Test("an invalid draft is not submitted")
    func invalidNotSubmitted() {
        var s = Self.loaded([Self.makeItem(1)])
        #expect(s.prepareAnswers([1]) { "x" }.isEmpty)
        #expect(s.entry(1)?.draft.isLocked == false)
    }

    @Test("a retry resends the identical frozen payload")
    func retryReusesPayload() {
        var s = Self.loaded([Self.makeItem(1)])
        s.setChoice(1, "b")
        let first = s.prepareAnswers([1]) { "id-1" }
        s.applyAnswerFailure(sent: first, definitive: false, message: "offline")
        #expect(s.entry(1)?.status == .unconfirmed("offline"))
        let second = s.prepareAnswers([1]) { "id-2" }
        #expect(second == first)
    }

    @Test("a resolved result clears the draft")
    func resolvedAccepted() {
        var s = Self.loaded([Self.makeItem(1)])
        s.setChoice(1, "a")
        let sent = s.prepareAnswers([1]) { "k" }
        s.applyAnswers(Self.response([#"{"item_id":1,"action_id":"k","outcome":"resolved"}"#]), sent: sent)
        #expect(s.entry(1)?.status == .answered)
        #expect(s.entry(1)?.draft == HeraDecisionDraft())
        #expect(s.unreadCount == 1)
    }

    @Test("a result with a different action id is not accepted")
    func mismatchedActionID() {
        var s = Self.loaded([Self.makeItem(1)])
        s.setChoice(1, "a")
        let sent = s.prepareAnswers([1]) { "mine" }
        s.applyAnswers(Self.response([#"{"item_id":1,"action_id":"other","outcome":"resolved"}"#]), sent: sent)
        #expect(s.entry(1)?.draft.isLocked == true)
        if case .unconfirmed = s.entry(1)?.status {} else { Issue.record("expected unconfirmed") }
    }

    @Test("a conflict takes the fresh item, keeps the note and clears the choice")
    func conflict() {
        var s = Self.loaded([Self.makeItem(1, updatedAt: "R1")])
        s.setChoice(1, "a")
        s.setNote(1, "my reasoning")
        let sent = s.prepareAnswers([1]) { "k" }
        let fresh = #"{"id":1,"role_id":3,"kind":"decision","updated_at":"R2","structured":{"options":[{"id":"c"}]}}"#
        s.applyAnswers(Self.response([#"{"item_id":1,"action_id":"k","outcome":"conflict","item":\#(fresh)}"#]),
                       sent: sent)
        let entry = s.entry(1)
        #expect(entry?.status == .conflict)
        #expect(entry?.item.updatedAt == "R2")
        #expect(entry?.draft.note == "my reasoning")
        #expect(entry?.draft.choice == "")
        #expect(entry?.draft.isLocked == false)
    }

    @Test("a durable answer to an item resolved elsewhere closes it")
    func closedElsewhere() {
        var s = Self.loaded([Self.makeItem(1)])
        s.setChoice(1, "a")
        s.setNote(1, "keep me")
        let sent = s.prepareAnswers([1]) { "k" }
        let resolved = #"{"id":1,"role_id":3,"kind":"decision","updated_at":"R2","resolved":true}"#
        s.applyAnswers(Self.response([#"{"item_id":1,"action_id":"k","outcome":"invalid","item":\#(resolved)}"#]),
                       sent: sent)
        #expect(s.entry(1)?.status == .closed)
        #expect(s.entry(1)?.draft.note == "keep me")
        #expect(s.entry(1)?.canSubmit == false)
    }

    @Test("already_resolved with a written note is not treated as accepted")
    func alreadyResolvedWithNote() {
        var s = Self.loaded([Self.makeItem(1)])
        s.setChoice(1, "a")
        s.setNote(1, "context")
        let sent = s.prepareAnswers([1]) { "k" }
        s.applyAnswers(Self.response([#"{"item_id":1,"action_id":"k","outcome":"already_resolved"}"#]), sent: sent)
        #expect(s.entry(1)?.status == .closed)
        #expect(s.entry(1)?.draft.note == "context")
    }

    @Test("a definitive refusal of a first attempt unlocks; of a retry keeps the payload")
    func definitiveRefusal() {
        var s = Self.loaded([Self.makeItem(1), Self.makeItem(2)])
        s.setChoice(1, "a")
        let first = s.prepareAnswers([1]) { "k1" }
        s.applyAnswerFailure(sent: first, definitive: true, message: "403")
        #expect(s.entry(1)?.draft.isLocked == false)
        #expect(s.entry(1)?.status == .invalid)

        s.setChoice(2, "b")
        let attempt = s.prepareAnswers([2]) { "k2" }
        s.applyAnswerFailure(sent: attempt, definitive: false, message: "timeout")
        let retry = s.prepareAnswers([2]) { "k3" }
        s.applyAnswerFailure(sent: retry, definitive: true, message: "403")
        #expect(s.entry(2)?.draft.sent == attempt.first)
    }

    // MARK: Snapshots

    @Test("a poll never overwrites an item being answered")
    func pollHoldsBackDraftedItem() {
        var s = Self.loaded([Self.makeItem(1, updatedAt: "R1"), Self.makeItem(2, updatedAt: "R1")])
        s.setNote(1, "drafting")
        s.applySnapshot(Self.board([Self.makeItem(1, updatedAt: "R2"), Self.makeItem(2, updatedAt: "R2")]))
        #expect(s.entry(1)?.item.updatedAt == "R1")
        #expect(s.entry(1)?.pendingUpdate?.updatedAt == "R2")
        #expect(s.entry(2)?.item.updatedAt == "R2")
        s.acceptUpdate(1)
        #expect(s.entry(1)?.item.updatedAt == "R2")
        #expect(s.entry(1)?.pendingUpdate == nil)
        #expect(s.entry(1)?.draft.note == "drafting")
    }

    @Test("read flags refresh under a draft when the revision is unchanged")
    func readFlagsRefresh() {
        var s = Self.loaded([Self.makeItem(1, updatedAt: "R1")])
        s.setNote(1, "drafting")
        s.applySnapshot(Self.board([Self.makeItem(1, updatedAt: "R1", read: true)]))
        #expect(s.entry(1)?.item.read == true)
        #expect(s.entry(1)?.pendingUpdate == nil)
    }

    @Test("items that leave the board drop unless drafted or awaiting confirmation")
    func vanishedItems() {
        var s = Self.loaded([Self.makeItem(1), Self.makeItem(2), Self.makeItem(3)])
        s.setNote(2, "unsent")
        s.setChoice(3, "a")
        let sent = s.prepareAnswers([3]) { "k" }
        s.applyAnswerFailure(sent: sent, definitive: false, message: "lost")
        s.applySnapshot(Self.board([]))
        #expect(s.entry(1) == nil)
        #expect(s.entry(2)?.status == .closed)
        #expect(s.entry(3)?.draft.isLocked == true)
        s.discard(2)
        s.discard(3)
        #expect(s.entry(2) == nil)
        #expect(s.entry(3) != nil)
    }

    @Test("a dismiss write marks the entry dismissed")
    func dismissWrite() {
        var s = Self.loaded([Self.makeItem(1, kind: "fyi")])
        let json = #"{"item":{"id":1,"role_id":3,"kind":"fyi","updated_at":"R9","resolved":true},"unread_count":0}"#
        s.applyWrite(try! JSONDecoder().decode(HeraBoardWriteResult.self, from: Data(json.utf8)))
        #expect(s.entry(1)?.status == .dismissed)
        #expect(s.unreadCount == 0)
        s.applySnapshot(Self.board([]))
        #expect(s.entries.isEmpty)
    }

    @Test("first open decision skips deferred and non-decision items")
    func firstOpenDecision() {
        let s = Self.loaded([Self.makeItem(1, kind: "fyi"), Self.makeItem(2, deferred: true), Self.makeItem(3)])
        #expect(s.firstOpenDecisionID == 3)
        #expect(s.openDecisionCount == 1)
    }

    // MARK: Navigation and errors

    @Test("next decision cycles coordinators with decisions in rail order")
    func navigation() throws {
        let json = #"{"roles":[{"role_id":1,"decisions":2},{"role_id":2,"decisions":0,"fyis":3},{"role_id":3,"decisions":1}]}"#
        let rows = try JSONDecoder().decode(HeraDecisionCounts.self, from: Data(json.utf8)).roles
        #expect(DecisionNavigation.next(rows, current: nil) == 1)
        #expect(DecisionNavigation.next(rows, current: 1) == 3)
        #expect(DecisionNavigation.next(rows, current: 3) == 1)
        #expect(DecisionNavigation.next(rows, current: 2) == 1)
        #expect(DecisionNavigation.next([], current: nil) == nil)
    }

    @Test("only 4xx other than timeouts and rate limits are definitive")
    func definitiveClassification() {
        #expect(ArgusError.http(status: 403, body: "").isDefinitiveBoardRefusal)
        #expect(ArgusError.http(status: 400, body: "").isDefinitiveBoardRefusal)
        #expect(!ArgusError.http(status: 500, body: "").isDefinitiveBoardRefusal)
        #expect(!ArgusError.http(status: 429, body: "").isDefinitiveBoardRefusal)
        #expect(!ArgusError.transport("offline").isDefinitiveBoardRefusal)
    }
}
