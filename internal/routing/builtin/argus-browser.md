---
tags: [argus]
audience: [shared]
---

## Managed browser work in Argus

If `ARGUS_BROWSER_POLICY_FILE` is unset, this managed browser integration is unavailable; do not assume the environment alone changes arbitrary Playwright scripts.

- Use the `argus_browser` MCP server for owned browser automation. It uses pinned bundled Chromium in headless mode with an isolated context. Do not substitute installed Google Chrome or an unmanaged Playwright launcher after a failure.
- A browser job can span several tool calls. Call `browser_job_finish` (or `browser_close`) when the browser work ends, including failure and cancellation paths. The next job starts with a fresh context.
- Use `browser_job_start` with `headed: true` only when the user explicitly requests visible interaction or debugging. Never retry a headless failure in headed mode automatically.
- Owned browsers close after five minutes without a browser operation by default. Active operations pause expiry; terminal output and task review status do not. For a longer manual inspection, request a finite `browser_job_renew` or use the configured timeout. Do not promise indefinite preservation of page state.
- For direct scripts, use `argus browser run <script.mjs>`; the script default-exports an async function receiving `{context, browser, signal}`. The runner closes its owned resources in a finally path. `--headed` requires the same explicit user request.
- If working on raw Playwright scripts outside the runner, use bundled Chromium, explicit headless mode, an isolated context and `try/finally` closure. Disable Chromium's nested sandbox only when Argus's outer sandbox is actually active. Those scripts do not gain managed idle cleanup merely by inheriting environment variables.
- Preserve personal Chrome, Claude-in-Chrome and explicit extension/CDP attachments. Never close their browser or pre-existing tabs, and never treat an attachment as an owned process. Existing attached MCP integrations remain separate from `argus_browser`.
- If the managed runtime or pinned bundle is unavailable, report its installation diagnostic. Installing the host runtime or changing other repositories' MCP settings is a separate action, not an automatic fallback.
