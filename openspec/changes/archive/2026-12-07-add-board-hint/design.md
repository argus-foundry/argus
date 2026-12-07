## Context

Observed in real transcripts under `~/.claude*/projects` and a live probe on Claude Code 2.1.337:

- A bridge-delivered doorbell is a `user` row with `origin.kind:"plugin"`, `promptSource:"system"`, text framed "The argus-bridge plugin sent a message:". Takk's rules already treat it as automated.
- A PTY-typed notice (`[argus] …`, `[hera from …`) is `origin.kind:"human"`, `promptSource:"typed"` or `"queued"`, or a `queued_command` attachment with `origin.kind:"human"`. The `prompt.submit` hook sees `origin.kind:"composer"`.
- The engine skips a mod's own hooks on a prompt that mod submits (`prompt.submit skipped: re-entry`), and `$.prompt.submit` takes no `context`.
- A second mod's hook does see that submission, and its context is recorded as a `hook_additional_context` attachment.

## Decisions

- **A separate mod, not a hook in argus-bridge.** Bridge delivery is the main doorbell path and argus-bridge cannot hook its own submissions. Both mods are materialized under the same content-hash directory.
- **Port `hint.ts`, do not import it.** The module has no Node and cannot depend on the Takk plugin that Argus disables. Local differences are marked `ARGUS:` so the next Takk change can be re-applied.
- **Classify Argus text by its markers:** a leading `[argus]` or `[hera from `, an `[argus-delivery:…]` marker on a line of its own (prose that only mentions the marker stays the person's), or the notifier's abandoned-draft annotation.
- **Do not use `next.origin.isByPerson`.** It was absent for a composer prompt in the probe; `e.origin.kind` plus the notice markers decide.
- **Thresholds travel as `ARGUS_BOARD_HINT=<turns>:<away_minutes>`** set at spawn, so Go parses the TOML. A change applies to new sessions.
- **Log through the daemon.** A sandboxed session cannot write `~/.argus` logs. The post runs off the hook on a timer and failures are ignored.

## Risks / Trade-offs

- Not verified under the managed `cc-plugin-sec-default` plugin; the live check ran on the personal account.

- The transcript format is not a published contract: unknown rows are ignored and any failure means no hint.
- An organization-managed plugin that skips `prompt.submit` hooks would silence the hint; the session behaves as before.
