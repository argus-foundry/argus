## ADDED Requirements

### Requirement: Hosted board cutover preserves identifiers and history

The Argus daemon SHALL call the standalone board service over versioned REST for board state after a single-writer cutover. Argus SHALL preserve existing REST and MCP authorization, item and board identifiers, history, revisions, receipts and pending local notice delivery. TUI, web and macOS SHALL retain their existing board interactions through the Argus adapter.

#### Scenario: Retry a migrated response

- **WHEN** a client retries a previously accepted response with its original action ID after cutover
- **THEN** Argus returns the original receipt, retains the original board item link and creates no new response or notice

#### Scenario: Outage while reading a board

- **WHEN** the hosted service is unreachable
- **THEN** Argus reports board unavailability or marks the last snapshot stale, preserves response drafts for retry and leaves non-board functionality available

### Requirement: Archive uses authoritative hosted board state

Argus SHALL apply its archive and recovery policies to authoritative hosted board state. A guarded archive SHALL fence concurrent board writes during eligibility checks and lifecycle commit. Argus SHALL durably reconcile FYI forwarding and source resolution using one service operation identity per archive.

#### Scenario: Board status is unavailable

- **WHEN** Argus cannot verify the status of a board required for guarded archive
- **THEN** it reports that eligibility could not be verified and leaves the task and board active

#### Scenario: Restart during FYI forwarding

- **WHEN** archive commits locally and Argus restarts before it receives confirmation of FYI forwarding
- **THEN** it resumes the same operation and each forwarded FYI appears once on the parent board with its corresponding child item resolved

## MODIFIED Requirements

### Requirement: Durable coordinator-owned board

The system SHALL store stable numeric-id items owned by coordinator role, with decision/fyi/action/todo/task kind, one-line subject, body, created/updated timestamps, read state, resolved state, resolver and optional resolution note. Agent board tools SHALL authorize a real coordinator binding or the task's own solo board binding for all item kinds as defined by Task-owned board creation. Material edits to human-facing kinds SHALL mark unread and identical edits SHALL preserve read state. Task rows SHALL remain read without acknowledgment and publish their own authored changes.

The hosted board service SHALL be authoritative for board items, responses and receipts after cutover. Argus SHALL map existing role/task identities and numeric item IDs to service records while retaining current authorization and presentation.

#### Scenario: Material edit and recycle

- **WHEN** a coordinator changes a read item's body and its session recycles
- **THEN** the same role retains the same unread item id and the fresh coordinator sees open ids and subjects in join, status and recycle context

#### Scenario: Ownership enforcement

- **WHEN** a worker or another coordinator attempts to mutate an item
- **THEN** the operation is rejected without changing the item

#### Scenario: Edit races a read acknowledgment

- **WHEN** the agent materially edits an item after Aaron expands its prior revision but before the asynchronous read acknowledgment commits
- **THEN** the edited item remains unread

### Requirement: FYI comment summaries in the board-notice outbox

A successful FYI batch containing new comments SHALL create exactly one summary notice for the owning coordinator. The service SHALL record the durable notice in the same transaction as the accepted board mutation. Argus SHALL deduplicate by service notice ID and atomically record the corresponding self-addressed Hera message and its receipt before acknowledging handoff. The display attribution SHALL use the configured human label (default `Aaron (board)`). It SHALL list commented item IDs/subjects/notes in ID order, explicitly distinguishing open commented items from comment-and-dismiss items already resolved, followed by that coordinator's remaining open decision and FYI IDs. Silent dismissals SHALL NOT appear as feedback entries or generate notices, though their state SHALL be reflected in remaining-open IDs when a comment notice is produced. A batch with no new comments SHALL enqueue no notice. Summary size SHALL stay within 64 KiB using evenly budgeted notes, preserving full notes in action receipts; shortened notes SHALL end with a pointer naming role ID and action ID. An authenticated `GET /api/hera/roles/{role_id}/board/fyi-actions/{action_id}` SHALL return the successful receipt and full comment to master/device clients and return 404 for an unknown receipt; decision sessions and scope tokens SHALL receive 403. This read route SHALL be documented for coordinator recovery through the authenticated API proxy. The Argus outbox record SHALL be durable and deduplicated even when no binding exists at commit, and SHALL never also create a dropped notice.

