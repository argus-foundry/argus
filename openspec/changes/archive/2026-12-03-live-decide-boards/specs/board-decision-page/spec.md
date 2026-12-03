## MODIFIED Requirements

### Requirement: Live change awareness and drafts

While visible and unfinished the page SHALL automatically reconcile scoped board navigation and open-item snapshots. It SHALL use existing canonical visibility, hide-empty and ordering rules for the rail, including keeping the selected board visible when empty. Existing cards SHALL keep their relative positions and new cards SHALL appear at the end of the applicable tab or deferred group. Tab and rail counts SHALL reflect the current open items and existing queue count rules. A live update SHALL preserve the selected board, tab and card, focused control, scroll, typed notes and queued responses, except where a control becomes unavailable. The page SHALL show `Live updates paused – reload` only when it cannot receive or apply live updates.

An item resolved outside the page SHALL remain in place on the selected board, visually subdued and labeled `Resolved elsewhere`. It SHALL have no available answer controls and SHALL leave the actionable queue. Written feedback SHALL remain recoverable with a Copy control. On navigation away from that board, the card SHALL disappear and its written feedback SHALL remain available through the existing recovery disclosure. Frozen uncertain payloads SHALL remain immutable until reconciled. Confirmed successful local submissions SHALL continue to clear their confirmed cards and drafts.

Untouched cards SHALL show the latest authored content immediately. An authored edit to a card with typed or queued work SHALL show the new content and `Changed since you answered`, keeping the response queued but ineligible for submission until Aaron explicitly reconfirms or clears it. Old annotation anchors SHALL remain recoverable and require reanchoring or removal. An edit to metadata alone SHALL preserve the ability to submit, subject to the existing revision and receipt checks.

Server-side visibility restrictions SHALL apply on every board read and write. Drafts for unavailable items SHALL never block unrelated submissions. Written notes/annotations SHALL remain recoverable with Copy and Discard. Selection SHALL stay on the same authorized role or move to the first remaining board with non-deferred open items, then the first with deferred items, or no selection. Drafts SHALL persist in localStorage without credentials and survive tab changes, reloads and expiry. Copy responses SHALL copy or expose selectable plain text for queued responses across boards.

#### Scenario: Arrival while composing

- **WHEN** a board receives a new item while Aaron is typing in an existing card
- **THEN** the item appends at the end of its group and counts update while the selected card, focus, scroll, typing and queued responses persist

#### Scenario: Rail membership changes

- **WHEN** a board gains its first open item or loses its last one
- **THEN** its row appears or disappears in canonical order with the existing selected-board and ancestor exceptions

#### Scenario: Elsewhere resolution

- **WHEN** an item on the selected board resolves elsewhere
- **THEN** its disabled card remains in place with the resolved label and Copy for any typed feedback, and disappears on the next board navigation

#### Scenario: Authored edit

- **WHEN** a coordinator revises an untouched card and another card with a typed or queued draft
- **THEN** both show the new content and only the touched card requires reconfirmation or clearing, while retaining its draft

#### Scenario: Native relaunch renews live updates

- **WHEN** a native relaunch reuses the current tab with a fresh decision session
- **THEN** the page renews the stream using the fresh session and keeps the existing editor and drafts for work that remains in view

#### Scenario: Connection interruption

- **WHEN** the live connection drops
- **THEN** the pause fallback is shown, local work remains intact and a successful catch-up clears the fallback

#### Scenario: Copy fallback

- **WHEN** Copy responses is used on an unfinished mixed round
- **THEN** decisions and FYI actions/notes across tabs are copied or selected for manual copying with coordinator labels

### Requirement: Annotation draft recovery and limits

