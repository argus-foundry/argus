# Board decision page specification

## Purpose

Let a human answer a coordinator’s open board decisions as one round on a daemon-served page, with durable answers and one summarized coordinator message.
## Requirements

The [board service](../board-service/spec.md) defines the shipping Decide transport. Takk owns the browser session, its event stream, and its allowed routes. The launch response uses the Takk ticket fragment. The requirements below describe the review experience.

### Requirement: Daemon-served decision page

The daemon SHALL serve Takk's phone-width Decide page through the allowlisted same-origin proxy at `GET /decide`. The shell SHALL be available before the Takk browser session is established and SHALL contain no board data or credentials. The browser SHALL load page resources and make board requests through the same origin. It SHALL safely render authored board text including paragraphs, lists, paired bold spans and inline code.

#### Scenario: Shell without data

- **WHEN** a client requests `/decide` with no credentials
- **THEN** the proxied Takk page shell is served and contains no board data, item ids or tokens

#### Scenario: No third-party requests

- **WHEN** the page loads
- **THEN** it issues no request to any external host, including web-font hosts

#### Scenario: Hostile board text

- **WHEN** an item subject, body, option or note contains markup such as `<img onerror=…>`
- **THEN** it is displayed as literal text and nothing executes

### Requirement: Scoped launch and session

The browser SHALL remove the launch fragment from the address bar and history before exchanging the one-time ticket with Takk through the Argus proxy. Takk SHALL establish the browser session with its scoped HttpOnly cookie. A fresh ticket SHALL replace the previous session. TUI and phone launches SHALL use the same scoped Takk session contract. Optional board and item fragment fields SHALL select initial focus without granting access. The session SHALL cover only the boards visible at launch and requests SHALL continue to honor current board visibility. The page SHALL never read the Argus PWA device credential, and the ticket and session credential SHALL stay out of query strings, browser storage accessible to scripts, and logs. If the session is unavailable the page SHALL keep written drafts recoverable and offer a return to Argus when the launch provides that link.

#### Scenario: Fragment removed

- **WHEN** the page opens with a launch fragment
- **THEN** it removes the fragment before exchange and neither address bar nor history entry retains it

#### Scenario: TUI preselection and scope

- **WHEN** o opens coordinator 12 and the user selects another visible coordinator
- **THEN** the same Takk session can review that board when it was in the launch scope and cannot use general Argus API routes

#### Scenario: Visibility revoked

- **WHEN** a selected coordinator becomes hidden or archived after page load
- **THEN** Takk denies subsequent requests for that board while retaining access to authorized visible siblings

#### Scenario: Expired session and reload

- **WHEN** the page reloads within its session lifetime
- **THEN** it uses the Takk session cookie and reloads the drafts, with written feedback recoverable if the session is rejected

### Requirement: Round contents and layout

The page SHALL be one shared two-pane view: a desktop left board nav and one selected board in the main pane. The coordinator portion of the nav SHALL mirror the Hera rail’s visible coordinator membership, canonical parent nesting and traversal order, excluding archived, hidden or nuked coordinators/orchestrators and all plain workers. Only sub-coordinators SHALL appear as children. Rail-induced pinned/kanban ordering SHALL be preserved; kanban section headings/fold controls are an intentional presentation non-goal. The rail SHALL omit boards with zero unresolved items, except for the selected board. Deferred items SHALL count for rail membership so they remain reachable. Empty ancestors of listed boards SHALL appear as nonselectable headers. Listed boards SHALL retain canonical order and show accessible counts for Decisions, FYIs, Actions and Todos, including zero values. Display filtering SHALL NOT change board authorization.

The main pane SHALL expose Decisions and FYIs tabs showing the selected board’s open counts, never aggregate tab counts. Open cards SHALL be ordered by item ID and resolved items omitted on initial load. An empty selected board SHALL show `Nothing open for <name>` in both tabs except for the transient confirmation after Submit. Both tabs SHALL stay available with zero counts. An allowed board requested by URL or launch ticket SHALL be selected even when empty. Without an explicit selection, the page SHALL select the first board with non-deferred open items, falling back to the first board with deferred items. With no such board the page SHALL show a whole-page empty state. Initial tab SHALL be Decisions unless only FYIs are open; a valid focus SHALL select the item’s tab and scroll/highlight it. Subsequent coordinator changes SHALL preserve the user-selected tab and all drafts/queued actions.

A structured decision SHALL render its subject as question, body as situation, selectable option cards with label, summary, Upside and Downside rows, Recommended pill/reason, dashed Something else card and optional note. A plain decision SHALL show subject, body and required note. The Decisions tab SHALL offer a take-recommendations button selecting only recommended undecided decisions on the selected board. FYIs SHALL render subject/body with the same safe text/link renderer, comment field and exclusive Comment, Dismiss, or Comment and dismiss pending action. A non-whitespace general comment SHALL queue Comment when no FYI action is selected. Clearing the note SHALL unqueue an implicit Comment when no annotations remain. Comment actions SHALL require a non-whitespace note or a saved annotation. One persistent Review queued control and two submission controls, Submit and Submit & close, SHALL cover all queued actions across boards and tabs. Submission SHALL require at least one queued action and valid required notes for every queued card, including hidden tabs and unselected boards.

Review queued SHALL be explicit, contain only actually queued responses grouped by board owner, and use left-aligned content, one status line per item and small left-aligned action buttons. The footer SHALL omit cumulative confirmed counts, use correct singular board/coordinator labels, and disable submission when nothing is queued.

Saved annotations SHALL additionally queue feedback and satisfy comment content as defined by Queued annotation feedback; typing in an unsaved annotation composer alone does not queue feedback, and answer-note rules still apply. FYI Dismiss with saved annotations SHALL be visibly Comment and dismiss. Annotation-only decision comments SHALL use the same global review/submit controls.

#### Scenario: Membership mirrors the rail

- **WHEN** Hera shows visible coordinators, a hidden coordinator, an archived coordinator and plain workers
- **THEN** the page lists eligible coordinators in rail order subject to the open item filter and excludes hidden/archived coordinators and worker roles

#### Scenario: Nested sub-coordinator

- **WHEN** a visible coordinator owns a sub-coordinator plus plain workers
- **THEN** the sub-coordinator is indented beneath its canonical parent and workers are absent

#### Scenario: Selected board becomes empty

- **WHEN** the selected board loses its last unresolved item
- **THEN** it stays selected and listed with four muted zeros until the user navigates away

#### Scenario: Refresh changes rail membership

- **WHEN** a refresh reveals a board's first unresolved item or the resolution of its last one
- **THEN** the board appears or disappears in canonical order, subject to the selected-board and ancestor-header rules

#### Scenario: Entry selection