The same existing summary SHALL include each annotation as a type, quoted selection and any comment; no separate annotation notice SHALL be sent. Notes and annotation entries SHALL share the 64 KiB summary budget, with a role/action receipt pointer for every shortened or omitted entry. Full stored annotation feedback SHALL be included in the privileged receipt response.
#### Scenario: Large annotation summary

- **WHEN** sixteen FYI actions each carry twenty 4 KiB annotations
- **THEN** the single existing batch summary fits 64 KiB, identifies shortened/omitted feedback with receipt pointers and full feedback remains retrievable

#### Scenario: Mixed comments and dismissals

- **WHEN** a batch comments on one FYI, comments and dismisses another, and silently dismisses a third
- **THEN** one notice describes the first two with their different open/resolved states, no feedback entry describes the silent dismissal and remaining-open IDs reflect all committed changes

#### Scenario: Oversized combined notes

- **WHEN** sixteen comments each contain 4 KiB
- **THEN** full notes survive in receipts, the summary stays within 64 KiB and each shortened note points to its retrievable role/action receipt

#### Scenario: Coordinator unbound

- **WHEN** a comment commits while the coordinator has no binding
- **THEN** feedback remains in the outbox and is delivered once a binding exists without loss or duplication

### Requirement: Durable human decision annotations

Each stored annotation SHALL retain its type, stable ID, server-validated range offsets/context and quote preview. COMMENT requires a nonempty comment; DELETION may have an empty comment and denotes a removal suggestion, never a direct board edit. Summaries and full receipt recovery SHALL expose type, quote and any comment; no replacement text field SHALL exist because Replace is not supported. Coordinators SHALL address deletion suggestions as well as comments.

Annotation-bearing answers and all decision comments SHALL have durable receipts keyed by owning role and action ID, with normalized payload fingerprint, original revision, annotation IDs/types, range offsets/context, server-derived quote text and full comments retained for board-history lifetime. Decision comments SHALL leave the decision open with unchanged revision/read state. Receipt, resolution if any and one answer-route notice SHALL commit atomically in the service and be handed off to the Argus outbox under the same notice ID. The outbox attribution SHALL use the configured human display label. Summaries SHALL distinguish comments still open from answers already resolved and include remaining open IDs of both kinds. Quotes SHALL be bounded to 512 UTF-8 bytes without splitting characters. Summary notes/annotations SHALL fit 64 KiB with receipt recovery pointers. Identical receipt replay SHALL precede current item checks and create no duplicate notices/events. Changed-payload ID reuse SHALL be invalid. New feedback on already-closed items SHALL be invalid rather than accepted as delivered. Resident approvals SHALL remain protected. Successful annotation feedback SHALL survive daemon restarts/coordinator recycles and pending notices SHALL deliver once binding exists.

#### Scenario: Atomic annotation response

- **WHEN** the process exits around receipt/notice commit
- **THEN** either neither commits or full receipt and pending single summary exist; delivery later occurs once

#### Scenario: Decision comment replay

- **WHEN** a successful comment is retried after restart and item revision change
- **THEN** the original receipt result returns and no new message or mutation occurs

#### Scenario: Closed elsewhere

- **WHEN** fresh annotation feedback targets an already-resolved decision
- **THEN** invalid reports undelivered feedback and no receipt/notice falsely confirms delivery

#### Scenario: Owner isolation

- **WHEN** a summary includes annotations from one coordinator batch
- **THEN** it contains no other coordinator board content

### Requirement: Durable action and board todo completion

An action SHALL resolve as `done` with optional note. A board todo SHALL resolve as `done` or `dropped` with optional note. Before start either Aaron or its coordinator can resolve it. After start its coordinator owns final resolution. Resolution SHALL store outcome in resolution_choice, resolver and note, atomically enqueue a durable service notice for handoff to the coordinator through Argus and publish an event only after commit. Human operations SHALL require expected revision, use idempotent action receipts and reject incompatible outcomes/kinds. Agent resolution SHALL default to done for these kinds and accept an explicit dropped outcome only for board todos. Read/acknowledgment SHALL NOT complete either kind, and no UI SHALL execute commands. Existing decision/FYI resolution and notice semantics SHALL remain unchanged.

#### Scenario: Human completion survives delivery loss

- **WHEN** Aaron marks an action done, the transaction commits and the HTTP response or live notice delivery is lost
- **THEN** the optional note and done outcome persist, retry replays the same receipt and exactly one notice remains deliverable

