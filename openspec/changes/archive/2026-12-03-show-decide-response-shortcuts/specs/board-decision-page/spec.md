## MODIFIED Requirements

### Requirement: Round contents and layout

The page SHALL be one shared two-pane view: a desktop left board nav and one selected board in the main pane. The coordinator portion of the nav SHALL mirror the Hera rail’s visible coordinator membership, canonical parent nesting and traversal order, excluding archived, hidden or nuked coordinators/orchestrators and all plain workers. Only sub-coordinators SHALL appear as children. Rail-induced pinned/kanban ordering SHALL be preserved; kanban section headings/fold controls are an intentional presentation non-goal. The rail SHALL omit boards with zero unresolved items, except for the selected board. Deferred items SHALL count for rail membership so they remain reachable. Empty ancestors of listed boards SHALL appear as nonselectable headers. Listed boards SHALL retain canonical order and show accessible counts for each populated kind. Display filtering SHALL NOT change board authorization.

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
- **THEN** it stays selected and listed without counts until the user navigates away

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

### Requirement: Keyboard shortcut sheet and card controls

The page SHALL offer the shortcut sheet through the question-mark key and a visible help button, with action and key tooltips. J/K SHALL move the active card, 1–9 SHALL select an option or operate the numbered response button on the active card, R SHALL take the active recommendation and Shift+R SHALL take recommendations in the visible Decisions tab. N and Escape SHALL enter and leave the note, E SHALL defer or restore, A SHALL toggle annotations, D SHALL toggle deferred visibility, X SHALL undo, C SHALL copy the step and V SHALL review the queue. Cmd/Ctrl+Enter SHALL submit, and adding Shift SHALL submit and close. Editable fields and open dialogs SHALL keep their applicable native or local controls.

#### Scenario: Shortcut discovery and editing

- **WHEN** the user opens the shortcut sheet and later types a shortcut letter while editing a note
- **THEN** the sheet lists the supported actions and typing changes the note without navigating the board

#### Scenario: Number keys on response cards

- **WHEN** an FYI, action, or todo card is active
- **THEN** its response buttons show numbered key chips in display order, and pressing the matching number operates the button like a click. FYIs use 1 for Comment, 2 for Dismiss and 3 for Comment and dismiss. Actions use 1 for Done. Unstarted todos use 1 for Done, 2 for Dropped and 3 for Start it. Numbers entered in a note SHALL remain text. Escape SHALL leave the note and restore the card shortcuts.
