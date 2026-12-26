import Foundation

extension HeraBoardItem {
    /// Mirrors the daemon's `AttentionUnread`: what the unread badge counts.
    public var attentionUnread: Bool {
        !isDeferred && !resolved && !read && !triggerPending && kind != "todo" && sentBack == nil
    }

    /// Dismiss is refused by the daemon for actions and todos.
    public var isDismissable: Bool { kind != "action" && kind != "todo" }

    /// A sent-back item waits on the agent, so it cannot be deferred.
    public var isDeferrable: Bool { sentBack == nil }

    /// A decision the human can answer from this app.
    public var isAnswerable: Bool {
        kind == "decision" && !resolved && !residentApproval
    }
}

extension HeraBoardCoordinator {
    /// Matches the daemon's badge total: decisions, FYIs and ready actions.
    public var total: Int { decisions + fyis + readyActions }
}

/// Board item ordering, matching the web Decide page's bands: blocking actions,
/// then decisions, FYIs and ready actions, then pending-trigger items and todos;
/// ascending id inside a band.
public enum HeraBoardOrdering {
    public static func band(_ item: HeraBoardItem) -> Int {
        if item.kind == "todo" || item.triggerPending { return 2 }
        return item.kind == "action" && item.blocking && item.sentBack == nil ? 0 : 1
    }

    public static func ordered(_ items: [HeraBoardItem]) -> [HeraBoardItem] {
        items.sorted { (band($0), $0.id) < (band($1), $1.id) }
    }
}

/// Cycles through coordinators that have open decisions, in rail order.
public enum DecisionNavigation {
    /// The next coordinator with at least one open decision after `current`,
    /// wrapping; the first such coordinator when `current` has none or is absent.
    public static func next(_ rows: [HeraBoardCoordinator], current: Int64?) -> Int64? {
        let candidates = rows.filter { $0.decisions > 0 }.map(\.roleID)
        guard !candidates.isEmpty else { return nil }
        if let current, let index = candidates.firstIndex(of: current) {
            return candidates[(index + 1) % candidates.count]
        }
        return candidates.first
    }
}

/// Client-generated ids that make an answer durable and safely retryable.
public enum HeraBoardActionID {
    public static func make() -> String {
        var generator = SystemRandomNumberGenerator()
        return make(using: &generator)
    }

    public static func make<G: RandomNumberGenerator>(using generator: inout G) -> String {
        (0..<16).map { _ in String(format: "%02x", UInt8.random(in: .min ... .max, using: &generator)) }.joined()
    }

    public static func isValid(_ id: String) -> Bool {
        !id.isEmpty && id.count <= 128 && id.allSatisfy { $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "_" || $0 == "-") }
    }
}

/// The human's in-progress answer to one decision.
public struct HeraDecisionDraft: Sendable, Equatable {
    public static let noteByteLimit = 4096
    public static let otherChoice = "other"

    public enum Problem: Sendable, Equatable {
        case notAnswerable, needsChoice, needsNote, noteTooLong, unknownOption
    }

    /// "" for comment only, an option id, or ``otherChoice``.
    public var choice: String
    public var note: String
    /// The frozen payload once a submission has been attempted. While set, the
    /// draft is locked and every retry resends exactly this payload.
    public internal(set) var sent: HeraDecisionAnswer?
    /// How many times ``sent`` has been submitted.
    public internal(set) var attempts = 0

    public init(choice: String = "", note: String = "") {
        self.choice = choice
        self.note = note
    }

    public var isLocked: Bool { sent != nil }

    public var isDirty: Bool {
        isLocked || !choice.isEmpty || !note.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    public var isCommentOnly: Bool { choice.isEmpty }

    /// Why this draft cannot be submitted for `item`, or nil when it can.
    public func problem(for item: HeraBoardItem) -> Problem? {
        guard item.isAnswerable else { return .notAnswerable }
        if note.utf8.count > Self.noteByteLimit { return .noteTooLong }
        let blankNote = note.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        if choice.isEmpty { return blankNote ? .needsChoice : nil }
        if choice == Self.otherChoice { return blankNote ? .needsNote : nil }
        let known = item.structured?.options.contains { $0.id == choice } ?? false
        return known ? nil : .unknownOption
    }

    func payload(for item: HeraBoardItem, actionID: String) -> HeraDecisionAnswer {
        HeraDecisionAnswer(itemID: item.id, expectedUpdatedAt: item.updatedAt, choice: choice, note: note,
                           action: choice.isEmpty ? "comment" : "answer", actionID: actionID)
    }
}

/// One board item as the app shows it: the item, the draft answer, and the
/// outcome of the last thing the human did to it.
public struct HeraBoardEntry: Sendable, Equatable, Identifiable {
    public enum Status: Sendable, Equatable {
        case answered
        case commented
        case dismissed
        /// The item changed before the answer landed; the note is kept, the choice cleared.
        case conflict
        /// Resolved or removed elsewhere; nothing more can be sent.
        case closed
        /// The daemon rejected the answer as invalid.
        case invalid
        /// The answer may or may not have landed; retrying resends the same payload.
        case unconfirmed(String)
    }

