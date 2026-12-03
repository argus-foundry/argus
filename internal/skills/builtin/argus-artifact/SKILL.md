---
name: argus-artifact
description: >-
  Creates self-contained HTML for the current Argus task when asked to write an Argus artifact,
  and handles requests to open or reveal registered artifacts or explicitly publish or update them on Claude.ai.
---

# Argus artifacts

For each Argus MCP call, pass the non-empty ARGUS_TASK_ID as **id** when available. Otherwise pass the absolute working directory inside the current task worktree as **cwd**, even if the HTML file lives in a temp directory.

If the requested Argus MCP tool is missing, explain that the operation requires Argus MCP. For a write or publish request, keep the completed local HTML and report its path. Report registration, opening, or publication only after the corresponding tool succeeds.

## Write and save to the current task

1. Create a self-contained .html file in the worktree or a temp directory. Inline styles, scripts, images, and other assets so the page renders with network access disabled.
2. Call **artifact_register** with the absolute **path**, a descriptive **title**, and the task identity. Choose a distinct filename unless the user wants to replace a registered copy with the same filename. HTML registration allows up to 25 MiB.
3. Report the registered filename and where to view it in Argus Web under the task's **Artifacts** tab or in the Argus TUI task's **Artifacts** browser. If registration fails, report the error and give the local file path.

## Open or reveal a registered artifact

Call **artifact_open** with the exact registered **filename** and the task identity. For a Finder reveal, also pass **reveal: true**. This acts on the Mac running Argus. If the filename is unclear, ask which registered artifact to use. Report any tool error.

## Publish or update on Claude.ai

1. Use this workflow only when the user explicitly requests Claude.ai publication or an update. Prepare the self-contained HTML as above, within the 16 MiB publish limit. Keep the source file through any retry.
2. Read ARGUS_ARTIFACT_ACCOUNT and use its value as **account**. If it is unset or empty, explain that the session has no configured artifact home account for MCP publishing and give the local file path. For an update, ask for the existing artifact link if it is missing.
3. Call **artifact_publish** with the absolute **path**, **title**, **account**, and task identity. For an update, pass the link in **update**. On **published**, report the returned **url**. On a tool error, report it and give the local file path.
4. On **unavailable**, report the saved **artifact** filename and **artifact_path** if returned. Ask the user how to proceed, using the session's question tool if available. Offer the applicable choices:
   - Publish through a returned **available_accounts** entry. Retry **artifact_publish** for the selected account using the original HTML source path and the same update link, if any. An empty list means this option is unavailable.
   - Open the saved copy in the browser or reveal it in Finder. Call **artifact_open** with the returned **artifact** filename and task identity, adding **reveal: true** for Finder. Offer these choices only when the saved filename and the tool are available.
   - Park the page. Give the saved **artifact_path** if returned, otherwise give the source path. Provide the command below with the real path and original account, quoting each argument as needed. Include the original update link for an update.

```text
argus artifact publish <path> --account <account> [--update <link>]
```

Wait for the user's choice before taking any fallback action. Use the Argus MCP publisher for publication and switch accounts only when the user chooses one of the returned accounts.
