# Testing Rules — Argus

Stdlib-only testing (no testify, no ginkgo). All assertions go through `internal/testutil`.

> **Read this before writing any new test.** The patterns here are non-negotiable; deviations should have a comment justifying them.

## Coverage Targets

- **Project floor: 88%** of statements today, ratcheting toward **95%** (per the filtered profile — see "Coverage Exclusions" below). The floor is enforced in CI; PRs that drop the filtered total below the floor are rejected.
- **Per-package aspiration: 95%**, except UI smoke-only paths which may sit at 90%. Any package below 95% is a candidate for follow-up coverage work.
- **Ratcheting policy**: when the rolling number rises ≥ 2 percentage points above the floor, raise the floor by the same amount in `Makefile` (`test-cover-gate`) and `.github/workflows/ci.yml` (`Coverage Gate` step). Document the bump in the PR description.

## Coverage Exclusions

Go has no native ignore comment. Argus excludes files via a **post-hoc filter** (`scripts/cover-filter`) that strips paths matching `coverage-ignore.txt` patterns from `coverage.out` before reporting. The list is intentionally short — every entry needs a written justification.

Currently excluded:
- `cmd/argus/main.go`, `cmd/argus/kb.go` — CLI entry / interactive subcommands. Tested via end-to-end `go build -cover` runs (out of scope here).
- `cmd/argus-test-server/` — Test harness for Playwright; covered by web-tests/.
- `internal/launchagent/` — macOS launchd plist generation; tested by Playwright/E2E only.
- `*/sysproc_unix.go`, `*/attach.go` — `syscall.SysProcAttr` / raw-mode ioctl glue. CLAUDE.md exempts "real terminal functions (raw mode, ioctl)".
- `internal/agent/sandbox.go:89` (`runSandboxExec`) — exec-only wrapper, requires real `sandbox-exec`.

**Add to the exclusion list ONLY when**: (1) the code is platform glue with no logic to test, OR (2) it's a CLI entry point covered by integration tests, OR (3) testing requires a privileged/external resource. Add a one-line comment above the entry explaining which.

## Test File Naming

Follow Go's stdlib convention: **one test file per source file**, named `<source>_test.go`. Example: tests for `runner.go` go in `runner_test.go`.

When tests for a single source grow large, split by aspect with a meaningful suffix: `<source>_<aspect>_test.go`. Examples that match the codebase:

- `runner_test.go` — primary tests for `runner.go`.
- `runner_extra_test.go` — additional branch-coverage tests (error paths, edge inputs) the primary file doesn't fit.
- `app_keyhandlers_test.go` — focused tests for keypress handling code in `app.go`.
- `branches_test.go` — package-level tests for cross-cutting branches that don't have a single dominant source file.

**Forbidden patterns** (rejected in code review):

- Numbered suffixes: `coverage_test.go`, `coverage2_test.go`, `tests3_test.go`. Numbers carry no information.
- Generic vague prefixes: `more_test.go`, `extra_test.go` (with no source noun). The reader must guess what's tested.
- `coverage_*_test.go` — coverage is universal; every test file contributes to it. Naming on that axis is meaningless.
- Filler words: `_misc_test.go`, `_other_test.go` (unless the source file itself is `*_other.go` — see `launchagent_other.go`).

**Test files for `package main` binaries** in `cmd/`: same convention. `cmd/argus/main.go` → `cmd/argus/main_test.go`.

**Black-box test files** (using `package foo_test` not `package foo`): use the same naming; the package suffix in the file is the only signal needed.

When in doubt, ask: "If a future reader greps for failing tests in this package, will they find them by source filename?" The answer must be yes.

## Test Idioms

### Table-driven + `t.Run`

Every test that varies inputs uses subtests. Required for `-run TestFoo/bar` filtering and clean failure localization.

```go
for _, tc := range []struct {
    name, in, want string
}{
    {"empty", "", ""},
    {"trim", "  x  ", "x"},
} {
    t.Run(tc.name, func(t *testing.T) {
        testutil.Equal(t, Trim(tc.in), tc.want)
    })
}
```

Loop variable capture is fixed in Go 1.22+. Do **not** write `tc := tc` shadowing in new code.

### Assertions

Always use `internal/testutil` — never raw `if got != want`:

```go
testutil.Equal(t, got, want)        // comparable
testutil.DeepEqual(t, got, want)    // structs/slices via go-cmp
testutil.NoError(t, err)            // err == nil
testutil.ErrorIs(t, err, target)    // errors.Is
testutil.Nil(t, val)                // handles nil-interface trap
testutil.Contains(t, s, substr)
```