    public internal(set) var item: HeraBoardItem
    public internal(set) var draft = HeraDecisionDraft()
    /// A newer copy from a poll, held back because the human is mid-answer.
    public internal(set) var pendingUpdate: HeraBoardItem?
    public internal(set) var status: Status?

    public var id: Int64 { item.id }

    init(item: HeraBoardItem) {
        self.item = item
    }

    /// Whether the draft can still be edited.
    public var isEditable: Bool {
        item.isAnswerable && !draft.isLocked && status != .closed
    }

    /// Whether Submit should be offered (a fresh valid draft, or a locked retry).
    public var canSubmit: Bool {
        guard status != .closed else { return false }
        return draft.isLocked || draft.problem(for: item) == nil
    }
}

/// A coordinator board's client-side state: the items from the last snapshot,
/// merged with the human's drafts so a poll never overwrites an answer in progress.
public struct HeraBoardSession: Sendable, Equatable {
    public private(set) var entries: [HeraBoardEntry] = []
    public private(set) var unreadCount = 0
    public private(set) var loaded = false

    public init() {}

    public func entry(_ itemID: Int64) -> HeraBoardEntry? {
        entries.first { $0.id == itemID }
    }

    public var openDecisionCount: Int {
        entries.filter { $0.item.isAnswerable && !$0.item.isDeferred && $0.status != .closed }.count
    }

    /// The first open, undeferred decision in board order.
    public var firstOpenDecisionID: Int64? {
        entries.first { $0.item.isAnswerable && !$0.item.isDeferred && $0.status != .closed }?.id
    }

    // MARK: Snapshots