- **WHEN** TUI o targets an empty visible coordinator while another coordinator has open items
- **THEN** that empty coordinator is selected; a phone launch instead selects the first non-empty coordinator in rail order

#### Scenario: Selected-board counts

- **WHEN** the selected board has two decisions and one FYI, and another has three FYIs
- **THEN** tabs show Decisions (2) and FYIs (1), while each nav row shows only its own kind counts

#### Scenario: Something else needs a note

- **WHEN** Something else is selected with an empty note and the user changes coordinator
- **THEN** the draft is kept and global submission stays disabled until the note is supplied or the action is cleared

#### Scenario: Focused FYI

- **WHEN** TUI launch focuses an open FYI
- **THEN** its coordinator and FYIs tab are selected and the card is highlighted

#### Scenario: Empty roster

- **WHEN** no coordinator or task board is visible
- **THEN** the page shows an empty state without inventing a selectable board

#### Scenario: FYI note queues a comment

- **WHEN** Aaron enters a non-whitespace general comment on an FYI with no selected action
- **THEN** the page queues Comment, includes it in Review queued and Copy responses, and leaves the FYI open after submission. Clearing the note unqueues the implicit comment when there are no annotations.

### Requirement: Partial submit and per-item results

Submit SHALL snapshot only queued responses across all tabs/coordinators, including each item's loaded `expected_updated_at`, and SHALL leave all unqueued items untouched. FYI actions SHALL carry stable action IDs and immutable payloads retained on uncertain outcomes and reload; the page SHALL reconcile an uncertain result before allowing payload edits and SHALL generate a new ID for a revised action after a definitive conflict/invalid result. The page SHALL partition requests by owning role and endpoint in batches of at most 16, prevent concurrent duplicate submits and match every submitted action to a result. When every submitted action succeeds, Submit SHALL keep the page open and refresh boards/counts, while Submit & close SHALL finish even if untouched items remain open. Both controls SHALL use the same immutable payloads, action IDs and uncertain-result recovery, and be disabled under the same conditions. Confirmed queued drafts SHALL clear. Submit SHALL remain on the selected coordinator and tab, refresh rail/tab counts and show a calm Answers sent to Argus confirmation, compact above remaining cards or alone in an empty tab. The note SHALL disappear on navigation or the next edit. A partial result SHALL show one short sent/needs-attention count; failures SHALL appear only on their own board cards, with rail and tab attention markers for failures elsewhere. No submit SHALL automatically open Review queued or advance coordinator. Otherwise it SHALL stay open and apply results per card: resolved decisions and dismissed FYIs disappear from their open tabs; accepted comments remain open but their queued action/draft is cleared and marked sent; conflicts replace current content, preserve note text, clear the pending choice/action and flag the edit; already_resolved/not_found cards are marked closed; invalid cards show an error. A comment-only action or undelivered written note against an already-resolved item SHALL need attention and remain recoverable rather than count as delivered. Confirmed actions SHALL NOT be resubmitted during retry of failed or unconfirmed work. The page SHALL report accepted action counts and remaining failures, never overall success on a partial failure.

Snapshots and immutable retries SHALL include annotations and required decision response action IDs. Decision comment outcomes SHALL accept commented, clear confirmed feedback and leave the item open. Fresh feedback rejected on closed items SHALL retain drafts for attention; already_resolved SHALL NOT confirm undelivered annotations. Conflicts SHALL keep all original types, ranges, quotes/comments in recoverable stale drafts and require reanchoring or removal before requeue.

#### Scenario: Partial answer round

- **WHEN** three of five decisions are queued and all three resolve
- **THEN** those three resolve and two remain open; Submit refreshes the page in place, while Submit & close finishes

#### Scenario: Coordinator edited a card mid-round

- **WHEN** a decision or FYI was revised after load
- **THEN** its action conflicts without mutation, its note is preserved with selection cleared, and unrelated valid actions succeed

#### Scenario: Item answered elsewhere

- **WHEN** a decision answer or FYI dismissal finds its item already resolved
- **THEN** already_resolved counts as accepted without creating another notice when the draft has no undelivered written feedback; written notes/annotations remain recoverable instead

#### Scenario: Comment remains open during partial failure

- **WHEN** a comment succeeds for one coordinator and another coordinator's answer fails
- **THEN** the page stays open, shows the comment as sent on the still-open FYI and retries only failed or unconfirmed work

#### Scenario: One queued board becomes hidden or archived

- **WHEN** one coordinator becomes hidden or archived while its answers and another coordinator’s answers are queued
- **THEN** writes to the unavailable board are refused with a clear message and written drafts are kept recoverably, the other coordinator’s valid actions still submit, and the page stays open showing partial results

#### Scenario: Comment response lost

- **WHEN** a comment commits but its response is lost and the page reloads
- **THEN** retry uses the original action ID and confirms the stored outcome without sending another coordinator notice

### Requirement: Durable answers

Each resolved answer SHALL set the item `resolved`, `resolved_by` to `human`, `resolution_choice` to the chosen option id or `other`, and `resolution_note` to the note, bump `updated_at`, and survive daemon restarts and coordinator recycles. A choice SHALL be a declared option id or `other`; `other` SHALL require a non-empty note and a plain decision SHALL accept only `other`. A resident-approval item SHALL NOT be answerable through this path.

#### Scenario: Option recorded

- **WHEN** the user answers a structured decision with option `auto-retry` and a note
- **THEN** the stored item has `resolution_choice` `auto-retry`, `resolution_note` the note and `resolved_by` `human`

#### Scenario: Unknown option rejected

- **WHEN** an answer names an option id not declared on the item
- **THEN** the outcome is `invalid` and the item stays open

#### Scenario: Something else without a note

- **WHEN** an answer uses `other` with an empty note
- **THEN** the outcome is `invalid` and the item stays open

### Requirement: One summary message to the coordinator

When an answer-route submission resolves at least one decision or accepts at least one new decision comment, the system SHALL write exactly one self-addressed board owner message atomically with those resolutions, delivered through the board-notice outbox and shown as `Aaron (board)`. It SHALL list resolved decisions in ID order with ID, subject, chosen option label (marking recommendation or Something else), note or none, and that board owner's remaining open IDs of both kinds. It SHALL state each answer is already resolved and each comment-only decision remains open. A submission accepting neither resolutions nor new comments SHALL write no message and SHALL NOT also write the human-dismissal dropped notice. Full answer notes up to 4 KiB SHALL remain on each item; summaries SHALL fit 64 KiB by evenly budgeting notes and ending shortened notes with `… [truncated — full note on board item #N; hera_board_list include_resolved=true]`. Notes within budget SHALL remain untouched. FYI batches SHALL follow the separate durable FYI comment contract, producing at most one FYI summary per board owner and no message for dismiss-only batches. No summary SHALL include another owner's board. All notices SHALL remain pending durably when no eligible live binding exists and deliver once one exists.