### Helpers

Mark every helper with `t.Helper()`. Helpers that need to work for benchmarks too take `testing.TB` (not `*testing.T`).

### Cleanup

Prefer `t.Cleanup` over `defer` inside helpers — runs LIFO at end of test, survives `t.FailNow` from another goroutine. `t.TempDir()` and `t.Setenv()` register their own cleanup automatically.

**A `SetXForTest`-style restore that swaps a package-level function var must not fire while a background goroutine seeded by the OLD value is still running it.** If a test deliberately lets a client-side timeout return before the real backing work finishes (e.g. proving a caller's own timeout doesn't kill server-side work), don't `t.Cleanup(restore)` immediately after asserting — poll for the real side effect to land first (a session appearing, a file write, a status flip), then call the restore function explicitly. Caught by `-race` as a plain data race on the var, not a deadlock or hang, so it's easy to miss until CI runs with `-race`. See `internal/agent/prelaunch.go`'s `SetPrelaunchForTest` and `internal/daemon/client/sup_e2e_test.go`'s `TestSupInnerAmbiguous`.

**A test asserting an env var is absent from a spawned command can pass or fail depending on what's ambient in the DEVELOPER's own shell**, not just what the test code does. `BuildCmd` seeds `cmd.Env` from `os.Environ()`, and an unresolved `backend.EnvVars` source only skips ADDING the target — it never strips a same-named var already ambient in the parent process (e.g. a real `OPENAI_API_KEY` exported for other tooling). `t.Setenv` can't remove a var (only set it, even to `""`), so isolate with `os.LookupEnv` + `os.Unsetenv` + an explicit `t.Cleanup` restore — see `TestBuildCmd_EnvVarMapping_UnresolvedSourceUnsetAndWarns`.

### Parallelism

Pure-logic tests should call `t.Parallel()` (all of `internal/gitutil` does; it cut that package 79s -> 26s). Before parallelizing a file, grep it for `t.Setenv`, `Chdir`, and assignments to package-level seams (`prRunner`, `handoffGit`, `runGitHook`, ...). Tests that use `t.Setenv`, modify global state, or share files **must not** parallelize — `t.Setenv` panics under parallel. UI smoke tests are sequential.

### Slow tests: shrink the boundary, don't skip the test

When a test is slow because its input is big (multi-MB logs, 4 MiB headers, an 81 MP image, a real 15s deadline), **inject the limit through an unexported package var and scale the input down to the same side-of-the-boundary cases** (just under, just over). Pin the production default in a one-line test (`TestReplayReadWindowDefaults`, `TestThumbnail_ProductionPixelLimit`) so the shrunken value can never become the real one. Tests that write such a var must not be `t.Parallel` (parallel tests only resume after the serial phase, so a serial writer with a `t.Cleanup` restore cannot race them).

**A shrunken fixture must still be a valid input that would pass without the guard.** A header-patched/truncated PNG is rejected by the decoder anyway, so the size-guard mutation survived; a real 40x40 image over a 1000-pixel limit (with a 30x30 sibling that must succeed) kills it. Always run the mutation (break the guard, confirm FAIL) before trusting a speed-up. Same-flavor limits: fd-leak cycle tests need only enough cycles for the before/after equality to bite (8, not 30); scroll-traversal tests keep consecutive views overlapping (step 19 in a 24-row pane) rather than stepping one screen-fraction at a time.

## Environment hermeticity

**Every test package's `TestMain` must call `testenv.Main(m)` (or `testenv.Scrub()` before its own setup); never hand-roll per-test unsets of agent/host variables.** An argus/hera worker exports its own `ARGUS_TASK_ID`/`ARGUS_ARCHETYPE`/`ARGUS_MODEL`/`ARGUS_PROFILE`, Codex workers export `CODEX_HOME`/`CODEX_SQLITE_HOME`/`CODEX_THREAD_ID`, and Claude workers export the `claudeenv.ParentSessionMarkers` plus `CLAUDE_CONFIG_DIR`; `go test` inherits all of it and CI has none, so ambient reads (BuildCmd profile env, Codex session-ID capture, session discovery) false-fail only inside a worker. `internal/testenv` owns the explicit denylist (an explicit list, NOT an `ARGUS_*` prefix strip — `ARGUS_TEST_*` helper-process variables must survive). A test that needs one of these sets it with `t.Setenv`; the scrub only gives a clean baseline.

