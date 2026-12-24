## Why

A blocking action means an agent is stuck, but Argus only says so while the item is unread, and the web "Decide" badge never does. Once a blocker has been read without being dealt with, nothing outside that board shows it.

## What Changes

- One rule, matching Takk's Decide page: a blocker is an open item whose `blocking` field is true that is not deferred, not sent back, not resolved and not of a quiet kind. Read state does not matter.
- `GET /api/hera` carries `board_blockers` per coordinator; `GET /api/hera/board/decision-counts` carries `blocking` per board and in total; board item reads carry `blocker` per item.
- Web app: the Decide button and each blocked team in Projects carry a warning mark with the number.
- Workspace rail and Inbox, TUI rail and the macOS sidebar carry the same mark.

Nothing is shown when there are no blockers. Unread counts, "Decide N" totals, needs-input signals and list order are unchanged. No sound, notification or animation.

## Non-Goals

- A Done or Send back that is queued but not yet submitted on the Decide page lives only in that browser page; Argus clients keep counting the item until it is submitted.
- Collapsed parent teams and kanban sections do not roll blockers up, matching unread attention.
- The macOS Decide sheet and the terminal strip do not gain a blocker count.
- A hidden team's row still shows its mark under the archive, while the Decide button and page leave hidden teams out.
- The Decide button's blocker number comes from the daemon's attention cache, so it can trail its total by one notification tick after a response submitted on the Decide page.
- The Tasks-tab resident marker does not show read blockers.

## Impact

`ui.coordinator_board = false` hides the roster and rail marks, as it hides mailbox markers. The Decide button mark is not affected. Takk is unchanged.