    /// Merges a fresh board read. Items without a draft take the new copy; a
    /// drafted item whose revision moved keeps the copy the human is answering
    /// and parks the new one in ``HeraBoardEntry/pendingUpdate``. Drafted items
    /// that left the board stay so their text is not lost.
    public mutating func applySnapshot(_ board: HeraBoard) {
        unreadCount = board.unreadCount
        loaded = true
        let fresh = Dictionary(board.items.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        var merged: [HeraBoardEntry] = []
        for var entry in entries {
            if let item = fresh[entry.id] {
                if entry.draft.isDirty && item.updatedAt != entry.item.updatedAt {
                    entry.pendingUpdate = item
                } else {
                    entry.item = item
                    entry.pendingUpdate = nil
                }
                merged.append(entry)
            } else if entry.draft.isLocked {
                merged.append(entry)
            } else if entry.draft.isDirty {
                entry.status = .closed
                entry.pendingUpdate = nil
                merged.append(entry)
            }
        }
        let known = Set(merged.map(\.id))
        merged += board.items.filter { !known.contains($0.id) }.map(HeraBoardEntry.init(item:))
        entries = Self.sorted(merged)
    }

    /// Takes the parked newer copy, keeping the note and clearing the choice
    /// since the options may have changed.
    public mutating func acceptUpdate(_ itemID: Int64) {
        update(itemID) { entry in
            guard let newer = entry.pendingUpdate, !entry.draft.isLocked else { return }
            entry.item = newer
            entry.pendingUpdate = nil
            entry.draft.choice = ""
            if entry.status == .conflict { entry.status = nil }
        }
        entries = Self.sorted(entries)
    }

    /// Drops a closed or abandoned entry the human no longer needs to see.
    public mutating func discard(_ itemID: Int64) {
        entries.removeAll { $0.id == itemID && !$0.draft.isLocked }
    }

    // MARK: Drafting

    public mutating func setChoice(_ itemID: Int64, _ choice: String) {
        update(itemID) { entry in
            guard entry.isEditable else { return }
            entry.draft.choice = choice
            if entry.status == .invalid || entry.status == .conflict { entry.status = nil }
        }
    }

    public mutating func setNote(_ itemID: Int64, _ note: String) {
        update(itemID) { entry in
            guard entry.isEditable else { return }
            entry.draft.note = note
            if entry.status == .invalid { entry.status = nil }
        }
    }

    // MARK: Answers

    /// Freezes the payload for each submittable item, reusing an earlier frozen
    /// payload verbatim so a retry carries the same action id and revision.
    public mutating func prepareAnswers(_ itemIDs: [Int64], makeActionID: () -> String) -> [HeraDecisionAnswer] {
        var out: [HeraDecisionAnswer] = []
        for itemID in itemIDs.prefix(16) {
            update(itemID) { entry in
                guard entry.status != .closed else { return }
                if entry.draft.sent == nil {
                    guard entry.draft.problem(for: entry.item) == nil else { return }
                    entry.draft.sent = entry.draft.payload(for: entry.item, actionID: makeActionID())
                }
                entry.draft.attempts += 1
                if let sent = entry.draft.sent { out.append(sent) }
            }
        }
        return out
    }

    /// Applies an answers response. An answer counts as landed only when its
    /// result echoes the same item and action id with an accepted outcome.
    public mutating func applyAnswers(_ response: HeraDecisionAnswerResponse, sent: [HeraDecisionAnswer]) {
        unreadCount = response.unreadCount
        let complete = response.results.count == sent.count
        for payload in sent {
            let matches = response.results.filter { $0.itemID == payload.itemID && $0.actionID == payload.actionID }
            let result = complete && matches.count == 1 ? matches[0] : nil
            update(payload.itemID) { entry in
                guard entry.draft.sent == payload else { return }
                Self.apply(result, payload: payload, to: &entry)
            }
        }
        entries = Self.sorted(entries)
    }

    /// Records a failed answers request. A definitive refusal of a first attempt
    /// unlocks the draft; anything uncertain, or a refusal of a retry whose
    /// earlier attempt may have landed, keeps the frozen payload for another retry.
    public mutating func applyAnswerFailure(sent: [HeraDecisionAnswer], definitive: Bool, message: String) {
        for payload in sent {
            update(payload.itemID) { entry in
                guard entry.draft.sent == payload else { return }
                if definitive && entry.draft.attempts <= 1 {
                    entry.draft.sent = nil
                    entry.draft.attempts = 0
                    entry.status = .invalid
                } else {
                    entry.status = .unconfirmed(message)
                }
            }
        }
    }

    // MARK: Read, defer, dismiss

    /// Applies a successful read-state, defer or dismiss write.
    public mutating func applyWrite(_ result: HeraBoardWriteResult) {
        unreadCount = result.unreadCount
        guard let item = result.item else { return }
        update(item.id) { entry in
            if entry.pendingUpdate == nil || item.updatedAt == entry.item.updatedAt {
                entry.item = item
            }
            if item.resolved {
                entry.status = .dismissed
                entry.draft = HeraDecisionDraft()
                entry.pendingUpdate = nil
            }
        }
        entries = Self.sorted(entries)
    }

    // MARK: Internals

    private static func apply(_ result: HeraDecisionAnswerResult?, payload: HeraDecisionAnswer,
                              to entry: inout HeraBoardEntry) {
        guard let result else {
            entry.status = .unconfirmed("The daemon did not confirm this response.")
            return
        }
        let blankNote = payload.note.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        switch result.outcome {
        case "commented" where payload.action == "comment":
            entry.item = result.item ?? entry.item
            entry.draft = HeraDecisionDraft()
            entry.status = .commented
        case "resolved" where payload.action != "comment",
             "already_resolved" where payload.action != "comment" && blankNote:
            entry.item = result.item ?? entry.item
            entry.draft = HeraDecisionDraft()
            entry.pendingUpdate = nil
            entry.status = .answered
        case "conflict":
            if let fresh = result.item { entry.item = fresh }
            entry.draft = HeraDecisionDraft(note: entry.draft.note)
            entry.pendingUpdate = nil
            entry.status = .conflict
        case "already_resolved", "not_found":
            if let fresh = result.item { entry.item = fresh }
            entry.draft.sent = nil
            entry.draft.attempts = 0
            entry.pendingUpdate = nil
            entry.status = .closed
        case "invalid":
            entry.draft.sent = nil
            entry.draft.attempts = 0
            if let fresh = result.item, fresh.resolved {
                entry.item = fresh
                entry.pendingUpdate = nil
                entry.status = .closed
            } else {
                entry.status = .invalid
            }
        default:
            entry.status = .unconfirmed("Unexpected result \u{201C}\(result.outcome)\u{201D}.")
        }
    }

    private mutating func update(_ itemID: Int64, _ body: (inout HeraBoardEntry) -> Void) {
        guard let index = entries.firstIndex(where: { $0.id == itemID }) else { return }
        body(&entries[index])
    }

    private static func sorted(_ entries: [HeraBoardEntry]) -> [HeraBoardEntry] {
        entries.sorted {
            (HeraBoardOrdering.band($0.item), $0.id) < (HeraBoardOrdering.band($1.item), $1.id)
        }
    }
}

extension ArgusError {
    /// Whether a failed board request was definitely not applied. Transport
    /// failures, timeouts and server errors leave the outcome unknown.
    public var isDefinitiveBoardRefusal: Bool {
        guard case let .http(status, _) = self else { return false }
        return (400..<500).contains(status) && status != 408 && status != 429
    }
}