- New package with tests: copy `internal/testenv`'s `main_test.go` shape (`TestMain` + `TestEnvScrubbed`). `TestEveryTestPackageInstallsScrub` (AST walk) fails if a package forgets.
- The same scrub isolates git from host and environment config, so never add a per-package `GIT_CONFIG_*` setup (see `gotchas/ci-gates.md`).
- New variable an agent exports that production code reads: add it to the denylist in `internal/testenv/testenv.go` (Claude markers come from `claudeenv` automatically).
- `make test-contaminated` runs the formerly failing cases with the worker variables deliberately set; it is the regression guard and must pass like a clean shell.
- `internal/claudeenv`'s test is an external (`claudeenv_test`) package because `testenv` imports `claudeenv`.

## Concurrency Testing

- **`-race -count=1`** on every CI run (already wired). Makefile `RACE_FLAGS` and CI's Test step exclude only `modernc.org/sqlite/lib`, `modernc.org/libc/...`, and `modernc.org/memory` via separate `-gcflags=<pattern>=-race=false` arguments. This avoids expensive race instrumentation in SQLite's machine-translated C core; it gives up detection of races inside that core only. Argus, `database/sql`, and the Go driver `modernc.org/sqlite` remain instrumented, including driver reads of caller-owned byte slices. Never widen the exclusion to `modernc.org/sqlite/...`: that hides races when a caller mutates a slice during a query. Repeated `-gcflags` arguments combine for these distinct package patterns; they do not replace one another.
- **`testing/synctest`** (stable in Go 1.25) for any test that previously used `time.Sleep` for synchronization. `synctest.Test(t, func(t *testing.T) {...})` runs in a bubble where `time.Sleep`, tickers, and deadlines advance instantly when all goroutines block. Use `synctest.Wait()` to flush pending goroutines instead of polling.
- **Never `time.Sleep` to wait for state.** Use channels, `sync.Cond`, or `synctest.Wait`. Sleep-based sync is the single largest source of flakes.

```go
import "testing/synctest"

func TestThrottle(t *testing.T) {
    synctest.Test(t, func(t *testing.T) {
        m := newManager()
        m.Send("a")
        time.Sleep(time.Hour) // instant under synctest
        synctest.Wait()
        testutil.Equal(t, m.Sent(), 1)
    })
}
```

## Dependency Injection

Prefer **function-field injection** over interfaces for single-method seams:

```go
type Service struct{ now func() time.Time }
func New() *Service { return &Service{now: time.Now} }
// in test: s.now = func() time.Time { return fixed }
```

Use **interfaces** only when there are 2+ methods or 2+ implementations (e.g. `agent.SessionProvider`). Define them at the consumer.

## Filesystem

Always `t.TempDir()` for paths and `t.Setenv("HOME", t.TempDir())` for code that resolves through `$HOME` (anything calling `db.DataDir()` or `agent.WorktreeDir()`). The `testGuard` in `internal/agent/cleanup.go` blocks deletions on real `~/.argus/` during `go test`, but tests should be designed correctly in the first place.

## HTTP Tests

- **API server fixtures must shut down their server and wait for `idleWatcherDone` before closing the database.** Otherwise each fixture leaves a five-second watcher polling a closed database for the rest of the package run, adding background work and log noise.
- **`httptest.NewServer`** for end-to-end (real socket + client). Use this for SSE, auth middleware, integration paths.
- **`httptest.NewRecorder` + `handler.ServeHTTP`** for handler unit tests — faster, no port.
- **SSE**: assert against `bufio.Scanner` over `resp.Body`; cancel via `context.WithCancel` to exercise cleanup.
- **Auth**: table-drive `(token, wantStatus)` against `httptest.NewRecorder`.

## SQLite

`db.OpenInMemory()` returns a fresh DB (caller closes it). It clones a once-per-process migrated template via SQLite's backup API (`internal/db/memtemplate.go`), so it costs ~ms even under `-race`; each clone is a private `:memory:` database, and a test needing a 2nd concurrent connection gets an explicit error rather than an empty DB. Seeding (reads `HOME`) still runs per open. `Open(path)` never uses the template, so migration/upgrade tests must use a real file path (see `TestOpen_PathStillMigrates`). A test that needs a custom pre-migration schema builds its own `sql.Open("sqlite", ...)` + `createTables()`.

## Process / PTY

Cheap subprocesses for PTY tests: `exec.Command("bash", "-c", "echo hello; sleep 1")`. The harness in `cmd/argus-test-server` shows the pattern. **Never** spawn the real `claude` or `codex` binary in tests.

## TUI (tcell SimulationScreen)

The reference helpers live in `internal/tui/smoke_test.go`:

