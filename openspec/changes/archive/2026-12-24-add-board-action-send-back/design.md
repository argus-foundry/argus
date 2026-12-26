## Decisions

- **Sent back is `Item.SentBack != nil`.** Takk clears it when the item leaves the state, so Argus does not track the state name.
- **Quiet, not hidden.** Sent-back items join the quiet band (no unread, no badge level, no blocking priority) but stay in open lists.
- **Withdraw is outcome `dropped`.** It maps to Takk `dismiss`, which Takk allows only from `returned`. `dropped` is already the todo and task word for "not done", so agents get no new vocabulary. An explicit `done` stays allowed, since Takk permits it when the agent finished the step itself.
- **Counts.** Takk reports `returned` outside Open, Deferred and Ready. Per-kind badges stay open-only; every emptiness, archive and verification check adds Returned.
- **Images.** The notice keeps the existing reply-attachment references, so `hera_inbox` delivers them as it does for comments.

## Upgrade and rollback

Takk's migration moves open v1 actions to v2 and advances `user_version`, so the previous binary refuses the store. Neither Argus nor Takk takes a backup on startup. The deploy script's `backup` step does, so its rollback restores the board store when the live `user_version` is higher than the backup's, after setting the upgraded store aside.
