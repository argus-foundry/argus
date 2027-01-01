## Context

`Notifier.processOne` writes Ctrl+U, the text, waits for 100ms of quiet output, then writes Enter. It can read only Claude's input box (`InputDraft` looks for Claude's prompt glyph). For Codex it falls back to "any output after Enter means submitted", and a newline inserted into the box is output.

## Goals / Non-Goals

**Goals:** Codex messages submit without a person pressing Enter; a swallowed Enter is noticed and retried.

**Non-Goals:**

- Delivering while Codex is mid-turn. The notifier still waits for idle and gives up after five minutes, so a message to a long-busy Codex session stays unread in the inbox with no prompt (seen with 80144). Named follow-up.
- Preserving a person's half-typed Codex draft. Focus and idle gates stay as they are.
- The worker-bounce instruction (`heraDoBounceWorker`), which is typed with no Enter for any backend. Named follow-up.

## Decisions

1. **Bracketed paste, declared per backend.** A new `agent.Family` field marks families whose deliveries are wrapped in `ESC[200~` / `ESC[201~`; only Codex sets it. Escape bytes in the message are removed first so text cannot end the paste early. Alternative: a longer fixed wait before Enter. Rejected: raw typing failed even with a 300ms gap on this loaded machine, and the repo already forbids fixed delays here.
2. **Check the box after Enter.** A separate renderer method finds the last `›` prompt at or above the cursor and returns the text from there to the cursor. Submitted messages also show `›` in history, so only the prompt nearest the cursor counts. `InputDraft` is not extended, because the re-render and account-move paths share it and would change behaviour.
3. **Only trust the check when it saw the message first.** If the text was visible in the box before Enter, success means it is gone. If it was never seen (for example Codex collapsed a long paste to a placeholder), today's output check remains.
4. **Enter alone when the text is already there.** Codex's Ctrl+U clears one line, not the whole box, so retyping could glue two copies together.

## Risks / Trade-offs

- [Codex changes its prompt glyph] → falls back to today's check; bracketed paste still does the main work.
- [A slow redraw causes a second Enter after a successful submit] → Enter on an empty Codex box does nothing.
- [`backends.go` is on the supervisor's watched file list] → behaviour there is unchanged, so only the digest is re-recorded and no supervisor restart is asked for.

## Migration Plan

Deploy and restart the daemon. Roll back by reverting.
