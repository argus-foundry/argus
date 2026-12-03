## ADDED Requirements

### Requirement: Hosted data through the Argus Decide session

The Argus daemon SHALL translate Decide requests to the board service while retaining same-origin browser requests, current Argus visibility checks, existing response shapes and payload-free invalidations. Service outages SHALL preserve frozen requests and recoverable drafts.

#### Scenario: Board visibility changes during a hosted outage

- **WHEN** the selected board becomes hidden in Argus while the hosted service is unreachable
- **THEN** the Argus session can no longer use or regain access to that board through Decide, and recoverable text follows the existing draft retention behavior

## MODIFIED Requirements

### Requirement: One summary message to the coordinator

When an answer-route submission resolves at least one decision or accepts at least one new decision comment, the service SHALL atomically write one durable notice with the accepted responses. The service SHALL record the durable notice in the same transaction as the accepted board mutation. Argus SHALL deduplicate by service notice ID and atomically record the corresponding self-addressed Hera message and its receipt before acknowledging handoff. The display attribution SHALL use the configured human label (default `Aaron (board)`). It SHALL list resolved decisions in ID order with ID, subject, chosen option label (marking recommendation or Something else), note or none, and that board owner's remaining open IDs of both kinds. It SHALL state each answer is already resolved and each comment-only decision remains open. A submission accepting neither resolutions nor new comments SHALL write no message and SHALL NOT also write the human-dismissal dropped notice. Full answer notes up to 4 KiB SHALL remain on each item; summaries SHALL fit 64 KiB by evenly budgeting notes and ending shortened notes with `… [truncated — full note on board item #N; hera_board_list include_resolved=true]`. Notes within budget SHALL remain untouched. FYI batches SHALL follow the separate durable FYI comment contract, producing at most one FYI summary per board owner and no message for dismiss-only batches. No summary SHALL include another owner's board. All notices SHALL remain pending durably when no eligible live binding exists and deliver once one exists.

#### Scenario: One message for an answer round

- **WHEN** one coordinator's submission resolves four decisions
- **THEN** exactly one answer summary lists those answers and its remaining open decision and FYI IDs

#### Scenario: Atomic with resolution

- **WHEN** the process exits after commit but before delivery
- **THEN** resolutions and the pending service notice both exist, and Argus resumes handoff and delivery without creating a duplicate message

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