#### Scenario: One message for an answer round

- **WHEN** one coordinator's submission resolves four decisions
- **THEN** exactly one answer summary lists those answers and its remaining open decision and FYI IDs

#### Scenario: Atomic with resolution

- **WHEN** the process exits after commit but before delivery
- **THEN** resolutions and pending notice both exist and the notify tick delivers later

#### Scenario: No message when nothing resolved

- **WHEN** every decision answer conflicts
- **THEN** no answer summary is written

#### Scenario: Maximum-size notes

- **WHEN** sixteen answers each carry a 4 KiB note
- **THEN** full notes persist and the summary fits 64 KiB with full-note pointers on shortened notes

#### Scenario: Coordinator unbound

- **WHEN** an answer or comment commits without a live coordinator binding
- **THEN** the corresponding summary remains durable for later delivery

The existing summary SHALL include annotation type, quoted selection and comment under each owning item, with no additional annotation messages. General notes and annotation feedback SHALL share the 64 KiB budget; shortened or omitted annotation entries SHALL point to full durable response receipts by role and action ID. Full annotations SHALL persist with those receipts, including on resolved answers.

#### Scenario: Annotations share the response summary

- **WHEN** a role batch accepts annotated answers and annotation-only comments
- **THEN** one existing summary includes each quoted annotation, states which decisions stay open and creates no separate annotation messages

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

- **WHEN** a native relaunch opens a fresh Takk launch ticket in the current tab
- **THEN** the page exchanges the ticket for a new scoped Takk session, reconnects to the proxied Takk event stream and keeps the existing editor and drafts for work that remains in view

#### Scenario: Connection interruption

- **WHEN** the live connection drops
- **THEN** the pause fallback is shown, local work remains intact and a successful catch-up clears the fallback

#### Scenario: Copy fallback

- **WHEN** Copy responses is used on an unfinished mixed round
- **THEN** decisions and FYI actions/notes across tabs are copied or selected for manual copying with coordinator labels

### Requirement: Observability

Launch, exchange, count fetch, mixed-item read, answer and FYI action paths SHALL log under `[board]` and `[decide]` with role IDs, item/action IDs, counts and outcomes, including success, failures, replay, conflicts, expired sessions and skipped work. No line SHALL contain tickets, sessions, device tokens, notes or bodies.

#### Scenario: Conflict is logged

- **WHEN** an answer or FYI action conflicts
- **THEN** its role/item and outcome are logged without note text

#### Scenario: Secrets never logged

- **WHEN** a PWA token mints a ticket and a session submits comments
- **THEN** no credential, comment or body appears in logs

### Requirement: Safe decision reference links

HTTP and HTTPS URLs in decision subjects, situation/body, option summary, upside, downside and recommendation reason SHALL render as clickable anchors with target="_blank" and rel="noopener noreferrer". Other schemes including javascript and data SHALL remain text. Terminal sentence punctuation such as periods, commas and unmatched closing parentheses SHALL remain outside the destination. Links SHALL be built using DOM APIs and textContent or text nodes, never innerHTML with decision text. Existing paragraphs, lists, bold and backtick code rendering SHALL remain supported; code spans SHALL NOT contain generated URL links. With the local file viewer configured, an inline code span whose whole content is one local file path SHALL link that path; every other code span and every fenced code block SHALL stay literal. Hostile HTML SHALL remain text. Rendering links SHALL NOT issue external requests or weaken launch fragment stripping or credential storage boundaries.

#### Scenario: References and punctuation

- **WHEN** decision text includes `https://example.com/path).` or `http://example.com,`
- **THEN** HTTP(S) references are links and trailing punctuation remains visible outside each link

#### Scenario: Code and unsafe schemes

- **WHEN** decision text includes a backtick-wrapped URL, a javascript URL or a data URL
- **THEN** each remains literal text with no generated anchor

#### Scenario: Hostile reference text

- **WHEN** a reference is followed by an HTML event-handler payload
- **THEN** the payload stays literal text and no handler executes or external resource loads

#### Scenario: Path in backticks

- **WHEN** decision text includes a code span holding one absolute file path
- **THEN** the path opens the file viewer and the span's text is unchanged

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

### Requirement: FYI action semantics on the page

Dismiss SHALL resolve an FYI by human without coordinator notice. Comment SHALL deliver non-empty feedback through the board-notice outbox while leaving the FYI open. Comment and dismiss SHALL atomically store feedback, resolve by human and enqueue its comment notice. Rendering FYI content SHALL preserve phone-width usability, remembered Light/Dark/System appearance, safe DOM text/HTTP(S) links, code-span exclusions and same-origin request boundaries already required for decisions.

#### Scenario: Comment without dismissal

- **WHEN** Aaron queues Comment with a note and submits successfully
- **THEN** the owning coordinator receives durable feedback and the FYI stays open

#### Scenario: Silent dismissal

- **WHEN** Aaron submits Dismiss
- **THEN** the FYI is resolved by human with no coordinator notice, matching TUI `x` on an FYI

#### Scenario: Comment and dismiss

- **WHEN** Aaron submits Comment and dismiss with a note
- **THEN** feedback and human resolution commit atomically and one FYI comment summary is queued

### Requirement: Rail keyboard navigation and text editing exemption

Outside editable/form controls, Cmd+Up/Down SHALL select the previous/next selectable board in rail order, skip context headers and omitted empty boards, and clamp at the ends. Cmd+Left/Right and `[ ]` SHALL cycle through the board's non-empty tabs in either direction, skipping tabs with zero remaining items and wrapping at the ends. Ctrl+Up/Down/Left/Right SHALL be equivalent desktop aliases. Additional Alt/Shift modifiers and active IME composition SHALL not trigger navigation. Events originating in input, textarea, select, contenteditable or textbox-role controls or their descendants SHALL retain native editing behavior with no interception or prevented default. Handled navigation SHALL prevent default browser scrolling/history actions. Coordinator/tab changes SHALL preserve all drafts and queued actions.

#### Scenario: Traverse the filtered rail

- **WHEN** Cmd+Down advances from a board past an empty context header or omitted empty board
- **THEN** the next selectable board is selected without losing drafts

#### Scenario: Cross-platform tab shortcuts

- **WHEN** Ctrl+Right is pressed outside editable controls, followed by Ctrl+Left
- **THEN** the next non-empty tab is selected, then navigation returns to the previous non-empty tab

#### Scenario: Text field exemption

- **WHEN** a note box, input, contenteditable descendant or other exempt form control has focus and any Cmd/Ctrl arrow chord is pressed
- **THEN** selection and tab remain unchanged and the event retains native text-editing behavior

### Requirement: Phone coordinator drawer

