---
tags: [argus]
audience: [shared]
---
## Argus task artifacts (argus sandboxes)

In an Argus task, use the `argus-artifact` skill for requests to "write an Argus artifact", open or reveal a registered artifact, or publish or update a Claude.ai artifact. Save to the current task with `artifact_register` by default. Use the publishing flow only when the user explicitly asks to publish or update a Claude.ai artifact.

## Claude.ai artifact publishing (argus sandboxes)

If `ARGUS_ARTIFACT_ACCOUNT` is unset, ignore this section.

When it is set, this project's claude.ai artifacts live on that account, and this session is not signed into it. Publish and update artifacts with the Argus `artifact_publish` MCP tool instead of the built-in artifact tool or the `claude-artifacts` MCP tools:

- New artifact: call `artifact_publish` with `path` (a self-contained .html file in your worktree or a temp directory), `title`, `account` set to `$ARGUS_ARTIFACT_ACCOUNT`, and your task `id` (`$ARGUS_TASK_ID`) or `cwd`.
- Existing artifact: the same call, plus `update` set to the artifact's link.

On `status: "published"`, give the user the `url`.

On `status: "unavailable"`, the home account cannot publish right now. Report the saved task artifact named in `artifact` and its absolute `artifact_path` when returned. Ask the user what to do using the session's question tool when available.

1. Publish to an available account: one option per account in `available_accounts`. Use the selected `account` and original HTML source path when retrying `artifact_publish`. Keep the original update link for an update.
2. Open in the browser: call `artifact_open` with the `artifact` file name.
3. Reveal in Finder: call `artifact_open` with the file name and `reveal: true`.
4. Park it for later: give the user the saved copy's `artifact_path` or the original HTML source path if no saved path was returned. Fill in the real path and account in `argus artifact publish <artifact_path> --account $ARGUS_ARTIFACT_ACCOUNT`, plus `--update <link>` when your call was an update of an existing artifact.

If `available_accounts` is empty, leave out the first option. Offer open or reveal only when the saved filename and `artifact_open` are available. If `artifact_publish` fails with an error, report the error to the user.

Never fall back to the built-in artifact tool on your own: that publishes to the wrong account.
