## Why

Takk v0.10.0 lets the human manage board kinds on Takk's Settings page: guidance text per kind, an on/off switch per kind, and custom kinds. Takk gives plain MCP clients those kinds in its MCP instructions, but agents inside Argus never talk to Takk's MCP server. They use the `hera_board_*` tools, which only knew `decision`, `fyi`, `action`, `todo` and `task`. The human's custom kinds and guidance never reached them. Takk v0.9.0 also removed Decide's built-in task grouping, so the Tasks tab disappears unless Argus opts in.

## What Changes

- Bump the embedded Takk module from v0.8.1 to v0.10.0.
- Set `embed.Options.TaskBoards` to Argus's task kind and task-board key prefix so Decide keeps its Tasks tab and group.
- Put the Argus task kind in the embedded board's default kind list so boards follow kinds the human adds in Takk Settings instead of freezing an explicit list.
- Log a clear error, and leave the board unavailable rather than looping, when Takk refuses to publish Argus's task kind because the key was created in Takk Settings.
- Add the MCP tool `hera_board_kinds`: the enabled kinds for the caller's board, read live from Takk, with key, label, guidance and authored fields.
- Let `hera_board_post`, `hera_board_update` and `hera_board_list` use any kind Takk has on, including custom `namespace/name` kinds. Takk's rejection of an unknown, turned-off or deleted kind reaches the agent verbatim.
- Add a generated "Board kinds" section (enabled kinds with their guidance) to hera coordinator and worker orientation prefixes, read from Takk at spawn. It is omitted silently when the board is disabled or unavailable.
- Update the hera skill and docs.

## Capabilities

### Modified Capabilities

- `board-service`: pinned version, task grouping option, kind publishing conflict handling, default kind list.
- `coordinator-board`: `hera_board_kinds`, custom kinds, verbatim kind rejections, orientation section.

## Impact

Agent-facing (MCP) only. No REST endpoint changes, so the TUI, web app and macOS app need no change. Boards created before this change keep the explicit kind list Argus wrote earlier and do not see kinds the human adds later; Takk has no API to reset a board to the default list (named follow-up, see design).
