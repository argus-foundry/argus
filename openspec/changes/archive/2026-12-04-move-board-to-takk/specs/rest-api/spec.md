## MODIFIED Requirements

### Requirement: Board decision launch link

`POST /api/hera/roles/{role_id}/board/decision-link` SHALL require a master or device token and return `{"url":"/decide#ticket=<opaque>&board=<board_id>[&item=<item_id>]"}` for an eligible coordinator. The optional `focus_item_id` body field SHALL select an item on that board, including a finished item. The Takk ticket SHALL be short-lived and single-use. The board and item fragment fields SHALL select initial focus. Unknown coordinators SHALL return 404 `board_item_not_found`, non-coordinators SHALL return 400 `invalid_request` and hidden, archived or nuked roles SHALL be refused. Empty boards SHALL be valid launch targets. The link SHALL be returned with `Cache-Control: no-store`, and the ticket SHALL stay out of logs.

#### Scenario: TUI preselection

- **WHEN** a master/device client launches an empty visible coordinator role
- **THEN** it receives a Takk launch URL that selects the coordinator's board and scopes access to boards visible on the rail

#### Scenario: Invalid target

- **WHEN** the target is unknown, non-coordinator or not visible under rail rules
- **THEN** launch is rejected with no ticket or unauthorized board access

### Requirement: Board decisions read endpoint

The REST API SHALL expose `GET /api/hera/roles/{role_id}/board/decisions`, accepting a master or device token for an eligible coordinator role, returning `{"role_id":N,"coordinator":"<name>","items":[…]}` where `items` are the role's open `decision` items in ascending id order. Each item SHALL carry `id`, `subject`, `body`, `updated_at`, `structured` (null for a plain item) and `read`. The endpoint SHALL NOT mark items read and SHALL NOT include `fyi` or resolved items.

#### Scenario: Round contents

- **WHEN** a board has two structured decisions, one plain decision, one fyi and one resolved decision
- **THEN** the response lists the three open decisions in id order and omits the fyi and the resolved item

#### Scenario: Read state untouched

- **WHEN** the endpoint is called
- **THEN** no item's read state or `updated_at` changes

### Requirement: Board answers endpoint

The REST API SHALL expose `POST /api/hera/roles/{role_id}/board/answers`, accepting a master or device token for an eligible coordinator role, with body `{"answers":[{"item_id":N,"expected_updated_at":"<RFC3339>","choice":"<option id>|other","note":"<text>"}]}`. The body SHALL contain exactly one JSON value, at most 16 answers, notes of at most 4 KiB, a nonzero `expected_updated_at` per answer, and SHALL be consumed through EOF before any mutation. The endpoint SHALL return 200 with `{"results":[{"item_id":N,"outcome":"<outcome>","item":{…}}],"unread_count":N}` where each outcome is one of `resolved`, `conflict`, `already_resolved`, `not_found` or `invalid`, and `item` is the current item for `conflict` outcomes. A malformed body SHALL return 400 `invalid_request`. All `resolved` items and the single summary message described in `board-decision-page` SHALL commit in one transaction; non-`resolved` outcomes SHALL change nothing and SHALL NOT prevent other answers in the same request from resolving. A `hera.board_changed` event SHALL be emitted once per resolved item after commit.

The answer payload SHALL additionally accept action (answer/comment; omitted means answer), action_id and annotations. Every annotation SHALL carry a unique annotation_id, type (COMMENT or DELETION), source-field start/end paths and UTF-16 rendered-text offsets, selected-text hash and prefix/suffix context bounded to 64 Unicode code points per boundary, plus optional comment; the server SHALL derive and persist its quote from the expected revision. Annotation-bearing answers and all comments SHALL require a valid unique action ID under the existing FYI ID grammar. Comment SHALL require empty choice and at least a non-whitespace note or annotation; it SHALL return commented without resolving. Answers SHALL retain choice and required-note validation. COMMENT annotations SHALL require non-whitespace comment text at most 4096 UTF-8 bytes; DELETION SHALL allow an empty comment with the same maximum when supplied. At most 20 annotations of all types combined SHALL be accepted per item; quote text SHALL be capped at 512 UTF-8 bytes. Unknown/excluded or out-of-bounds ranges, mismatched hashes/context, duplicate annotation IDs or unsupported types/replacement fields SHALL be invalid. Overlapping and identical ranges with distinct IDs SHALL be valid; no source edit SHALL be applied. Oversized fields, duplicate action/item IDs, trailing JSON and invalid envelopes SHALL return 400 before mutation. The bounded decoder SHALL accommodate sixteen maximum-size annotated actions including JSON escaping. Receipt replay SHALL precede staleness/closed checks; payload mismatch SHALL be invalid. New annotations on closed decisions SHALL return invalid, never already_resolved as a feedback success. Unannotated ordinary answers retain existing behavior. All successful results (including commented) and their single summary SHALL follow the durable coordinator-board contract. Only newly resolved items SHALL emit board_changed events. Logs SHALL contain IDs/counts/outcomes, never annotations or quotes.
#### Scenario: Mixed annotated outcomes