- `simApp(t)` — `SimulationScreen` wrapped in `lazyScreen`, mouse + paste enabled in the correct order.
- `wireApp(t, app)` — full `App` wired to a SimulationScreen.
- `runApp(t, app)` — runs the event loop in a goroutine, returns a stop func.
- `syncUI(t, app)` — a real **barrier**, not a sleep: it sends a sentinel key (`F64`, swallowed by an input-capture wrapper before any handler, widget or PTY) down the same SimulationScreen FIFO as the injected events and waits for the capture to see it, then does a `QueueUpdate` round-trip. On return every earlier `sim.Inject*`/`QueueEvent` has been handled and its post-event draw is done. Bounded by `barrierTimeout` (10s, only ever spent on a failing test) and it fails with a message naming the likely causes. Tests may install their own `SetInputCapture`; the next `syncUI` re-wraps it (it must run on the UI goroutine, since tview's capture accessors are unlocked). An app built without `simApp` must call `registerBarrier`.

**Barrier vs condition wait — never a sleep.** `syncUI` covers *synchronous* effects of injected events only. If the effect lands later (a goroutine that ends in `QueueUpdateDraw`, a refresher/poller, a timer, an off-thread DB write the UI then re-reads), assert it with `waitForCond(t, app.tapp, "what", fn)` on the observable result — or `waitFor` for state that is not UI-owned. Do not add or lengthen a `time.Sleep`: it is too slow when the host is idle and still flaky when loaded. `waitForCond` already runs `fn` on the UI goroutine, so calling `readUI` inside it deadlocks. A barrier makes a negative assertion ("X did not happen") *stronger* for synchronous effects (the handler is proven finished), but vacuous for async ones: if the thing you are asserting absent would be produced by a goroutine, first prove that goroutine ran (a signal channel, or `waitForCond` on a sibling positive effect), and keep any unavoidable timed wait deliberate, short and commented. A failing barrier must never fall back to a short timeout then proceed — the prototype did (50 ms) and under `-race` a slow 240x50 draw let a plain `QueueUpdate` overtake unprocessed keys (`TestSmoke_CoordinatorBoard` then indexed an empty `sess.writes`; a test-side race, not a production bug).

**New page wrappers, layout containers, and any `SetScreen`/`EnableMouse`/`EnablePaste` change require a smoke test.** See CLAUDE.md "Testing Requirements".

For mouse-focus regressions: inject a click on a non-interactive panel and assert `app.GetFocus()` stayed on the interactive widget. See `TestSmoke_Click*` for the pattern.

**Queue complete simulated pastes through `tview.Application.QueueEvent` from the test goroutine.** SimulationScreen's nonblocking `PostEvent` can return `ErrEventQFull` on its ten-event queue after a burst of keys, dropping the end marker and leaving the form's prompt empty forever; `QueueEvent` keeps the real tview loop and paste handling while supplying backpressure (`PostEventWait` is deprecated).

**When asserting on rendered cells, call `sim.Show()` before `sim.GetContents()`.** A widget's `Draw` writes the back buffer; `GetContents()` returns the *front* buffer, which is only synced on `Show()`. Drawing then reading back without `Show()` yields an all-blank grid (silent false negative — the test "passes" the panic check but sees no content). See `TestConfirmModal_LongMessageWraps` in `internal/tui/modal/confirm_test.go`.

## Mocking the Daemon

The TUI's `Client` and `RemoteSession` (`internal/daemon/client/`) talk to the daemon via a Unix socket. Tests start a tiny in-process daemon-like listener that:

1. Binds a Unix socket under `t.TempDir()` (path length matters on macOS — keep names short, ≤104 bytes total).
2. Accepts connections, dispatches on the first byte ('R' = JSON-RPC, 'S' = stream).
3. Returns canned responses for the methods the test exercises.

See `internal/daemon/client/client_test.go` for the canonical fixture. Tests that exercise reconnect/timeout paths use `synctest`.

## What Not to Test

- `cmd/argus/main.go` flag parsing — covered by integration via the test harness.
- `os.Exit`, `signal.Notify` glue — refactor to extract logic, leave the syscall.
- Real terminal raw-mode (`golang.org/x/term`) — exempted by CLAUDE.md.
- Generated files — exclude via `coverage-ignore.txt`.

## Discovering Coverage Gaps

```bash
make test-cover                          # writes coverage.out + filtered total
go tool cover -html=coverage.out         # visual heatmap
scripts/cover-filter coverage.out | go tool cover -func=/dev/stdin | sort -k3 -n  # lowest first
```

The CI summary prints the filtered total per the gate; the unfiltered total is the rolling baseline.