Annotations SHALL persist in the same guarded localStorage response records as note drafts, bound to role, item and updated_at. Each COMMENT SHALL require non-whitespace text at most 4096 UTF-8 bytes; DELETION SHALL allow an empty comment (any supplied comment SHALL be at most 4096 UTF-8 bytes); at most 20 annotations of all types combined SHALL be saved per item. The UI SHALL retain editor text on validation/storage failure and expose the limit/error. Drafts SHALL survive reload, tab/board changes and expiry. Frozen uncertain payloads SHALL include annotations and action IDs, remain immutable until reconciled, and retry identically. A definitive submit conflict SHALL preserve notes, old anchors and quotes in a recoverable stale draft and require reanchoring or removal before resubmission. A live edit SHALL likewise preserve stale annotation anchors and require reanchoring or removal, while keeping the response queued for explicit review. No stale annotation SHALL be silently discarded or automatically rebound. Accepted actions SHALL clear only their confirmed drafts; failures and visibility refusals SHALL prevent overall finish for that round and retain written feedback in collapsed recovery when closed/unavailable. All-confirmed annotation-only comments SHALL keep the decision open. Submit SHALL keep the page open; Submit & close SHALL finish even though items remain open.

#### Scenario: Byte and count limits

- **WHEN** Aaron exceeds 4096 UTF-8 bytes or attempts a twenty-first saved annotation
- **THEN** Save explains the applicable limit and preserves typed text; exactly 20 within-cap comments are permitted

#### Scenario: Reload and expiry

- **WHEN** Aaron reloads, navigates boards/tabs or loses the session
- **THEN** saved annotations and quotes remain recoverable without credentials in localStorage

#### Scenario: Uncertain retry

- **WHEN** the server commits annotations but the response is lost before reload
- **THEN** the original ID and immutable payload replay; edits/removal wait and no second feedback is sent

#### Scenario: Changed item

- **WHEN** a conflict result or live update supplies revised authored text
- **THEN** the old note and annotations remain recoverable and Aaron must reanchor or remove stale annotations explicitly before resubmission

#### Scenario: Partial acceptance

- **WHEN** one annotated item succeeds while another conflicts or loses visibility
- **THEN** only confirmed drafts clear and the page stays open with recoverable failed feedback

#### Scenario: Comment completion

- **WHEN** every queued annotation-only decision comment is confirmed
- **THEN** the existing completion flow runs and those decisions remain open

### Requirement: Scoped launch and session

The page SHALL read a launch ticket from the URL fragment, remove it from address bar/history with history.replaceState before any network request, exchange it once for a decision session and store the session only in sessionStorage. A new ticket SHALL supersede old stored context. TUI and phone SHALL receive the same rail-board session class: eight-hour absolute lifetime and access limited to board navigation, payload-free change notifications and permitted board read/answer/FYI action endpoints for currently Decide-visible boards. A TUI role URL parameter SHALL choose initial selection, never restrict or grant authorization. The server SHALL recheck current board visibility on every request; hidden, archived, nuked, deleted, and non-board targets SHALL be denied. The page SHALL NOT read the PWA device credential. On expired/missing/rejected sessions it SHALL preserve drafts and Copy responses, offering Return to Argus for phone launches or press-o relaunch guidance for TUI launches. Neither ticket nor session SHALL appear in query strings, localStorage or logs.

#### Scenario: Fragment removed

- **WHEN** the page opens with a launch fragment
- **THEN** it removes the fragment before exchange and neither address bar nor history entry retains it

#### Scenario: TUI preselection is not a permission boundary

- **WHEN** o opens coordinator 12 and the user selects another visible coordinator
- **THEN** the same session may read and answer that visible board but no general API routes

#### Scenario: Visibility revoked

- **WHEN** a selected coordinator becomes hidden or archived after page load
- **THEN** further board requests are denied, choice-only drafts are dropped and written notes/annotations remain recoverable in a collapsed disclosure

#### Scenario: Expired session and reload

- **WHEN** the page reloads within its session lifetime
- **THEN** it reuses the stored session and drafts; if rejected, drafts and Copy responses remain with relaunch guidance

### Requirement: Finish successful submissions

Submit SHALL never attempt to close the page. It SHALL refresh boards/counts after confirmed actions, remove resolved items, clear confirmed queued drafts, and show a transient confirmation on the selected coordinator/tab with partial failures on their affected cards so further work can continue. Submit & close SHALL attempt `window.close` only after every submitted action across all role batches has a matching accepted result. Accepted decision outcomes SHALL be resolved/already_resolved; accepted FYI comment outcomes SHALL be commented; accepted FYI dismissal/comment-and-dismiss outcomes SHALL be resolved/already_resolved. Replay of a stored successful result SHALL count as accepted. Untouched decisions/FYIs and successfully commented FYIs remaining open SHALL NOT block completion. If closing throws or leaves the page open, the page SHALL replace its action controls with `Actions sent — you can close this tab`, accepted counts for answers/comments/dismissals and a same-origin Return to Argus link. Any conflict, invalid, not_found, missing/mismatched result, unaccepted outcome or failed request SHALL keep the page open with confirmed results and drafts. Completion SHALL disconnect live updates and fence late responses from removed controls.