At phone width the left rail SHALL collapse into a top coordinator trigger and modal drawer containing the same filtered, ordered board roster and context headers with labeled kind counts. Choosing a row SHALL select its board and close the drawer without losing drafts. Close/Escape SHALL dismiss the drawer; focus SHALL be trapped while open and restored to the trigger on close. A visible Decisions/FYIs tab bar SHALL always work; horizontal swipes on non-interactive main-pane background SHALL switch to the adjacent tab without intercepting text editing, option interactions or vertical scrolling. Phone operation SHALL require no keyboard shortcuts.

#### Scenario: Phone tree matches desktop

- **WHEN** the page is viewed at 390px and the coordinator trigger is tapped
- **THEN** the drawer shows the same nested/greyed/count-bearing rows as desktop without horizontal overflow

#### Scenario: Drawer selection keeps queued answers

- **WHEN** an answer is queued, another coordinator is selected in the drawer and the user returns
- **THEN** the first answer and note remain queued and Review queued shows both boards’ responses

#### Scenario: Touch navigation preserves editing

- **WHEN** the user swipes horizontally on board background versus inside a note or vertically to scroll
- **THEN** only the horizontal background gesture switches tabs and editing/vertical gestures remain native

### Requirement: Text-range annotations on decisions and FYIs

The page SHALL allow any nonempty span of rendered body or authored option text to be selected, including nested list text, option labels/summary/upside/downside/recommendation reason, and ranges spanning paragraphs, bullets, fields, bold/code/link text within one item. Subjects, headings and UI control text SHALL NOT be selectable annotation content; cross-item ranges SHALL be rejected without altering selection or drafts. A range SHALL identify its item revision, stable annotation ID, source-field paths, start/end UTF-16 offsets over rendered text, selected-text hash and up to 64 Unicode code points of prefix/suffix context at each boundary. A canonical ordered text projection SHALL use newlines between source fields and exclude markup, UI labels and highlight wrappers. The server SHALL validate the range against expected_updated_at and derive a quoted preview of at most 512 UTF-8 bytes without splitting characters. Longer selections SHALL retain their full range/hash even when previews shorten. Repeated and overlapping text SHALL remain distinguishable by offsets and IDs.

#### Scenario: Arbitrary and nested text

- **WHEN** Aaron selects part of a sentence, text across bold/link nodes, nested bullets or a span across paragraphs
- **THEN** only the selected range is anchored with offsets/context and formatting and links remain safely rendered

#### Scenario: Option text

- **WHEN** Aaron selects a phrase from option text including its label or recommendation reason
- **THEN** that exact phrase can be annotated without choosing the option

#### Scenario: Excluded boundaries

- **WHEN** a selection includes an item subject, heading, UI control or another item
- **THEN** annotation creation is refused clearly and no incorrect range is saved

#### Scenario: Repeated and long selection

- **WHEN** two identical phrases occur in one item and a selection exceeds its quote preview budget
- **THEN** offset/context/hash identify the intended occurrence and the full range remains recoverable even with a shortened preview

### Requirement: Selection toolbar and typed highlights

A nonempty valid mouse, touch or keyboard selection SHALL expose a small floating viewport-clamped toolbar with Copy, Delete and Comment, matching the installed Plannotator types. Comment SHALL open a quote-and-comment composer and require non-whitespace text before Save. Delete SHALL immediately save a DELETION suggestion with optional empty comment; it SHALL show a distinct red highlight/strikethrough without modifying board content. COMMENT SHALL show a distinct inline highlight. Replace/suggest and replacement payloads SHALL NOT be offered. Cancel/Escape SHALL discard only unsaved editor changes. Overlapping and identical ranges SHALL be allowed as distinct annotation IDs; the latest painted annotation SHALL receive direct highlight activation, and every overlapping annotation SHALL remain independently accessible/removable in the panel. Removing one SHALL preserve all remaining ranges.

#### Scenario: Toolbar and types

- **WHEN** Aaron selects text and activates Comment or Delete
- **THEN** Comment opens a composer and Delete queues a redline suggestion without requiring comment text; no Replace type appears

#### Scenario: Overlapping selections

- **WHEN** Aaron comments on a phrase and suggests deleting an overlapping span
- **THEN** both annotations persist, direct overlap activation selects the newest highlight and removing either preserves the other

#### Scenario: No source edits

- **WHEN** Aaron saves a Delete annotation
- **THEN** the coordinator-authored item body and option data remain unchanged until the coordinator acts on the suggestion

#### Scenario: Cancel and copy

- **WHEN** Aaron copies a selection or cancels a pending Comment
- **THEN** Copy changes no queued response and Cancel preserves existing saved annotations

### Requirement: Annotation sidebar and phone sheet

The page SHALL show an annotations panel for the current item in a desktop right column and a modal bottom sheet/drawer at phone width. Interacting with item content or its Annotations control SHALL select the current item. The desktop panel SHALL open when explicitly requested, when the current item has annotations, or when selection or editing is active. The panel SHALL list annotations in document order by start offset, end offset and creation order, with type, quoted selection and any comment. Entry activation SHALL scroll to and flash its highlight for two seconds. Highlight activation SHALL select the corresponding entry for editing/removal. Comments SHALL expose Edit, Save, Cancel and Remove; Delete suggestions SHALL expose Remove. The existing note SHALL be labeled General comment and remain the single whole-item feedback/required-answer-note store. It SHALL retain prior answer validation and the FYI note queue rules. The sheet SHALL have a labeled title, Close/Escape, focus trap/restoration and controls of at least 40px. Text selection on touch SHALL preserve native long-press/drag handles until the toolbar action captures the range; controls SHALL remain reachable with the on-screen keyboard. Keyboard users SHALL be able to select text normally or invoke Annotate/Enter from a focused passage as a whole-passage selection fallback, then reach the toolbar with Tab. Editing shortcuts SHALL not override text entry. Normal unselected link activation SHALL follow its URL; selection/annotation/highlight gestures SHALL neither follow links nor toggle radio choices, and SHALL not trigger tab swipes.

#### Scenario: Panel and highlight navigation

- **WHEN** Aaron activates a sidebar entry or an inline highlight
- **THEN** the corresponding entry/range becomes active, the passage scrolls into view and flashes without changing the answer

#### Scenario: Phone selection and sheet

- **WHEN** Aaron long-presses a phrase at 390px and opens Comment or the annotations list
- **THEN** native text selection yields the toolbar and the modal sheet/composer remains reachable without horizontal scrolling in either theme

#### Scenario: Keyboard path

- **WHEN** Aaron focuses a passage and invokes Annotate/Enter, then tabs to Comment
- **THEN** a captured selection reaches the labeled composer and Save/Cancel restores sensible focus

#### Scenario: Links and options

- **WHEN** Aaron follows an unselected reference link or selects linked/option text for annotation
- **THEN** only an ordinary link click navigates and annotation gestures never activate links or select options

