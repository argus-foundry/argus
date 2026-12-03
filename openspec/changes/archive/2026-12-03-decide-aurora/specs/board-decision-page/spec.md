## MODIFIED Requirements

### Requirement: Daemon-served decision page

The daemon SHALL serve a standalone page at `GET /decide` from its REST server, without authentication because the page shell contains no data, listed as an exact path in the auth middleware's skip list. The page SHALL make no request to any host other than the daemon that served it. It SHALL render all text with text nodes (never `innerHTML`), supporting paragraphs, `- ` and `1. ` lists, paired `**bold**` spans and backtick code spans in situation text. It SHALL be usable at phone width.

#### Scenario: Shell without data

- **WHEN** a client requests `/decide` with no credentials
- **THEN** the page shell is served and contains no board data, item ids or tokens

#### Scenario: No third-party requests

- **WHEN** the page loads
- **THEN** it issues no request to any external host, including web-font hosts

#### Scenario: Hostile board text

- **WHEN** an item subject, body, option or note contains markup such as `<img onerror=…>`
- **THEN** it is displayed as literal text and nothing executes

### Requirement: Round contents and layout

The page SHALL be one shared two-pane view: a desktop left coordinator nav and one selected coordinator’s board in the main pane. The nav SHALL mirror the Hera rail’s visible coordinator membership, canonical parent nesting and traversal order, excluding archived, hidden or nuked coordinators/orchestrators and all plain workers. Only sub-coordinators SHALL appear as children. Rail-induced pinned/kanban ordering SHALL be preserved; kanban section headings/fold controls are an intentional presentation non-goal. Every visible coordinator SHALL remain listed when empty, shown greyed out with no count labels and still selectable. Non-empty rows SHALL show small open counts for each populated kind, with accessible kind labels. The selection indicator SHALL remain distinct on greyed rows. Item counts SHALL NOT reorder or remove coordinators.

The main pane SHALL expose Decisions and FYIs tabs showing the selected board’s open counts, never aggregate tab counts. Open cards SHALL be ordered by item ID and resolved items omitted on initial load. An empty selected coordinator SHALL show `Nothing open for <name>` in both tabs except for the transient confirmation after Submit. Both tabs SHALL stay available with zero counts. TUI launch SHALL select the requested visible coordinator even when empty; phone launch SHALL select the first non-empty coordinator in nav order, or the first row if all are empty. With no visible coordinators the page SHALL show a whole-page empty state. Initial tab SHALL be Decisions unless only FYIs are open; a valid focus SHALL select the item’s tab and scroll/highlight it. Subsequent coordinator changes SHALL preserve the user-selected tab and all drafts/queued actions.

A structured decision SHALL render its subject as question, body as situation, selectable option cards with label, summary, Upside and Downside rows, Recommended pill/reason, dashed Something else card and optional note. A plain decision SHALL show subject, body and required note. The Decisions tab SHALL offer a take-recommendations button selecting only recommended undecided decisions on the selected board. FYIs SHALL render subject/body with the same safe text/link renderer, comment field and exclusive Comment, Dismiss, or Comment and dismiss pending action. Typing alone SHALL NOT queue an FYI action. Comment actions SHALL require non-whitespace notes. One persistent Review queued control and two submission controls, Submit and Submit & close, SHALL cover all queued actions across boards and tabs. Submission SHALL require at least one queued action and valid required notes for every queued card, including hidden tabs and unselected boards.

Review queued SHALL be explicit, contain only actually queued responses grouped by coordinator, and use left-aligned content, one status line per item and small left-aligned action buttons. The footer SHALL omit cumulative confirmed counts, use correct singular board/coordinator labels, and disable submission when nothing is queued.

Saved annotations SHALL additionally queue feedback and satisfy comment content as defined by Queued annotation feedback; the original typing-only and answer-note rules remain for unsaved text and answers. FYI Dismiss with saved annotations SHALL be visibly Comment and dismiss. Annotation-only decision comments SHALL use the same global review/submit controls.

#### Scenario: Membership mirrors the rail

- **WHEN** Hera shows visible coordinators, a hidden coordinator, an archived coordinator and plain workers
- **THEN** the page lists exactly the visible coordinators in the rail’s order and no hidden/archived coordinator or worker

#### Scenario: Nested sub-coordinator

- **WHEN** a visible coordinator owns a sub-coordinator plus plain workers
- **THEN** the sub-coordinator is indented beneath its canonical parent and workers are absent

#### Scenario: Greyed empty row

- **WHEN** a coordinator has no open decisions or FYIs, including after its last item is dismissed
- **THEN** its nav row stays in place, greyed with no counts and still selectable, and either tab shows `Nothing open for <name>` outside the transient submit confirmation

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

- **WHEN** no coordinator is visible under rail rules
- **THEN** the page shows a no-coordinators empty state without inventing a selectable board

### Requirement: Rail keyboard navigation and text editing exemption

Outside editable/form controls, Cmd+Up/Down SHALL select the previous/next coordinator in depth-first nav order, including greyed rows and nested sub-coordinators, clamping at the ends. Cmd+Left/Right and `[ ]` SHALL cycle through the board's non-empty tabs in either direction, skipping tabs with zero remaining items and wrapping at the ends. Ctrl+Up/Down/Left/Right SHALL be equivalent desktop aliases. Additional Alt/Shift modifiers and active IME composition SHALL not trigger navigation. Events originating in input, textarea, select, contenteditable or textbox-role controls or their descendants SHALL retain native editing behavior with no interception or prevented default. Handled navigation SHALL prevent default browser scrolling/history actions. Coordinator/tab changes SHALL preserve all drafts and queued actions.