- **WHEN** one annotated answer resolves, one decision comment succeeds and another conflicts
- **THEN** the batch returns resolved, commented and conflict, commits one existing summary for successful actions and leaves the comment-only decision open

#### Scenario: Invalid anchors and limits

- **WHEN** an action names an excluded heading range, repeats an annotation ID, exceeds 20 annotations or has an oversized multibyte comment
- **THEN** invalid ranges/IDs/types yield per-action invalid and envelope limit violations return 400 before mutation

#### Scenario: Payload collision

- **WHEN** a committed decision action ID is reused with changed annotations
- **THEN** invalid is returned without changing the original receipt or duplicating feedback

#### Scenario: Mixed outcomes

- **WHEN** a request answers one current item, one item the coordinator edited after load, and one already-resolved item
- **THEN** the response reports `resolved`, `conflict` (with the current item) and `already_resolved`, only the first item changes, and one summary message exists

#### Scenario: Nothing resolved

- **WHEN** every answer returns a non-`resolved` outcome
- **THEN** no item changes and no message is written

#### Scenario: Trailing garbage

- **WHEN** a valid body is followed by another JSON value
- **THEN** the response is 400 `invalid_request` and nothing changes

#### Scenario: Oversized round

- **WHEN** a request carries 17 answers or a note over 4 KiB
- **THEN** the response is 400 `invalid_request` and nothing changes

### Requirement: Authenticated aggregate decision launch

`POST /api/hera/board/decision-link` SHALL require a master or device token, reject other authenticated token classes with 403 and unauthenticated requests with 401, and return `{"url":"/decide#ticket=<opaque>"}`. The endpoint SHALL accept an empty body or one empty JSON object and reject malformed or trailing JSON with 400 before minting. Argus SHALL compute the allowed boards from the canonical rail-visibility rules and Takk SHALL issue the scoped, short-lived, single-use ticket. The URL SHALL be same-origin relative and returned with `Cache-Control: no-store`. The role-specific launch endpoint SHALL use the same ticket contract and add the requested board as preselection.

#### Scenario: Phone launch without the TUI

- **WHEN** a device-authenticated PWA requests an aggregate launch
- **THEN** it receives a URL whose fragment ticket is exchangeable for the scoped Takk browser session without any TUI action

#### Scenario: No eligible coordinators

- **WHEN** the eligible role set is empty
- **THEN** launch returns 409 `no_boards` and issues no ticket

#### Scenario: Scoped credential rejected

- **WHEN** an Argus plugin scope token tries to mint an aggregate ticket
- **THEN** it receives 403 and no ticket exists

### Requirement: Aggregate open board counts

`GET /api/hera/board/decision-counts` SHALL require master/device authentication and return kind counts `decisions`, `fyis`, `actions`, `todos` and `tasks`, plus `ready_actions`, `total` and `roles` with per-role counts for the same canonical rail visibility/order policy as navigation, including visible empty and nested coordinators. Counts SHALL include open items regardless of read state, exclude resolved and human-deferred items and leave read state and timestamps unchanged. The Tasks count SHALL include coordinator-deferred work. The Decide CTA `total` SHALL sum decisions, FYIs and ready actions. Totals and per-role counts SHALL come from one consistent read snapshot. The Takk browser cookie SHALL grant no access to this endpoint.

#### Scenario: Count both kinds

- **WHEN** eligible boards contain two unread decisions, a read FYI and a resolved FYI and a coordinator-deferred task
- **THEN** counts are decisions 2, FYIs 1, Tasks 1 and total 3 without mutating board state

### Requirement: Mixed decision page item reads

`GET /api/hera/roles/{role_id}/board/decide-items` SHALL require a master or device token and an eligible coordinator. It SHALL return role ID, orchestrator and coordinator names, per-kind counts and `items` from a consistent snapshot, with all open board kinds in board order and human-deferred items excluded by default. Each item SHALL include existing decision fields plus `kind`; FYIs SHALL have null structured data. Task rows SHALL carry the shared task object. The decision-navigation response SHALL include the per-role open `tasks` count, including coordinator-deferred stories. The endpoint SHALL NOT mark items read or change timestamps. Existing `/board/decisions` SHALL retain its decision-only filter and response shape.

#### Scenario: Mixed read

- **WHEN** an eligible board has a decision, an FYI, an open Task and a resolved item
- **THEN** decide-items returns the three open items with kind and counts while decisions returns only the open decision

