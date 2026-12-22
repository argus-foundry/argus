# argus-fold (throwaway prototype)

A Claude Code mod that draws each run of Argus worker noise in a coordinator's
conversation as one line, `▸ Argus managed N things`. Display only: stored
messages, model input and delivery are untouched. Not wired into Argus.

## Try it

```bash
./try.sh               # list the noisiest recent sessions
./try.sh <session-id>  # open a forked copy; the original is never written
```

The copy has no tools, MCP servers or settings, so it cannot act as the real
coordinator. If Claude Code asks how to resume, choose the full session.

- Click a summary line to expand that run, click again to collapse.
- `/argus-fold` expands or collapses everything.
- `ctrl+o` shows the full transcript.
- `/exit` to leave.

## Known limits (Claude Code 2.1.355)

- **Plugin-delivered messages leave a header.** `› Prompt from the argus-bridge
  plugin` and a blank line stay for every bridge delivery; no hook can reach
  them. Typed deliveries (`[bridge] delivery = false`) leave nothing.
- A worker reply is visible while it streams, then folds.
- The spinner stays.
- The fullscreen sticky header can quote a folded message.
- Folded replies include anything the coordinator said to you in a worker turn.
  Only AskUserQuestion and plan approval stay visible.
- Replies have no full-view flag, so ctrl+o relies on the other rows in the run.
- Resume replays the newest 32 MB of the transcript; older rows stay unfolded.
- Built and tested in fullscreen. Outside it, rows already in scrollback cannot
  redraw and there is no clicking.

## Layout

- `hooks/fold.ts`: pure classifier, shared by live rows and transcript replay.
- `hooks/register.tsx`: hooks and drawing.
- `captures/`: collapsed and expanded states, invented content.

Check with `claude plugin validate .` and `claude plugin test .`.

## ctrl+] (not built)

A mod cannot claim an arbitrary chord while the composer has focus. Argus owns
the terminal, so its TUI could take ctrl+] and signal the mod over the bridge,
which would flip the same `open` state `/argus-fold` does. ctrl+] is unbound in
`internal/tui/keymap` (the parser rejects it, so it needs adding), and today
`keyenc` forwards it to the agent as byte 0x1d.
