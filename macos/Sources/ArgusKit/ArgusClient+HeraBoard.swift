import Foundation

extension ArgusClient {
    private struct ReadStateBody: Encodable {
        let read: Bool
        let expectedUpdatedAt: String
        enum CodingKeys: String, CodingKey {
            case read
            case expectedUpdatedAt = "expected_updated_at"
        }
    }

    private struct DeferBody: Encodable {
        let deferred: Bool
        let expectedUpdatedAt: String
        enum CodingKeys: String, CodingKey {
            case deferred
            case expectedUpdatedAt = "expected_updated_at"
        }
    }

    private struct DismissBody: Encodable {
        let expectedUpdatedAt: String
        let note: String
        enum CodingKeys: String, CodingKey {
            case note
            case expectedUpdatedAt = "expected_updated_at"
        }
    }

    private struct AnswersBody: Encodable { let answers: [HeraDecisionAnswer] }

    private func boardPath(_ roleID: Int64, _ tail: String = "") -> String {
        "/api/hera/roles/\(roleID)/board\(tail)"
    }

    /// `GET /api/hera/roles/{id}/board` — a coordinator's board. 400 when the
    /// role is not a coordinator, 404 when it does not exist.
    public func heraBoard(roleID: Int64, includeResolved: Bool = false) async throws -> HeraBoard {
        let q = includeResolved ? [URLQueryItem(name: "include_resolved", value: "true")] : []
        return try await getDecoding(boardPath(roleID), query: q)
    }

    /// `PUT .../board/{item}/read-state`. `expectedUpdatedAt` is the item's
    /// `updatedAt`; a stale one is a 409 (``HeraBoardWriteFailure/revisionConflict``).
    @discardableResult
    public func setHeraBoardItemRead(roleID: Int64, itemID: Int64, read: Bool,
                                     expectedUpdatedAt: String) async throws -> HeraBoardWriteResult {
        try await sendDecoding("PUT", boardPath(roleID, "/\(itemID)/read-state"),
                               body: ReadStateBody(read: read, expectedUpdatedAt: expectedUpdatedAt))
    }

    /// `PUT .../board/{item}/defer` — hides (or restores) an open item without
    /// resolving it. Human tokens only: a plugin-scope token gets 403.
    @discardableResult
    public func setHeraBoardItemDeferred(roleID: Int64, itemID: Int64, deferred: Bool,
                                         expectedUpdatedAt: String) async throws -> HeraBoardWriteResult {
        try await sendDecoding("PUT", boardPath(roleID, "/\(itemID)/defer"),
                               body: DeferBody(deferred: deferred, expectedUpdatedAt: expectedUpdatedAt))
    }

    /// `POST .../board/{item}/dismiss` — resolves an item with an optional note
    /// (up to 64 KiB). 409 when the item changed or is already resolved.
    @discardableResult
    public func dismissHeraBoardItem(roleID: Int64, itemID: Int64, expectedUpdatedAt: String,
                                     note: String = "") async throws -> HeraBoardWriteResult {
        try await sendDecoding("POST", boardPath(roleID, "/\(itemID)/dismiss"),
                               body: DismissBody(expectedUpdatedAt: expectedUpdatedAt, note: note))
    }

    /// `GET .../board/decide-items` — the open board of every kind. Deferred
    /// items are omitted (counted in `deferredCount`) unless `includeDeferred`.
    /// 403 `board_not_visible` when the coordinator is hidden or archived.
    public func heraDecideItems(roleID: Int64, includeDeferred: Bool = false) async throws -> HeraDecideItems {
        let q = includeDeferred ? [URLQueryItem(name: "include_deferred", value: "true")] : []
        return try await getDecoding(boardPath(roleID, "/decide-items"), query: q)
    }

    /// `GET .../board/decisions` — open, undeferred decision items only.
    public func heraDecisions(roleID: Int64) async throws -> HeraDecisions {
        try await getDecoding(boardPath(roleID, "/decisions"))
    }

    /// `POST .../board/answers` — answers 1-16 distinct decision items in one
    /// batch; per-item failures come back as an `outcome`, not an HTTP error.
    /// Each note is capped at 4 KiB.
    public func answerHeraDecisions(roleID: Int64,
                                    answers: [HeraDecisionAnswer]) async throws -> HeraDecisionAnswerResponse {
        try await sendDecoding("POST", boardPath(roleID, "/answers"), body: AnswersBody(answers: answers))
    }

    /// `GET /api/hera/board/decision-navigation` — coordinators with a visible
    /// board, in rail order (hidden and archived branches excluded).
    public func heraDecisionNavigation() async throws -> [HeraBoardCoordinator] {
        struct Envelope: Decodable { let roles: [HeraBoardCoordinator]? }
        let env: Envelope = try await getDecoding("/api/hera/board/decision-navigation")
        return env.roles ?? []
    }

    /// `GET /api/hera/board/decision-counts` — the same rows plus fleet totals.
    /// Master or device token only.
    public func heraDecisionCounts() async throws -> HeraDecisionCounts {
        try await getDecoding("/api/hera/board/decision-counts")
    }
}