#### Scenario: Wrong role

- **WHEN** a master/device client requests decide-items for a role hidden under canonical rail rules
- **THEN** it receives 403 and no board data

### Requirement: Retry-safe FYI actions endpoint

`POST /api/hera/roles/{role_id}/board/fyi-actions` SHALL require a master or device token and a currently rail-visible coordinator. The body SHALL be `{"actions":[{"action_id":"<opaque client ID>","item_id":N,"expected_updated_at":"<RFC3339>","action":"comment|dismiss|comment_and_dismiss|done|dropped|start","note":"…"}]}` with one to sixteen actions. Each action ID SHALL be 1–128 ASCII letters, digits, hyphens or underscores, unique within the request; item IDs SHALL also be unique within the request. Timestamps SHALL be nonzero, notes SHALL be at most 4 KiB UTF-8 and comment actions SHALL require non-whitespace notes; dismiss SHALL require an empty note. Invalid envelope, duplicate IDs/items, oversized notes or trailing JSON SHALL return 400 `invalid_request` before any mutation. An unsupported action or empty required comment SHALL yield a per-action invalid result. The whole body SHALL be consumed through EOF before mutation.

The response SHALL be `{"results":[{"action_id":"…","item_id":N,"outcome":"commented|started|resolved|already_resolved|conflict|not_found|invalid","item":{…}}],"unread_count":N}`; conflict SHALL include current item content. Missing items, items owned by another board, and decision items SHALL return not_found without leaking content; resident approvals SHALL be invalid. Current revision mismatch SHALL return conflict. Already-resolved FYIs SHALL return already_resolved for dismiss/comment_and_dismiss without storing a new comment or notice; comment-only SHALL return invalid because feedback was not delivered. Successful receipt replay SHALL precede these item-state checks and return the original result. Successful outcomes SHALL obey the coordinator-board durable FYI contract; other outcomes SHALL not mutate or block unrelated successful actions. All successful receipts, resolutions and at most one FYI summary SHALL commit atomically per request. After commit, each newly resolved or started item SHALL emit one `hera.board_changed` event; comment-only SHALL not pretend the item changed revision. Decision answers SHALL retain their existing endpoint, payload and summary semantics.

Actions SHALL additionally accept annotations using the same revision-bound range/type/ID validation, 20-per-item maximum, 4096 UTF-8 byte comment cap and 512-byte server-derived quote cap as decision responses. Comment/comment_and_dismiss SHALL require a non-whitespace note or at least one annotation; dismiss SHALL require both empty note and no annotations. Existing durable fingerprint/replay semantics SHALL include full annotations. New feedback-bearing actions targeting closed FYIs SHALL be invalid, including comment_and_dismiss with annotations; only replay may confirm earlier delivered feedback. Request decoding SHALL remain bounded while accommodating sixteen maximal annotated actions and JSON escaping. Decision answers now support annotation-bearing answers and comment actions as specified by Board answers endpoint.
The batch SHALL also accept `done` for actions and unstarted todos and `dropped` or `start` for unstarted todos, without choice or annotations. A successful start SHALL return `started` with the item and its `started_at`, keep it open, and write the coordinator notice in the same transaction as the receipt. New start requests cannot mutate a started or resolved todo. All these operations use the same revision and receipt rules.

#### Scenario: FYI annotation without general note

- **WHEN** a valid Comment action has annotations and empty note
- **THEN** commented is returned with full annotations durably stored and no item resolution

#### Scenario: Dismiss cannot swallow annotations

- **WHEN** dismiss carries an annotation
- **THEN** invalid is returned without dropping or delivering that feedback

#### Scenario: Mixed action batch

- **WHEN** one FYI receives a comment, another is dismissed and a third conflicts
- **THEN** results are commented, resolved and conflict, with one comment notice, no dismissal notice and no change to the conflicted item

#### Scenario: Replay after restart

- **WHEN** an authenticated native client retries an identical committed action ID after daemon restart
- **THEN** it receives the stored outcome and no duplicate comment, resolution event or notice

#### Scenario: ID reused with changed payload

- **WHEN** a committed action ID is reused with a different item, revision, action or note
- **THEN** that action is invalid and the original receipt/comment remains unchanged

#### Scenario: Closed FYI

- **WHEN** an FYI is resolved elsewhere before a new comment-only action arrives
- **THEN** the result is invalid and no comment/notice is recorded

#### Scenario: Invalid envelope

- **WHEN** a request contains seventeen actions, duplicate item IDs, an oversized note or trailing JSON
- **THEN** it returns 400 before any receipt, item change or notice is committed

#### Scenario: Start leaves the todo in the open snapshot