#### Scenario: Team work dropped

- **WHEN** Aaron or its coordinator resolves an older board todo for team work as dropped
- **THEN** it resolves with dropped outcome and its notice distinguishes dropped from done

#### Scenario: Invalid or stale completion

- **WHEN** Aaron attempts dropped on an action or completes a stale revision
- **THEN** the operation returns invalid or conflict without changing the item or sending a completion notice

### Requirement: Durable board todo start

Aaron SHALL be able to start an open, unstarted todo via the human board action batch using `action: "start"` and an optional note. The action SHALL record `started_at`, advance `updated_at`, and atomically store a `started` action receipt and a durable service notice to the owning coordinator, handed off through the Argus board completion feedback path. It SHALL publish the normal board update after commit. The todo SHALL remain open, quiet and listable with its started timestamp until resolved. Existing deferral and trigger metadata SHALL be preserved. Coordinators SHALL be able to identify started work in board recovery and SHALL finalize it as done or dropped. A started todo's kind SHALL remain todo.

#### Scenario: Approve work

- **WHEN** Aaron starts a todo at the current revision
- **THEN** the board displays it as Started and the owning coordinator's inbox contains “Aaron said start todo #N”

#### Scenario: Retry and close

- **WHEN** the identical start action is retried after the coordinator marks it done or dropped
- **THEN** its original receipt is returned without a second start notice or reopening the item

#### Scenario: Reject invalid or stale start

- **WHEN** the action targets a non-todo, a stale revision, or a todo already started or resolved
- **THEN** it cannot create a new approval or notice

### Requirement: Task-owned board creation

An active ordinary Argus task with neither a team binding nor a solo board SHALL provision its solo orchestrator, coordinator-kind role, live owner binding, and first hosted item through one idempotent provisioning operation. Argus SHALL expose the new board only once its owner binding and first item are ready. Provisioning occurs on its first valid `hera_board_post`, including a `task` item and an explicit `scope=task` post. The board SHALL be unique to the task and share the normal item kinds, metadata, authorization by owner, and board semantics.

#### Scenario: Concurrent first posts

- **WHEN** two valid posts race from the same eligible task
- **THEN** both items belong to the same single task board and live binding

#### Scenario: Calls before creation

- **WHEN** an eligible task with no board lists, updates, resolves, or makes an invalid post
- **THEN** list returns empty, update/resolve report item-not-found, an invalid post reports validation failure, and no board is created

#### Scenario: No fallback for team tools or targets

- **WHEN** a worker or freelancer lacking a task board calls a board tool, or a caller explicitly targets a nonexistent orchestrator
- **THEN** the existing failure behavior applies and the call creates no board

### Requirement: Task board lifecycle and recovery

A solo task board SHALL follow its owner's archive, restore, and deletion. Archival SHALL close open decisions, actions, todos, and Tasks as dropped with a task-archive note, close open FYIs without forwarding, hide the board, and end the binding. Argus SHALL fence service writes and hide the board and end the binding in the task archive transaction, then reconcile the hosted close by operation ID. Archive SHALL create no notice for this cleanup. Restoring the task SHALL reactivate the same board with resolved history and earlier committed notices, without reopening items. Deleting or pruning the owner SHALL remove the entire board and its dependent records through a fenced durable deletion operation. Argus SHALL revoke access at local deletion and finish removing hosted records before reporting board deletion complete. These rules also apply after the owner joins a team as a worker or freelancer. On promotion to coordinator, normal coordinator board lifecycle rules SHALL take over.

#### Scenario: Archive races a board request

- **WHEN** a solo board request races the archive of its owner
- **THEN** the request either commits before archive or is rejected after archive, leaving no open items after archive and creating no post-archive notice

#### Scenario: Restore archived task

- **WHEN** an archived task is restored
- **THEN** its board has the same identity, resolved items and receipts, and previous committed notices are available again

#### Scenario: Hard deletion

- **WHEN** the task is deleted directly or pruned
- **THEN** no solo orchestrator, role, binding, board item, notice, or dependent receipt survives

#### Scenario: Recovery

- **WHEN** the agent recovers an active task with an existing solo board
- **THEN** board recovery includes open item IDs and subjects without marking anything read and gives task-specific guidance