#### Scenario: General comment

- **WHEN** Aaron writes whole-item feedback in the existing note
- **THEN** it is labeled General comment, uses the existing note field and does not create a second global-comment annotation

### Requirement: Queued annotation feedback

Saving a valid Comment or Delete annotation SHALL queue the item in the existing global response queue; typing in a composer alone SHALL NOT queue feedback. Review queued and Copy responses SHALL list every annotation beneath its owning coordinator/item with type, quoted selection and any comment, and explicitly identify Delete as a suggestion. A decision with annotations and no chosen answer SHALL queue Comment and remain open after acceptance, including a deletion-only response with no note. Option answers SHALL carry annotations; Something else and plain answers SHALL still require their general answer note. On FYIs, the first annotation SHALL default an unset action to Comment, and Dismiss plus annotations SHALL visibly become Comment and dismiss. Removing the last annotation SHALL unqueue an implicit annotation-only comment unless an explicit valid note comment remains. An FYI with an implicit Comment SHALL also stay queued when a non-whitespace general note remains. Both Submit and Submit & close SHALL send queued feedback across all boards/tabs through the same submission path.

#### Scenario: Deletion-only feedback

- **WHEN** Aaron saves a Delete suggestion on a structured or plain decision without an answer choice or note
- **THEN** the item queues Comment, acceptance counts as a comment and the decision remains open with unchanged read state/revision

#### Scenario: Answer and required note

- **WHEN** Aaron adds range annotations and chooses an option or Something else
- **THEN** the declared option answer includes all annotations; Something else and plain answers remain invalid without their required note

#### Scenario: FYI action conversion

- **WHEN** Aaron saves any annotation on an unset FYI or on Dismiss
- **THEN** the action becomes Comment or visibly becomes Comment and dismiss respectively

#### Scenario: Review and removal

- **WHEN** Aaron reviews multiple typed annotations then removes the only annotation from an otherwise untouched item
- **THEN** Review and Copy include every type/quote/comment and removal unqueues only the now-empty implicit response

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

### Requirement: Action and board todo parity in Decide

The SPA board, shared Decide rail and standalone /decide page SHALL expose Decisions, FYIs, Actions, Todos and Tasks in that order, with per-kind counts and all-kind launch focus. Pending items and board todos SHALL remain accessible without contributing to human-attention badges. The common priority order SHALL apply within each human-facing filtered view. Tasks SHALL use the coordinator-board task order and expose task evidence and blocker details in a read-only view. New cards SHALL show trigger/readiness, action blocking state and an exact copy control for command/step text. Action controls SHALL offer Done. Unstarted board todo controls SHALL offer Done, Dropped and Start it, with optional notes on these work actions. The page SHALL NOT execute stored steps. Existing tab shortcuts SHALL retain their cycling behavior. Every tab SHALL be accessible by visible controls, normal keyboard focus and adjacent-tab phone swipes.

#### Scenario: Open action from the TUI

- **WHEN** Aaron opens the selected action in the browser
- **THEN** its coordinator and Actions tab are selected with the exact step, Copy and Done visible

#### Scenario: Phone future work

- **WHEN** Aaron selects Todos at phone width to review his later follow-ups
- **THEN** deferred triggers, Done/Dropped and optional note remain reachable without horizontal overflow or keyboard shortcuts

### Requirement: Receipt-safe completion through the shared queue

Done, Dropped and Start it actions SHALL use the existing global response queue, review/copy summary, guarded draft persistence, per-item revision checks, role-batched submissions and durable receipts. Failed or uncertain submissions SHALL retain drafts and retry the identical action ID and frozen payload. Accepted actions SHALL clear only confirmed drafts and count toward Submit & close completion. A started todo SHALL stay visible as Started with its open count until coordinator resolution. A stale revision SHALL preserve notes while requiring explicit reconfirmation. Existing decision answers, FYI comments/dismissal and annotation behavior SHALL remain unchanged; annotation creation for the new kinds is outside this change.

#### Scenario: Mixed round

- **WHEN** Aaron queues a decision answer, FYI comment, action Done and board todo Dropped
- **THEN** both submit controls process every queued operation with correct summaries and only confirmed results clear drafts

#### Scenario: Uncertain completion retry

- **WHEN** the daemon commits Done but the response is lost before reload
- **THEN** the saved action ID/payload replay the stored receipt without another completion or coordinator notice

#### Scenario: Stale action

- **WHEN** the coordinator changes an action's step after Aaron queues Done
- **THEN** submission reports conflict, preserves the optional note and requires confirmation of the new revision

#### Scenario: Start a todo

- **WHEN** Aaron queues Start it on a todo and submits
- **THEN** the confirmed draft clears and the todo stays visible as Started without another response control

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

### Requirement: Aurora decision page appearance

The page SHALL use the dark Aurora palette regardless of browser or saved theme preferences. The board SHALL use frost-effect surfaces, pill tabs, a gradient headline and live remaining/queued counters. The focused card SHALL use a rotating violet-to-cyan border, and the ambient aurora and border animations SHALL stop under reduced motion. A recommended option SHALL show a pastel-blue border and reason box, with the Recommended pill next to the number key, including at phone width.

#### Scenario: Reduced motion and light system preference

- **WHEN** the browser prefers a light theme and reduced motion
- **THEN** the page remains dark and both animations are stopped

### Requirement: Fold complete queued responses

The page SHALL fold a complete queued response to a row showing the item number, readable subject and queued response, including at phone width. Clicking the row or pressing Enter on the focused or active row SHALL reopen it. Moving to another item, tab or coordinator SHALL fold it again. Undo and the X shortcut SHALL clear the queued response. An invalid, stale, unconfirmed or failed response SHALL remain expanded for editing or retry.

#### Scenario: Queue and reopen a complete option

- **WHEN** the user moves to a decision with J and picks an option with its number key
- **THEN** the card folds to a receipt, and Enter on that row reopens it for editing after the transition

#### Scenario: Move away and undo

- **WHEN** the user moves away from a reopened response and later undoes it
- **THEN** the row folds on departure, then expands and is removed from the queue on undo

### Requirement: Live remaining counts

Before submit, the hero, tabs and coordinator rail SHALL subtract each complete queued response that closes an item. A choice, Done, Dropped, Dismiss, or Comment and dismiss SHALL reduce the applicable count. Comment-only feedback and incomplete responses SHALL leave the count unchanged. Undo SHALL restore the count. The queue counter SHALL report queued responses on the selected board.

#### Scenario: Closing response and comment in one round

- **WHEN** the user queues an answer on Decisions and a standalone comment on FYIs
- **THEN** the Decisions tab and rail count drop immediately and the FYI count stays unchanged

### Requirement: Keyboard shortcut sheet and card controls