- **WHEN** an authenticated native client successfully submits a todo start
- **THEN** the response contains a started receipt and Decide items still lists the todo with its start timestamp

### Requirement: Scoped decision navigation metadata

GET /api/hera/board/decision-navigation SHALL require a master or device token and return `{roles:[{role_id,parent_role_id,orchestrator,coordinator,decisions,fyis}]}` from a consistent snapshot. Rows SHALL be exactly the canonical Hera rail-visible coordinator projection in depth-first rail order, excluding hidden/archived/nuked branches and workers, including nested sub-coordinators and empty or unbound visible coordinators. parent_role_id SHALL reference the canonical visible coordinator parent or null. Counts SHALL include open items regardless of read state; reads SHALL not mutate item state. The endpoint SHALL share visibility/order policy with the TUI rather than inventing a name/ID sort. It SHALL expose no task/session bodies or broad roster details. Kanban section headings and collapse controls are omitted while their ordering is preserved.

#### Scenario: Canonical tree and counts

- **WHEN** the rail includes a parent, its sub-coordinator, an empty coordinator, plain workers and hidden/archived branches
- **THEN** metadata contains only the visible coordinator rows in rail order with canonical parent IDs and accurate kind counts, including the empty row

#### Scenario: Takk cookie grants no Argus access

- **WHEN** a browser presents only a Takk review cookie to decision navigation or the general Hera roster
- **THEN** both requests are denied without board or roster data

### Requirement: Full board response receipt recovery

The existing master/device-only GET /api/hera/roles/{role_id}/board/fyi-actions/{action_id} receipt read path SHALL be extended to return full durable decision response receipts as well as FYI receipts, with explicit item kind/action and full annotations. IDs SHALL be unique across response kinds within the owning role. Unknown/wrong-role receipts SHALL return 404; scope tokens SHALL remain forbidden (403), and a Takk browser cookie SHALL grant no Argus API access. Coordinator recovery through the authenticated API proxy SHALL be documented with the role/action pointer emitted in summaries. No new transport SHALL be introduced.

#### Scenario: Full feedback recovery

- **WHEN** an authorized coordinator proxy requests a receipt named by a truncated annotation summary
- **THEN** the existing receipt path returns the original kind/action, types, offsets/context, stored quoted previews and full comments

#### Scenario: Receipt auth boundary

- **WHEN** an Argus plugin scope token requests stored annotation receipt history
- **THEN** 403 is returned even when that role is visible

### Requirement: Board task read fields and scope

Role board reads and scoped Decide item reads SHALL include `kind: "task"` and a `task` object for Tasks. The object SHALL include `state`, `effective_state`, `state_detail` when they differ, optional `blocker` with kind and detail, optional `work_link` with kind and ID, optional authored `pr_url`, `allow_no_ci` and `evidence` with link availability, role/node statuses and tracked PR URL, source, state, draft flag, head SHA, CI classification, observation timestamp, freshness and `no_ci_override_active` where applicable. Other kinds SHALL omit `task`. Role-scoped history SHALL honor `include_resolved=true` under existing credentials. Native Decide item reads SHALL require a master or device token and a currently visible coordinator. On `GET /api/hera/roles/{role_id}/board/decide-items`, `include_finished_tasks=true` SHALL include the authorized role's resolved Tasks with their outcomes and notes. Default reads SHALL exclude them. Opting in SHALL leave open counts unchanged and SHALL NOT include historical rows from other kinds. Human board mutation routes SHALL reject Task targets under all credential classes.

#### Scenario: Task state and evidence are read-only

- **WHEN** a master/device client reads Decide items for a rail-visible coordinator with an open Task
- **THEN** it receives the Task's state and evidence, and human board mutation routes reject that Task

#### Scenario: Opt in to finished tasks

- **WHEN** a master/device client requests `include_finished_tasks=true` for a visible coordinator with open and resolved items of several kinds
- **THEN** the result includes the ordinary open rows and only resolved Tasks, with outcome and note, and leaves open counts unchanged
- **AND** a request with the same flag for a hidden coordinator returns 403

#### Scenario: Evidence refresh preserves the authored revision

- **WHEN** a linked PR check status changes
- **THEN** the role board and Decide reads expose new evidence with the same authored revision and the change event retains the same attention unread count

## REMOVED Requirements

### Requirement: Decision session exchange and auth class

**Reason**: Takk owns Decide browser session credentials.

**Migration**: Exchange the ticket through Takk's proxied `/api/v1/human-sessions` and use the scoped Takk cookie for its browser API.

### Requirement: Scoped Decide change notifications

**Reason**: Takk owns the Decide event stream.

**Migration**: Subscribe to Takk's proxied `/api/v1/events` using the scoped Takk browser session.
