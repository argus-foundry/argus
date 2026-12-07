## Context

Observed in this machine's session files:

- Coordinators use `task_send_input` to nudge workers; those turns read as the person.
- The voice assistant calls the same tool as a raw JSON-RPC POST and relays the person's own words.
- A Codex rollout records each typed message (`item_completed` / `UserMessage`), reply, MCP call (`McpToolCall`) and turn start and end, which is everything the hint rules need.

## Decisions

- **One marker, applied at the source** (`lastexchange.MarkSystemTurn`), not a longer string list in `hint.ts`. Slash and `!` commands are left alone, and text already starting `[argus]` or `[hera from ` is unchanged. The graduation orientation was already marked; add-board-hint listed it by mistake.
- **Not at `WriteInput`.** System origin also covers Ctrl+U, Enter, restored drafts and terminal query replies, which must never be rewritten.
- **Agent callers are tagged by their MCP URL.** `?agent=<task id>` is a classification hint, not authentication: forging it only marks your own text as automated. The default for an untagged caller stays the person, so voice and other local callers are unaffected.
- **Mark launch prompts nobody typed:** MCP `task_create` / `task_start` from a tagged agent, `hera_spawn_worker`, plan-DAG materialization, scheduled fires, and the handoff seed. Unmarked, the launch counts as the person: the away streak starts one turn late and a recycle seed quotes the spawn prompt as the user's last message. Names are derived before marking. Launches from the TUI, web, macOS and untagged callers are the person's.
- **Keep the Claude mod; do not move all backends to a daemon rule.** The daemon never sees the turns Claude Code starts itself (background task notifications, scheduled triggers, peer messages), and a mod attaches context without rewriting the prompt. The Go rules in `internal/boardhint` are a second copy of `hint.ts`; both are table-tested.
- **Read the rollout, not daemon counters.** Counting deliveries and `LastUserInput` would not see the agent's question, would reset on a daemon bounce, and `LastUserInput` also advances on scrolling and control keys.
- **Append, never prepend**, on the same line, so the `[argus]` / `[hera from ` prefix stays first. Control characters are removed from the quoted question before it is typed.
- **No hint while a turn is running**, matching the mod's rule for mid-turn deliveries.
- **Family registry:** `Family.HintHistory` (Codex only) and `Family.MCPAgentTag`.

## Risks / Trade-offs

- The rollout format is not a published contract: unknown rows are ignored and any read error means no hint.
- The Codex hint is visible in the composer and transcript as part of the delivered line.
- Sessions started before the upgrade keep an untagged MCP URL until restarted.