The page SHALL offer the shortcut sheet through the question-mark key and a visible help button, with action and key tooltips. J/K SHALL move the active card, 1–9 SHALL select an option or operate the numbered response button on the active card, R SHALL take the active recommendation and Shift+R SHALL take recommendations in the visible Decisions tab. N and Escape SHALL enter and leave the note, E SHALL defer or restore, A SHALL toggle annotations, D SHALL toggle deferred visibility, X SHALL undo, C SHALL copy the step and V SHALL review the queue. Cmd/Ctrl+Enter SHALL submit, and adding Shift SHALL submit and close. Editable fields and open dialogs SHALL keep their applicable native or local controls.

#### Scenario: Shortcut discovery and editing

- **WHEN** the user opens the shortcut sheet and later types a shortcut letter while editing a note
- **THEN** the sheet lists the supported actions and typing changes the note without navigating the board

#### Scenario: Number keys on response cards

- **WHEN** an FYI, action, or todo card is active
- **THEN** its response buttons show numbered key chips in display order, and pressing the matching number operates the button like a click. FYIs use 1 for Comment, 2 for Dismiss and 3 for Comment and dismiss. Actions use 1 for Done. Unstarted todos use 1 for Done, 2 for Dropped and 3 for Start it. Numbers entered in a note SHALL remain text. Escape SHALL leave the note and restore the card shortcuts.

### Requirement: Task boards in Decide

Decide SHALL list active task-owned boards in a flat Tasks group after the coordinator rows on desktop and in the phone drawer. The heading SHALL be omitted when no task board is visible. Task rows and board headings SHALL show the current task name. They SHALL retain the existing per-kind counts, selection, drafts, queue, board controls, and attention rules. The navigation and mixed item responses SHALL identify task owners explicitly while retaining the role ID as the board key.

#### Scenario: Mixed team and task boards

- **WHEN** coordinator boards and task boards are visible
- **THEN** coordinators keep rail order and nesting, with task boards under Tasks in task-name order with a stable task-ID tie-breaker

#### Scenario: Task-only entry and attention

- **WHEN** the only board belongs to a task with an open decision, FYI, or ready action
- **THEN** Decide selects it and the shared attention total includes those items under the same rules as coordinator items

#### Scenario: Board owner renamed

- **WHEN** a visible task is renamed after posting an item
- **THEN** its current name appears when the page refreshes and its unsent drafts remain keyed to the same board

#### Scenario: Board owner becomes a coordinator

- **WHEN** a task with a selected board and a queued Decide draft successfully becomes a coordinator
- **THEN** the board moves from Tasks to the coordinator rows under the new team name, and selection and the queued draft remain attached to the same role and item IDs

#### Scenario: Archive invalidates an open page

- **WHEN** a task is archived or deleted while its board is selected
- **THEN** the board leaves the visible navigation and attention totals, and direct board access is denied under the existing session rules

#### Scenario: Solo answer reaches the agent

- **WHEN** Aaron answers a decision on a solo board
- **THEN** the task's existing Hera doorbell points to its task-scoped inbox, and that inbox contains the durable reply labelled `Aaron (board)`

### Requirement: Note-only feedback on work items

A non-whitespace note typed on an open action or todo SHALL queue a comment when no work action is selected. It SHALL appear in review and copy, count as one queued response, and leave the open count unchanged. The page SHALL submit comment-only feedback through the owning role's receipt-backed endpoint. Explicit Done, Dropped and Start it selections SHALL carry their notes under the existing work action semantics. Revisions SHALL preserve the note and require reconfirmation before sending.

#### Scenario: Submit a note by itself

- **WHEN** Aaron types instructions on an action or todo without selecting a work action
- **THEN** Submit enables, Copy responses includes the instructions, and the board owner receives them while the item stays open.

#### Scenario: Recover a note after closure

- **WHEN** the coordinator closes an item with an undelivered work note
- **THEN** the note survives refresh and reload in the collapsed recovery row, where Aaron can copy or discard it without blocking other responses.

### Requirement: Aligned Decide rail counts

Each selectable coordinator or task board row SHALL end with one compact rounded group containing its Decisions, FYIs, Actions, Todos and Tasks counts in that order. Hairline dividers SHALL separate the segments. Nonzero counts SHALL retain their category colors and zeros SHALL be dim and neutral. The rail and drawer SHALL show a faint D F A T Tk legend above the roster, aligned to its count columns. Each count SHALL have a tooltip identifying its category. A queued response or needs-attention dot SHALL occupy a fixed slot immediately before the group. The slot SHALL retain its space while the dot is hidden.

The desktop rail SHALL fit common long board names at 1440px, with ellipsis for names that exceed the available space. The selected board SHALL remain readable at 1280px with annotations open.

#### Scenario: Compare coordinator and task counts

- **WHEN** a coordinator and a task have different counts and only one has a queued response
- **THEN** each category lines up with its legend and equivalent segment on the other row, zero slots are dim, and the dot's visibility does not move the groups

#### Scenario: Read a long board name

- **WHEN** a desktop viewport is 1440px wide
- **THEN** a name such as `customer-login-analytics` fits before the count group

### Requirement: Reuse the native Decide tab

Native Decide launchers SHALL use a shared opener. On macOS it SHALL attempt to activate an existing tab in the default browser whose origin and `/decide` path match the launch URL, regardless of the current board or query. It SHALL raise the matched window, select the tab, and hand off the requested board and item without replacing an active Decide document. The existing opener SHALL run on other platforms and whenever reuse is unavailable, denied, or exceeds approximately 1.5 seconds. Automation denial SHALL be logged at most once per process without credentials.

#### Scenario: Relaunch an open board

- **WHEN** a supported default browser has the Decide page open and the user launches the same board from Argus
- **THEN** the existing tab comes to the front, the page applies the new launch session and the existing item-focus rules, and typed notes remain in the page

#### Scenario: Switch boards from Argus

- **WHEN** a supported default browser has Decide open on another board for the same Argus instance
- **THEN** the same document selects the requested board and keeps its drafts across boards

#### Scenario: Reuse unavailable

- **WHEN** the platform or browser lacks reuse support, a matching tab is absent, or automation fails or times out
- **THEN** the standard opener receives the original launch URL

### Requirement: Local paths are actionable in Decide

The Decide page SHALL identify absolute and home-relative local paths in rendered decision, FYI and action bodies, option summary and tradeoffs, and rendered notes. It SHALL preserve ordinary text and current link, code and annotation behavior. Each recognized path SHALL offer Copy path. When embedded in Argus, activating a recognized path SHALL use the configured local-files API and open the shared file viewer.

#### Scenario: Copy an absolute screenshot location

- **WHEN** a card contains an absolute path
- **THEN** Decide offers a Copy path action for the original path

#### Scenario: Open from an HTTP page