#### Scenario: Traverse empty and nested boards

- **WHEN** Cmd+Down advances from a parent to its empty sub-coordinator and then the next coordinator
- **THEN** each row is selected in rail order, including the greyed sub-coordinator, without losing drafts

#### Scenario: Cross-platform tab shortcuts

- **WHEN** Ctrl+Right is pressed outside editable controls, followed by Ctrl+Left
- **THEN** the next non-empty tab is selected, then navigation returns to the previous non-empty tab

#### Scenario: Text field exemption

- **WHEN** a note box, input, contenteditable descendant or other exempt form control has focus and any Cmd/Ctrl arrow chord is pressed
- **THEN** selection and tab remain unchanged and the event retains native text-editing behavior

### Requirement: Annotation sidebar and phone sheet

The page SHALL show an annotations panel for the current item in a desktop right column and a modal bottom sheet/drawer at phone width. Interacting with item content or its Annotations control SHALL select the current item. The desktop panel SHALL open when explicitly requested, when the current item has annotations, or when selection or editing is active. The panel SHALL list annotations in document order by start offset, end offset and creation order, with type, quoted selection and any comment. Entry activation SHALL scroll to and flash its highlight for two seconds. Highlight activation SHALL select the corresponding entry for editing/removal. Comments SHALL expose Edit, Save, Cancel and Remove; Delete suggestions SHALL expose Remove. The existing note SHALL be labeled General comment and remain the single whole-item feedback/required-answer-note store. It SHALL retain prior answer validation and explicit FYI queue semantics. The sheet SHALL have a labeled title, Close/Escape, focus trap/restoration and controls of at least 40px. Text selection on touch SHALL preserve native long-press/drag handles until the toolbar action captures the range; controls SHALL remain reachable with the on-screen keyboard. Keyboard users SHALL be able to select text normally or invoke Annotate/Enter from a focused passage as a whole-passage selection fallback, then reach the toolbar with Tab. Editing shortcuts SHALL not override text entry. Normal unselected link activation SHALL follow its URL; selection/annotation/highlight gestures SHALL neither follow links nor toggle radio choices, and SHALL not trigger tab swipes.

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

## REMOVED Requirements

### Requirement: Remembered decision page appearance

**Reason** — Aurora uses one dark palette.

**Migration** — The page applies Aurora directly. Saved preferences are ignored.

## ADDED Requirements

### Requirement: Aurora decision page appearance

The page SHALL use the dark Aurora palette regardless of browser or saved theme preferences. The board SHALL use frost-effect surfaces, pill tabs, a gradient headline and live remaining/queued counters. The focused card SHALL use a rotating violet-to-cyan border, and the ambient aurora and border animations SHALL stop under reduced motion. A recommended option SHALL show a pastel-blue border and reason box, with the Recommended pill next to the number key, including at phone width.

#### Scenario: Reduced motion and light system preference

- **WHEN** the browser prefers a light theme and reduced motion
- **THEN** the page remains dark and both animations are stopped

### Requirement: Fold complete queued responses

The page SHALL fold a complete queued response to a row showing the item number, readable subject and queued response, including at phone width. Clicking the row or pressing Enter on the focused or active row SHALL reopen it. Moving to another item, tab or coordinator SHALL fold it again. Undo and the X shortcut SHALL clear the queued response. An invalid, stale, unconfirmed or failed response SHALL remain expanded for editing or retry.

#### Scenario: Queue and reopen a complete option

- **WHEN** the user moves to a decision with J and picks an option with its number key
- **THEN** the card folds immediately and Enter on that row reopens it for editing

#### Scenario: Move away and undo

- **WHEN** the user moves away from a reopened response and later undoes it
- **THEN** the row folds on departure, then expands and is removed from the queue on undo

### Requirement: Live remaining counts

Before submit, the hero, tabs and coordinator rail SHALL subtract each complete queued response that closes an item. A choice, Done, Dropped, Dismiss, or Comment and dismiss SHALL reduce the applicable count. Comment-only feedback and incomplete responses SHALL leave the count unchanged. Undo SHALL restore the count. The queue counter SHALL report queued responses on the selected board.

#### Scenario: Closing response and comment in one round

- **WHEN** the user queues an answer on Decisions and a standalone comment on FYIs
- **THEN** the Decisions tab and rail count drop immediately and the FYI count stays unchanged

### Requirement: Keyboard shortcut sheet and card controls

The page SHALL offer the shortcut sheet through the question-mark key and a visible help button, with action and key tooltips. J/K SHALL move the active card, 1–9 SHALL select an option or action, R SHALL take the active recommendation and Shift+R SHALL take recommendations in the visible Decisions tab. N and Escape SHALL enter and leave the note, E SHALL defer or restore, A SHALL toggle annotations, D SHALL toggle deferred visibility, X SHALL undo, C SHALL copy the step and V SHALL review the queue. Cmd/Ctrl+Enter SHALL submit, and adding Shift SHALL submit and close. Editable fields and open dialogs SHALL keep their applicable native or local controls.

#### Scenario: Shortcut discovery and editing

- **WHEN** the user opens the shortcut sheet and later types a shortcut letter while editing a note
- **THEN** the sheet lists the supported actions and typing changes the note without navigating the board