Accepted decision comment outcomes SHALL additionally be commented. Annotation-bearing actions SHALL require an explicit receipt-confirmed success; already_resolved without delivery confirmation SHALL NOT count as accepted feedback.

#### Scenario: Mixed successful submit

- **WHEN** Submit & close confirms all submitted answers, comments and dismissals while untouched items and comment-only FYIs remain open
- **THEN** the page attempts to close

#### Scenario: Browser refuses closing

- **WHEN** Submit & close confirms every submitted action but closing is refused or throws
- **THEN** the sent confirmation, accepted counts and Return to Argus link replace the action controls

#### Scenario: Submission needs attention

- **WHEN** any role batch fails or any submitted action has an error or missing result
- **THEN** no close attempt or overall sent confirmation occurs and confirmed results and remaining drafts stay available

#### Scenario: Continue after submit

- **WHEN** Submit confirms queued answers and annotation-only comments
- **THEN** resolved items disappear, confirmed drafts clear, a transient board confirmation appears, boards/counts refresh and the page stays open for further work

#### Scenario: Shared submit recovery

- **WHEN** either submission control receives a partial failure or an uncertain result
- **THEN** the page stays open and retains the identical action ID and frozen payload until reconciled, using the same disabled conditions and retry path

### Requirement: Accurate partial response feedback

Decide SHALL explain a result containing an already-resolved item as closed feedback that was not saved rather than bare invalid. It SHALL display a missing/oversized note warning only when the note is actually required and empty or exceeds its byte limit. A conflict that clears the pending response SHALL preserve the note and show the item-changed state without falsely claiming the note is missing. Unchanged items SHALL clear on confirmed success despite sibling conflicts, and re-answering conflicted items SHALL submit the new revision with a new action ID.

#### Scenario: Two coordinators with mixed revisions

- **WHEN** four responses are submitted across two coordinators and two items changed during review
- **THEN** unchanged responses are accepted, only the changed items show the stale state, and re-answering those two items succeeds without resending the accepted responses

#### Scenario: Closed FYI comment

- **WHEN** an FYI comment result identifies its item as resolved
- **THEN** the page explains that the item is already resolved and the comment was not saved, retaining the note for recovery

#### Scenario: Board landing and remaining cards

- **WHEN** Submit accepts every queued response with unanswered items in the same or other tabs
- **THEN** the selected board/tab stays selected, accepted cards disappear, counts refresh, and Answers sent to Argus appears alone or above remaining cards; other tabs only show their counts

#### Scenario: Local and remote failures

- **WHEN** a mixed submit fails on the current tab or another coordinator/tab
- **THEN** the current board stays visible with a short sent/needs-attention note; each failed card keeps its own explanation and draft, and its tab/rail shows an attention marker

#### Scenario: Closed feedback recovery

- **WHEN** submit confirms an item was already closed, its coordinator becomes unavailable, or the user navigates away from an externally resolved card
- **THEN** an empty choice/Done/dismiss draft is dropped, written notes and annotations survive in one collapsed line per item with Copy and Discard, and neither blocks further submissions

#### Scenario: Explicit queue review

- **WHEN** Aaron activates Review queued
- **THEN** only actually queued responses appear, grouped by coordinator, left aligned with one status line and small left-aligned actions per item

#### Scenario: Footer and close behavior

- **WHEN** there are zero or one queued responses or a submission finishes
- **THEN** the footer has no cumulative Confirmed line, uses singular board/coordinator where appropriate, disables Submit when empty, and Submit & close closes only on full success

#### Scenario: Harmless work item touches

- **WHEN** an action/todo is marked read, reordered, or only trigger_pending changes after Done is queued
- **THEN** its authored revision stays stable and Done is accepted with unchanged receipt fingerprint/replay semantics; an authored step edit still conflicts