- **WHEN** an operator activates an allowed absolute screenshot path on an HTTP(S) Decide page embedded in Argus
- **THEN** the modal shows the screenshot

#### Scenario: Home is unavailable

- **WHEN** a note cites a home-relative path and the page has no configured file viewer
- **THEN** the operator can copy the written path

#### Scenario: Clipboard is blocked

- **WHEN** the browser refuses an automatic copy
- **THEN** Decide presents selectable text for manual copy

#### Scenario: Open a home-relative path

- **WHEN** a rendered note cites a shareable path beginning with `~/`
- **THEN** the Argus daemon resolves the home directory and the modal opens that file

#### Scenario: Report an unavailable file

- **WHEN** the daemon denies a requested file or the file is absent
- **THEN** the modal explains the response and preserves the Copy path action

### Requirement: Read-only Tasks in Decide

Decide SHALL honor an explicit Task launch focus with the owning coordinator, Tasks tab and item selected. A launch targeting a finished Task SHALL accept the same role-scoped focus URL and enable Show finished to reveal the item. Normal attention launches SHALL keep their human-facing focus policy. Tasks cards SHALL expose the canonical task state, blocker details and linked evidence, including unavailable status, on desktop and phone. Task inspection and tab switching SHALL preserve pending drafts and queued responses for other items. The page SHALL exclude Tasks from the human response queue, completion controls, annotations and defer controls. The Tasks tab SHALL offer a focusable Show finished toggle with an accessible pressed state and use its opt-in scoped Decide item read to retrieve finished Tasks.

#### Scenario: Open a Task from the TUI with a draft present

- **WHEN** Aaron follows a Task-focused board launch and the same coordinator has an open decision and an existing Decide draft
- **THEN** the page selects the Task on its owner's board, shows its state and blocker or link details as applicable, and preserves the draft
- **AND** the Task offers no response action and contributes nothing to the queue

#### Scenario: Finished history on a phone

- **WHEN** Aaron enables Show finished on a phone with a queued response for another tab
- **THEN** Done and Dropped rows appear with readable outcomes and expandable notes
- **AND** disabling Show finished hides them and leaves the queued response intact

#### Scenario: Open a finished Task from the TUI

- **WHEN** Aaron follows a role-scoped link targeting a finished Task
- **THEN** Decide enables Show finished on the owning coordinator's Tasks tab, expands the requested row and focuses its summary

### Requirement: Answer hand-off and card progress

When the user selects a complete decision answer or queues an individual FYI dismissal, action completion or todo completion, Decide SHALL mark the chosen control, fold the card into a checked receipt and visibly hand focus to the next open card without a queued response. The arrival tag SHALL identify the item kind and its position in the current tab. The sticky progress control SHALL show each tab's current position, one navigable dot per visible item with its status, and previous and next controls that share J/K behavior. Unanswered cards waiting their turn SHALL be visually subdued and clicking a waiting card SHALL activate it. The page SHALL suppress repeated input during answer motion and preserve the active card across live updates. With reduced motion, the hand-off SHALL use an opacity fade only and retain the cue and progress.

#### Scenario: Answer and advance

- **WHEN** a user answers a question with another question open
- **THEN** the chosen option locks in, its card folds into a receipt, and the next question receives focus, an arrival tag and updated progress

#### Scenario: Complete a card by touch on each tab

- **WHEN** a reader taps Done on an action, Dismiss on an FYI, or Done on a todo at phone width
- **THEN** the selected control locks in and the card folds into a checked receipt with Undo
- **AND** the next open card receives focus, its tab-specific arrival tag and updated progress
- **AND** tapping Undo restores the completed card's response controls and open count

#### Scenario: Navigate to a receipt

- **WHEN** a user selects an answered item using K, the previous button or its dot
- **THEN** its folded row is focused with the arrival cue and Enter can reopen it

#### Scenario: A second input and a live invalidation arrive during the fold

- **WHEN** the user tries to answer again during the transition and a live update arrives
- **THEN** only the first answer is queued and the live changes appear with the active card's focus preserved

#### Scenario: Reduced motion

- **WHEN** a user answers with reduced motion enabled
- **THEN** the cards fade without movement and the tag, counter and dots are visible

#### Scenario: Phone toolbar stays below progress

- **WHEN** a user scrolls or advances to the next item at phone width
- **THEN** the board toolbar remains below the full sticky header, including its progress row

### Requirement: Phone decision touch interaction

At phone widths of 600 CSS pixels or below, Decide SHALL show a single footer row with a wide Submit (N) button, where N is the number of queued responses, and an adjacent overflow button. The overflow button SHALL open a bottom sheet with applicable actions. With queued responses the sheet SHALL include Review queued, Copy responses, Submit & close, and the current queue help. On a selected board with deferred items, the sheet SHALL contain Show deferred (N), where N is the board's deferred item count, or Hide deferred while they are shown. That action SHALL toggle the board filter and SHALL be reachable even while the footer shows Nothing queued. The phone board SHALL use the overflow sheet for this control and SHALL direct readers to it from the empty state when deferred items are available. Wider layouts SHALL retain the existing footer and toolbar toggle.

Focus SHALL move into the sheet on open. Backdrop taps, Escape, and activating a sheet action SHALL close the sheet and return focus to the overflow button when it remains available. An empty queue SHALL show a thin Nothing queued line and SHALL offer overflow only while at least one sheet action applies, including Hide deferred while the filter is active after the last deferred item is restored.

The phone board SHALL reserve the footer's actual height outside the scrollport, including the empty state. A touch on an available response control SHALL queue it and run the hand-off when the response completes the card.

#### Scenario: Select choices with the submit bar visible

- **WHEN** the reader scrolls an option on the first decision into view and taps it
- **THEN** Decide SHALL queue the choice, fold the answered card, and hand focus to the next unanswered decision
- **AND** the reader SHALL be able to scroll to and tap the last choice above the submit bar

#### Scenario: Navigate by touch

- **WHEN** the reader taps a dimmed waiting card's heading, an enabled progress arrow, or a progress dot
- **THEN** Decide SHALL activate the corresponding card

#### Scenario: Submit actions at phone width

- **WHEN** the reader queues two responses at phone width
- **THEN** the footer SHALL show Submit (2) and an overflow button
- **AND** the overflow sheet SHALL run the selected action and close
- **AND** submitting the last queued response SHALL replace the submit control with Nothing queued

#### Scenario: Dismiss the phone action sheet

- **WHEN** the reader opens the overflow sheet and taps the backdrop or presses Escape
- **THEN** the sheet SHALL close and focus SHALL return to the overflow button

#### Scenario: Show and hide deferred items with an empty queue

