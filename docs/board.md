# The Argus board (Takk)

The board is where Hera coordinators post decisions, FYIs, actions and todos for you, and where you answer them. It is
**Takk**, a separate project that Argus builds **into its own binary**. There is nothing to install: if you have
Argus, you have the board. This page covers what it is, how to reach it, its settings, how to turn it off, how to move
an existing install onto the Takk build (`scripts/deploy-takk-board.sh`), and what to do when it misbehaves.

## What it is

- **Built in, pinned.** The daemon embeds Takk as a Go module at a pinned version (see `go.mod`,
  `github.com/argus-foundry/takk`). Upgrading Takk means a new Argus build. There is no separate service to run.
- **Where the data lives.** `~/.argus/takk/` holds Takk's own data: its database, its saved settings
  (`config.toml`), the access token and `endpoint.json` (the URL of the running listener). Argus's own SQLite
  (`~/.argus/data.sql`) keeps Hera identity (orchestrators, roles, bindings), lifecycle jobs and the migration record.
- **Loopback port 7746.** The daemon starts Takk on `127.0.0.1:7746`. 7745 is deliberately avoided because Plannotator's
  daemon commonly holds it. Nothing outside the machine can reach that port directly.
- **Decide and Settings through Argus.** You never visit port 7746 yourself. Argus proxies Takk's browser pages through
  its REST listener (port 7743), so they inherit Argus's access rules and work over Tailscale:
  - **Decide** (`/decide`) is where you answer items. Open it from the TUI (the board pane's Decide key), the web app's
    **Decide** tab, or `POST /api/hera/board/decision-link`. Each launch mints a single-use ticket, so a bare
    `/decide` URL does nothing.
  - **Settings** (`/settings`) is Takk's own settings page. Open Decide and click the **gear**, or use the TUI
    **Settings → Board** row or the web **Settings → Board settings** button.
  - Both need the Argus REST API to be on (Settings → API). Over Tailscale, use the same Argus origin you use for the
    web app.

## What Takk owns and what Argus owns

Decide renders Markdown links in item bodies, options and receipt notes, and tables, code blocks, headings and other blocks in item bodies. It highlights edits to items you have already reviewed and shows the author's change note. Authors can reopen answered decisions for another answer. Use **Redact previous version** on a comparison to clear the previous version and covered copies in Takk. Previously delivered Hera messages and agent transcripts keep their own copies.

| Setting | Owner | Where it is stored |
|---|---|---|
| Theme, display name, board mode and name, board defaults, kinds, event retention | **Takk** | `~/.argus/takk/` (edited on Takk's Settings page) |
| Listener port (`host.port` on that page) | **Argus** | `config.toml [board] port` wins and is shown read-only; otherwise the Settings value in Argus's SQLite |

- A port change is **saved but not applied live**. It takes effect after the daemon restarts:

  ```bash
  launchctl kickstart -k gui/$(id -u)/com.drn.argus.daemon
  ```

  Do not use `argus daemon restart` for this. It stops the launchd-managed daemon and then runs a new one in the
  **foreground of your terminal**; launchd will not respawn it because the job's `KeepAlive` is
  `SuccessfulExit = false` and a graceful stop exits 0. Closing that terminal kills the daemon. (Running agents are
  not interrupted either way; they live in the session-supervisor.)
- `[board] theme` is only the **initial** theme. Once you pick a theme on Takk's Settings page, the saved theme wins.
- `[board] human_name` only seeds the display name on a board that has none; a name saved on the Settings page wins.

## `[board]` configuration

All keys live in `~/.argus/config.toml` and are read when the daemon starts.

| Key | Type | Default | Meaning |
|---|---|---|---|
| `enabled` | bool | `true` | `false` turns the board off entirely (see below). Wins over `url`. |
| `port` | int | `7746` | Embedded listener port on `127.0.0.1`. Valid range 1024-65535 and not the REST or MCP port. `0` asks the OS for a free port (reported in `~/.argus/takk/endpoint.json`). |
| `theme` | string | `""` | Initial theme for a board that has none saved (`prism`, `ink`, `system`, ...). Empty or unknown uses Takk's default. |
| `url` | string | `""` | Use an **external** Takk server instead of the embedded one. The embedded listener is not started. Decide requires a loopback URL. |
| `token_file` | string | `""` | Credential file, required when `url` is set. A leading `~/` expands. |
| `human_name` | string | `"Aaron"` | Initial display name for the human principal. |
| `suppress_standalone_plugin` | bool | `true` | Keep the standalone Takk Claude Code plugin out of every session Argus spawns (see below). `false` turns that off. |

## The standalone Takk plugin inside Argus

If you installed the standalone Takk Claude Code plugin globally (`takk@takk`), Claude Code loads it in every session, including the ones Argus spawns. There it would show an "offline" status band (the Argus sandbox blocks the standalone board's port), add its own board MCP tools and skills, and compete with Argus's embedded board. Argus agents must use the `hera_board_*` tools instead.

So Argus keeps the plugin out of every session it starts:

- **Claude sessions** get an inline `--settings '{"enabledPlugins":{"takk@takk":false}}'`, which removes the plugin's hooks, band, MCP server and skills for that session only. If the plugin is not installed it does nothing. The resident's own inline settings carry the same entry in one merged JSON, and a backend command that already has its own `--settings` keeps it (only the variable below applies).
- **Every session, on every backend,** gets `TAKK_PLUGIN_DISABLED=1`. Takk v0.10.2 and later make the plugin's band, hooks and MCP server inert when it is set.

Your normal Claude sessions outside Argus are untouched. To turn this off, set `[board] suppress_standalone_plugin = false` and restart the daemon. The change reaches new sessions only, and because it changes the supervisor's spawn behavior, a running session supervisor must be restarted too (`argus session-supervisor stop`; the daemon starts a fresh one) or sessions it starts keep the old launch.

## Kinds

Aaron manages the board's kinds on Takk's Settings page: guidance text per kind, an on/off switch, and custom
`namespace/name` kinds. Argus delivers them to agents two ways:

- **Orientation.** A "Board kinds" section (enabled kinds with their guidance) is added to coordinator, sub-coordinator
  and worker spawn prompts. It is read from Takk at spawn, so it does not change afterwards. It is left out when the
  board is disabled or unavailable.
- **`hera_board_kinds`.** An MCP tool that returns the kinds that are on right now. Agents call it before choosing a
  kind. `hera_board_post` accepts any kind that is on; if Takk rejects one as unknown, turned off or deleted, the agent
  gets Takk's reason.

Boards follow the installation's default kind list, so a kind you add in Takk Settings appears on every board. Boards
that an older Argus pinned to an explicit list (Takk's four built-ins plus the task kind) are reset to follow the default
once, at the first daemon start on this version (`[board] kind lists: reset=N ...` in the log). A board whose list you
pinned to something else through Takk's API is left alone.

## Running without the board

```toml
[board]
enabled = false
```

Restart the daemon (the `launchctl kickstart` command above). With the board off:

- The daemon starts no Takk listener, runs no migration and creates nothing under `~/.argus/takk`. It logs
  `[board] disabled in config`. `enabled = false` beats `[board] url`: there is no board at all, embedded or external.
- **Stops working:** the Hera decisions, FYIs, actions, todos and task boards; Decide; Takk's Settings page; board
  notices (the doorbell messages that tell a coordinator you answered).
- **Keeps working:** everything else: tasks, sessions and worktrees, Hera orchestration (spawn, messaging, plan DAG,
  recycle), the REST API, MCP (except the `hera_board_*` tools), the web app, push.
- **How each surface says so** (a deliberate state, not an outage): MCP board tools return
  `board unavailable: disabled in config ([board] enabled = false)`; board, Decide and Settings REST routes answer
  `503` with code `board_disabled` (`/decide` and `/settings` show a short page); the TUI board pane, Board settings row
  and Hera rail show "Board disabled ([board] enabled = false)" with no unread or outage markers; the web Board settings
  button is disabled with the reason and the Decide tab badge reads `off`; `argus doctor` prints
  `Board service (Takk): DISABLED`.
- To turn it back on, remove the line (or set `true`) and restart the daemon. The first start after that runs the
  normal migration.

The native macOS app has no explicit "Board disabled" text yet (a named follow-up, together with its existing
board-unavailable rendering); it shows no outage marker.

## Fresh install vs existing install

- **Fresh install.** Nothing to do. On first start the daemon creates `~/.argus/takk`, starts the listener and records a
  trivially verified migration (no legacy data).
- **Existing install** that predates the board on Takk: on its first start with the Takk build, the daemon **migrates the
  legacy Argus board tables into Takk** and verifies the import. The daemon log shows `[board] migration verified`, and
  `board_migration` in `data.sql` gets a `done` row. Until that row is done and error-free, the board reports
  unavailable. If the migration fails, the error is stored and shown (see Troubleshooting).

Normally you just install the new Argus build and restart. The deploy script below does the same with a safety net.

## Schema upgrades: back up first

A new Takk build can upgrade `~/.argus/takk/board.sqlite` when the daemon starts, and **an older build cannot open an
upgraded database** (`unsupported schema version N`). Neither the daemon nor Takk takes a backup, so a plain
install-and-restart leaves no way back. Either use the deploy script below, or back up by hand before installing:

```bash
# Quit every Argus TUI first: an open one restarts the daemon.
umask 077                                                        # the backup holds the board's admin token
launchctl bootout gui/$(id -u)/com.drn.argus.daemon               # so launchd cannot restart it mid-copy
argus daemon stop
lsof ~/.argus/takk/board.sqlite                                  # must print nothing before you continue
tar -C ~/.argus -czf ~/argus-takk-backup.tgz takk
# install the new build, then:
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.drn.argus.daemon.plist
```

To go back to the previous build:

```bash
# Quit every Argus TUI first.
umask 077
launchctl bootout gui/$(id -u)/com.drn.argus.daemon
argus daemon stop
lsof ~/.argus/takk/board.sqlite                                  # must print nothing
mv ~/.argus/takk ~/.argus/takk.upgraded                          # keeps anything posted since the backup
tar -C ~/.argus -xzf ~/argus-takk-backup.tgz
# Argus remembers the notice ids it has delivered: never let the old board reuse them.
sqlite3 -bail ~/.argus/takk/board.sqlite "ATTACH '$HOME/.argus/takk.upgraded/board.sqlite' AS up;
  BEGIN;
  UPDATE sqlite_sequence SET seq=MAX(seq,COALESCE((SELECT u.seq FROM up.sqlite_sequence u WHERE u.name=sqlite_sequence.name),0));
  INSERT INTO sqlite_sequence(name,seq) SELECT name,seq FROM up.sqlite_sequence WHERE name NOT IN (SELECT name FROM main.sqlite_sequence);
  UPDATE board_sequences SET value=MAX(value,COALESCE((SELECT u.value FROM up.board_sequences u WHERE u.name=board_sequences.name),0)) WHERE name='item';
  COMMIT;"
# only if that succeeded: reinstall the previous Argus build, then:
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.drn.argus.daemon.plist
```

## The deploy script: `scripts/deploy-takk-board.sh`

A logged, reversible way to move **one machine** onto a Takk build of Argus: it backs up, builds `origin/master`,
installs, restarts the daemon through launchd, verifies, and can undo all of it. Run it from a normal terminal, **not**
from inside an Argus session (it restarts the daemon).

Requirements: `git`, `go`, `sqlite3`, `shasum`, `launchctl`, `nc`; a launchd job for the daemon (`argus daemon install`);
2 GB free on the disk holding `~/.argus`; an Argus checkout (default `~/Development/Personal/argus`).

### Typical run order

```bash
scripts/deploy-takk-board.sh status             # 1. look before you leap
scripts/deploy-takk-board.sh deploy --dry-run   # 2. rehearsal, changes nothing
scripts/deploy-takk-board.sh deploy             # 3. the real deploy
scripts/deploy-takk-board.sh rollback           # 4. ONLY if step 3 went wrong
```

### Subcommands and flags

| Command | What it does |
|---|---|
| `status` | Prints the installed binary and its checksum, daemon PID, whether the launchd job is loaded, the board port and who holds it, whether `~/.argus/takk` exists, the `board_migration` rows and the list of backups. Read-only. |
| `deploy` | The 5-step deploy below. |
| `deploy --dry-run` | Runs preflight and logs every step it would take, but changes nothing: no backup is taken, nothing is built or installed and the daemon is not restarted. (Preflight still runs `git fetch`.) Its scratch directory is under `$TMPDIR` (`takk-deploy-dryrun-<timestamp>`). |
| `deploy --yes` / `-y` | Auto-answer every confirmation. |
| `rollback` | Undoes a deploy (below). Uses the newest backup unless `--from` names one. |
| `rollback --from DIR` | Roll back from a specific `~/.argus/backups/takk-deploy-<timestamp>/`. |
| `rollback --keep-db` / `--restore-db` | Choose the database behavior up front (otherwise it asks). |
| `rollback --dry-run`, `--yes` | As above. |
| `backup` | Just the backup step (below), no build or restart. Writes into `$IRIS_DEPLOY_DIR` when set, else a new `~/.argus/backups/takk-deploy-<timestamp>/`. Never prompts. |
| `verify` | Just the verify step (below), judged against the daemon log written after the backup. Exits non-zero on failure. Uses `$IRIS_DEPLOY_DIR`, `--from DIR` or the newest backup. |
| `-h`, `--help` | Usage. |

Environment overrides (mostly for testing): `ARGUS_DIR` (`~/.argus`), `ARGUS_REPO` (checkout to build from),
`ARGUS_LAUNCHD_LABEL` (`com.drn.argus.daemon`), `ARGUS_TAKK_PORT` (board port to check; default is `[board] port` in
`config.toml`, else 7746) and `ARGUS_VERIFY_TIMEOUT` (seconds to wait for the board, default 180).

### Deploying through iris

On a machine managed by iris (the `iris_set_dogfood` / deploy flow), iris owns the build and the restart
(`[build]` and `[restart]` in `.iris.toml`) and runs this script as three hooks from the `[deploy]` table:

| Hook | Command | When |
|---|---|---|
| `pre` | `scripts/deploy-takk-board.sh backup --yes` | before the build; non-zero aborts and nothing has changed |
| `post` | `scripts/deploy-takk-board.sh verify` | after the restart; non-zero means the deploy failed |
| `rollback` | `scripts/deploy-takk-board.sh rollback --yes` | only when the build, the restart or `post` fails |

Iris runs them without a shell, from the checkout at the SHA being deployed, and sets `IRIS_DEPLOY_DIR` (absolute,
writable, kept), `IRIS_DEPLOY_ID` and `IRIS_DEPLOY_SHA`. `backup` writes its files there, and `verify` and `rollback`
read them from there, so no `--from` is needed. The hooks never build or restart for the happy path, but the rollback
hook **does restart the daemon**, so the restored binary is the one running. With `--yes` and no `--restore-db`,
rollback keeps today's database. The `[deploy]` table needs an iris build with deploy hooks; on an older iris use the
manual flow below.

`verify` treats `argus doctor` as advisory (it prints the output but does not fail the deploy on it), because a stale
session-supervisor is expected after an update.

The manual flow below is still the fallback and works unchanged.

### What `deploy` does

1. **Preflight.** Checks the tools, the repo, the launchd job, the installed binary and disk space; fetches
   `origin/master` and refuses to deploy a tree that lacks the Takk cutover commit. It detects whether the machine is
   already on the Takk build (a `done` row in `board_migration`): then this is an **update deploy**; otherwise it is a
   **first deploy**. It checks the board port: if the running Argus daemon holds it, that is fine (handed over on
   restart); if **another process** holds it (for example Plannotator if someone pointed the board at 7745), it offers to
   append `[board] port = <free port in 7747-7799>` to `config.toml` (backing the file up first). It refuses to edit a
   `config.toml` that already has a `[board]` section; set a free `port` there by hand and re-run.
2. **Backup**, into `~/.argus/backups/takk-deploy-<timestamp>/`:
   - `argus.bin`, the installed binary exactly as it runs today;
   - `data.sql`, a consistent copy made with `sqlite3 .backup` (safe while the daemon runs), converted to
     `journal_mode=DELETE` so it is a single self-contained file, and integrity-checked;
   - `takk.tgz`, a tarball of `~/.argus/takk` if it exists, and `board.sqlite`, a consistent `sqlite3 .backup` copy of
     the board database (rollback prefers it over the one in the tarball, and records its schema version);
   - `config.toml` if the script edited it;
   - `manifest.env`, which rollback reads; and `deploy.log`, every action and its output.
3. **Build and install** `origin/master` in a throwaway git worktree and install it with `scripts/install-signed.sh`
   (the old binary stays until the new one is signed). It refuses to continue if the installed binary did not change.
4. **Restart the daemon** with `launchctl kickstart -k` and wait up to 60 s for a new PID. Agent sessions keep running:
   they live in the session-supervisor, which the script never restarts.
5. **Verify**, waiting up to `ARGUS_VERIFY_TIMEOUT`:
   - first deploy: `[board] migration verified` in `daemon.log`; update deploy: `[board] embedded Takk listening`;
   - a `done`, error-free row in `board_migration`;
   - something listening on `127.0.0.1:<board port>`;
   - the daemon is still alive; then it runs `argus doctor` and prints it.

   If verification fails it **offers to roll back immediately** (keeping today's database). A stale-supervisor note from
   `argus doctor` is advisory: restarting the supervisor restarts every agent session, so do that when convenient.

After a good deploy, quit and relaunch any open Argus TUI windows so they pick up the new build.

### What `rollback` does

It first **snapshots the current state** into `<backup dir>/pre-rollback-<timestamp>/` (so the rollback itself can be
undone). It unloads the launchd job, stops the daemon and holds its lock first (so an open TUI cannot start another), reinstalls the backed-up binary (checksum-verified),
then loads and starts the job again. You choose what happens to the database:

- `--keep-db` (the safe default for a failed deploy, and what iris's automatic rollback uses): keep today's `data.sql`.
  `~/.argus/takk` is left in place, **unless the new build upgraded the board's schema**. The old build cannot open an
  upgraded database, so the script restores the backed-up board and renames the upgraded one to
  `takk.rolledback-<timestamp>`. Board changes made since the backup are only in the renamed copy.
- `--restore-db`: put back the pre-deploy `data.sql`. **Every change since the backup is lost** (tasks, messages, board),
  so use it only if the new build damaged the database. The script asks you to quit open TUIs, restores `data.sql`, moves
  `~/.argus/takk` aside to `takk.rolledback-<timestamp>` and restores the backed-up one if there was one.

The old board is assembled and checked beside the live one and swapped in last. If any step fails, the script exits
non-zero with the live board where it was and **the daemon stopped**, so that no build can start on a missing or
half-restored board. Fix what it names and run the rollback again.

Its log is `<backup dir>/rollback-<timestamp>.log`. A `[board] port` line the deploy added to `config.toml` is harmless to
the old build and is left in place (the original is saved in the backup dir).

### Why not `argus daemon restart`?

The script (and this page) restart through launchd because `argus daemon restart` stops the launchd-managed daemon and
then runs the new daemon **in the foreground of your terminal**. launchd will not respawn it: the job's `KeepAlive` is
`SuccessfulExit = false` and a graceful stop exits 0. The result is a daemon tied to that terminal.
`launchctl kickstart -k gui/$(id -u)/com.drn.argus.daemon` replaces the process under launchd's control.

## Troubleshooting

- **Port in use.** Symptom: the board is unavailable and the daemon log has `[board] embedded Takk unavailable` with a
  `listen ... address already in use` error. Find the holder with `lsof -nP -iTCP:7746 -sTCP:LISTEN`, then either stop it
  or set another port: `[board] port = 7747` in `config.toml` (or on Takk's Settings page), and restart the daemon.
  `scripts/deploy-takk-board.sh status` shows who holds the port.
- **`[board] embedded Takk unavailable` in the daemon log.** The log is `~/.argus/daemon.log` (launchd's own stdout and
  stderr go to `~/.argus/launchd.log`). The line carries the cause (for example a port in use or an unusable `~/.argus/takk`). The daemon keeps running and boards report unavailable until you fix it and restart. `argus doctor` prints
  `Board service (Takk): UNAVAILABLE (...)`.
- **Migration failure.** The daemon logs `[board] board unavailable after migration failure` and stores the error in the
  `board_migration` table; `scripts/deploy-takk-board.sh status` prints it. The usual causes are a port conflict at
  startup or a Takk board that already contains items. The failed attempt leaves `~/.argus/takk` unusable by the board,
  so the board stays unavailable instead of showing empty data. Fix the cause and restart; use
  `argus board migrate --db <copy> --takk-dir <scratch-dir> --dry-run` against a copy of `data.sql` to preview the
  per-board counts without touching live data.
- **Settings page 404.** `/settings` and `/api/v1/settings` only exist on a build with Takk's Settings page. A 404 means
  the daemon (or the binary it resolves to) is older than that build: update Argus and restart the daemon with the
  `launchctl kickstart` command. `argus doctor` flags a running daemon older than the installed binary.
- **"Board disabled" everywhere.** `[board] enabled = false` is set. Remove it (or set `true`) and restart the daemon.
