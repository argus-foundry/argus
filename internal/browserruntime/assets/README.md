# Managed browser runtime

Argus embeds these source assets and materializes them into a versioned cache.
`argus browser install` explicitly installs the locked dependencies and matching
browser bundles. Launching a job never downloads packages or browsers.

The shipping dependency tuple is deliberately the exact tuple published by
Microsoft's installed MCP release, rather than an independently selected
Playwright version:

- `@playwright/mcp` **0.0.86** (Apache-2.0), npm integrity
  `sha512-4SL9OSINmik3+EObCYJIxH8BkhcqqGU6CM8XIgztW015iBVR9WR6Q0xF180Ery+xuEVyyK5r6nC2bOg3zjgCoA==`.
- `playwright` and `playwright-core` **1.66.0-alpha-2026-11-18** (Apache-2.0).
- Chromium **159.0.8154.6**, Playwright revision **1255**, full browser and
  headless shell. Package integrity values are recorded in `package-lock.json`.
- MCP SDK **1.32.2** (MIT). Its public in-memory transport connects the outer
  managed server to the public Playwright `createConnection` API.

Aaron approved Microsoft's Playwright source for this task on December 3, 2026.
The alpha Playwright version is intentional because it is MCP 0.0.86's exact
dependency; updating it independently would break the verified tuple.
The SDK and Vitest pins were updated to 1.32.2 and 4.1.12 during integration to
resolve the dependency audit findings; neither change alters the browser tuple.

## Runtime contract

Go invokes `node cli.mjs mcp` or `node cli.mjs run [--headed] <absolute-script>`.
`ARGUS_BROWSER_POLICY_FILE` names the generation-scoped policy. Go also sets
`ARGUS_BROWSER_HELPER` to the current Argus executable. The identity helper uses
supported operating-system APIs; the runtime never calls `ps`, accesses private
Playwright fields, or opens a new network listener.

The helper's `browser inspect-owned --job-id <id> [--headed] --check-empty`
rejects pre-existing roots. The same command without `--check-empty` verifies
the new root and returns its identity. `--close` performs identity-checked
fallback cleanup only for that recorded job. The runtime never treats attached
browsers as owned: attachment options are not accepted here, and attached MCP
integrations remain separate in launch configuration.

Upstream snapshot artifacts use the private generation's `artifacts` directory,
never the agent's project working directory. Session recording is disabled.

Direct scripts default-export `async ({context, browser, signal}) => { ... }`.
Use the supplied context; the runner closes it in a `finally` path. Managed MCP
jobs expose `browser_job_start`, `browser_job_finish`, and `browser_job_renew`;
`browser_close` also closes the owned job. Headed mode requires an explicit
per-job request and retains the finite idle timer.

## Verification

Run `npm ci --ignore-scripts` followed by `npm test` for isolated tests. Tests do
not launch a browser by default. Set `ARGUS_BROWSER_SMOKE_CACHE` to a disposable
matching browser cache and `ARGUS_BROWSER_HELPER` to a newly built Argus binary
to enable real owned-browser smoke tests, including one brief headed blank
window that closes automatically. No personal profiles or attached browsers are
used. The idle smoke injects a short timer into the library harness; production
policy validation and its sixty-second minimum remain unchanged.

Cancellation tracks the underlying operation until its handler unwinds. Do not
pass the outer cancellation signal into the inner SDK client: that promise can
reject before browser work stops. An idle expiry and resumed work share the
same lifecycle gate; adding timers outside it reintroduces a close/resume race.

Opening has a 45-second lifecycle deadline; the pinned launch itself has a
30-second deadline and context creation a 10-second deadline. Cancellation
releases the caller promptly while retaining cleanup for a late owner and
blocking another launch until that cleanup settles. Terminal shutdown waits at
most 60 seconds for this cleanup (including verified fallback), then reports
failure instead of waiting forever. The usual forced-exit timer starts only
after that wait. Failed context initialization uses the same verified cleanup
path as a completed job and retains its record if cleanup fails.