- **WHEN** a phone reader has two deferred items on the selected board and has queued no responses
- **THEN** the footer SHALL show Nothing queued alongside the overflow button and the sheet SHALL offer Show deferred (2)
- **AND** tapping it SHALL show deferred items and close the sheet
- **AND** tapping Hide deferred on reopening the sheet SHALL hide the items and close the sheet

### Requirement: Phone tab strip fits the board

At phone widths through 600 CSS pixels, Decide SHALL size the tabs from their contents, hide visual badges for zero counts, and retain accessible counts and nonzero badge colors. At 360 and 390 CSS pixels the strip SHALL display all five complete labels and up to two-digit counts in one row without clipping or horizontal scrolling. The selected pill and existing touch and keyboard navigation SHALL remain available. Wider layouts SHALL retain their existing tab presentation.

#### Scenario: Zero counts on a phone

- **WHEN** a reader views a board whose tab counts are all zero at 360 or 390 CSS pixels
- **THEN** all five labels fit in one row with zero badges hidden and accessible counts available

#### Scenario: Two-digit counts on a phone

- **WHEN** every tab has a count of 12 at either phone width
- **THEN** all five complete labels and badges fit inside the strip without horizontal scrolling
- **AND** tapping a tab selects its pill and opens its category

#### Scenario: Desktop tab presentation

- **WHEN** a reader opens the desktop layout
- **THEN** the existing tab spacing and visible zero badges are preserved

### Requirement: Readable Blocking pill on Decide action cards

The standalone Decide page SHALL show the Blocking label on blocking action cards with opaque text and a contrast ratio of at least 4.5:1 against the warning pill background at all supported viewport widths.

#### Scenario: Blocking action at phone and desktop widths

- **WHEN** a reader opens a blocking action card on Decide at phone or desktop width
- **THEN** the orange pill displays the word Blocking with opaque text and at least 4.5:1 contrast against the pill background

### Requirement: Theme assets through the proxy

The Argus Decide route allowlist SHALL include the pinned Takk page's theme assets (`/decide/theme.js`, `/decide/themes.css`, `/decide/custom-themes.css`) as read-only GET/HEAD routes, so the proxied page renders with its theme. No other theme route SHALL be reachable through Argus.

#### Scenario: Themed page loads

- **WHEN** a browser loads `/decide` through the Argus REST listener
- **THEN** every stylesheet and script the page references, including the theme assets, returns 200 and the page carries a `data-theme` attribute

#### Scenario: Theme assets are read-only

- **WHEN** a client sends POST to a theme asset path
- **THEN** Argus answers 404

### Requirement: Reply image routes through the Decide proxy

The Argus Decide proxy SHALL forward `PUT /api/v1/boards/{board}/items/{item}/reply-attachments/{attachment}` and `GET /api/v1/boards/{board}/receipts/{principal}/{action}/attachments/{attachment}` under the existing exact-path, scoped review-session and origin rules. It SHALL preserve the browser's Origin, CSRF, content type and expected revision headers and pass through Takk's CSP. The upload route SHALL accept bodies through 26 MiB at the proxy and return 413 above that limit. Embedded Takk v1.8.0 SHALL enforce its 25 MiB upload limit and return its own error for requests above 25 MiB through 26 MiB. The proxy cap SHALL apply only to the upload route.

#### Scenario: Paste a screenshot in framed Decide

- **WHEN** a reviewer pastes a supported screenshot within Takk's byte and canvas limits from the Argus Projects frame and Decide stages its image bytes
- **THEN** the PUT reaches Takk with the original image bytes, scoped review cookie and upload headers, and same-origin and blob image previews are permitted by Takk's CSP

#### Scenario: Reject an oversized upload

- **WHEN** a staged upload exceeds 26 MiB, including when the request has no declared length
- **THEN** Argus returns 413 before forwarding it

#### Scenario: Enforce the upstream image limit

- **WHEN** a staged upload exceeds 25 MiB and is at most 26 MiB
- **THEN** the proxy forwards Takk's 413 response and error message

#### Scenario: Fetch a receipt image

- **WHEN** Decide fetches a receipt image
- **THEN** the proxy forwards the scoped review cookie, strips any bearer authorization, and preserves Takk's authorization result, original image bytes and image content type

#### Scenario: Browser storage refuses a pasted screenshot

- **WHEN** a reviewer pastes a supported screenshot in framed Decide and the browser refuses local draft storage
- **THEN** embedded Takk keeps the image available in page memory so the reviewer can preview, stage and submit it through Argus

### Requirement: Search route through the Decide proxy

The Argus Decide proxy SHALL forward `GET /api/v1/search` under the existing exact-path and scoped review-session rules, with the query string passed through unchanged. It SHALL strip bearer credentials and forward only the scoped review cookie, so Takk rejects a request without a valid review session. Other methods and sub-paths SHALL return 404.

#### Scenario: Search from Decide through Argus

- **WHEN** a reviewer searches from Decide opened through Argus
- **THEN** the GET reaches Takk with its query string and the scoped review cookie

#### Scenario: Search without a review session

- **WHEN** a request to the search route carries only a bearer token
- **THEN** the bearer is stripped and Takk's 401 is returned

#### Scenario: Other search routes

- **WHEN** a non-GET request or a sub-path of the search route is sent
- **THEN** Argus returns 404

### Requirement: Markdown in item bodies

Decide item bodies SHALL render the Markdown the pinned Takk release supports, including italics, pipe tables, alert quotes, nested lists and attribute-free `<details>` blocks. Other HTML SHALL remain text and images SHALL NOT load. Wide content SHALL NOT make the page scroll sideways on a phone.

#### Scenario: Formatted body on desktop and phone

- **WHEN** an item body has italics, a table, an alert, a nested list and a details block
- **THEN** each renders as formatting at desktop and phone widths

### Requirement: Items left counts what waits on the person
The Decide page through Argus SHALL count only open, non-deferred decisions, FYIs and actions that have not been sent back and are not waiting on a pending trigger as items left, never todos or tasks. A waiting action SHALL stay listed in the Actions tab. Argus's own per-board read (`decide-items`) SHALL apply the same rule to its action count, SHALL NOT count a sent-back todo as a todo, and SHALL still return both items.

#### Scenario: A board with one item of each kind
- **WHEN** a board holds one open decision, FYI, action, todo and task
- **THEN** the page says three items are left

#### Scenario: A waiting action
- **WHEN** a board holds one open decision and one action whose trigger is pending
- **THEN** the page says one item is left and `decide-items` returns both items with an action count of zero

### Requirement: Decide button names blockers

While any visible board has blockers, the web app's Decide button SHALL show a warning mark with their number and the accessible name "N blocking", beside the unchanged total. It SHALL show nothing extra when there are none or counts are unavailable.

#### Scenario: Blocker present

- **WHEN** one board has one blocking action
- **THEN** the Decide button shows the total and "1 blocking"

