package daemon

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// The session-supervisor's EXECUTED SURFACE, and why it is not the binary hash.
//
// Three processes load the same `argus` file from disk: the TUI, the daemon,
// and the long-lived session-supervisor. `daemon.BinaryHashFile` hashes the
// WHOLE binary, so it reports the supervisor stale on every rebuild — but the
// supervisor executes a small, slow-moving slice of that binary. Measured over
// three months of master: 295 commits, 28 touching anything supervisor-resident,
// 13 touching its PTY/stream core. A whole-binary hash is therefore right about
// one time in ten, and the remedy it points at (a supervisor restart) SIGHUPs
// every running agent.
//
// So staleness is judged on a declared SURFACE VERSION describing the observable
// behavior of the code the supervisor actually runs. Equal surface versions mean
// coherent, whatever the hashes say. The hash stays reported and displayed —
// nothing becomes less inspectable — it just stops being the verdict.
//
// Two components, not one, because the consequences differ in KIND (design D4):
//
//   - SPAWN is read only when a session STARTS (BuildCmd, the sandbox wrapper,
//     skills/routing injection, secret resolution, cache-dir redirection). A
//     mismatch cannot touch a single running agent; the honest verdict is "new
//     agents will spawn with the previous build's config, restart when
//     convenient" — never a mid-incident emergency.
//   - STREAM serves LIVE sessions (the PTY read loop, the ring buffer, the
//     session-log writer, the R/S handlers, exit-info caching). This is the only
//     tier that justifies interrupting agents.
//
// Collapsing them would lose the one fact that decides whether killing 25 agents
// is warranted.
//
// These are HAND-BUMPED constants, deliberately, exactly like ProtocolVersion.
// The attractive alternative — hash the declared sources at build time and inject
// it with `-ldflags -X` — is structurally impossible on the real deploy path
// (design D3): `.iris.toml`'s build is `make install-signed`, whose body is a bare
// `go install ./cmd/argus`, which accepts no ldflags, and that is the exact file
// the daemon runs. The mechanical net is instead SurfaceDigest below, checked by
// a test that runs in CI.
//
// BUMPING RULE: change SupervisorStreamSurface when you change behavior the
// supervisor exhibits toward a session that is ALREADY RUNNING; change
// SupervisorSpawnSurface when you change how a session is CONSTRUCTED. When a
// change is both, bump both. When in genuine doubt, bump STREAM — an unnecessary
// stream bump costs one restart prompt, a missed one costs a silent false
// "coherent", which is the worst outcome this mechanism can produce.
const (
	// SupervisorSpawnSurface names the observable behavior of the spawn stack.
	//
	// History:
	//   - v1: initial declaration (reduce-supervisor-skew-blast-radius, Layer 1).
	//   - v2: BuildCmd force-exports the resolved [secrets.op] bootstrap
	//     credential into every spawned session's env (fix-agent-secret-bootstrap).
	//   - v3: Codex-backend spawn gained CLAUDE.md/routing prompt-prefix and
	//     builtin-skill materialization into $CODEX_HOME/skills
	//     (add-nonclaude-context-parity); EnsureCodexSkills's stale-removal
	//     sweep there is now gated on a positive per-directory ownership
	//     marker instead of mere absence-from-known-set, so it no longer
	//     deletes Codex's own .system/ content or user-installed skills.
	//   - v4: ResolveSandboxConfig gained a per-task SandboxOverride
	//     ("enabled"/"disabled") as a fourth precedence tier, read at spawn
	//     time and taking precedence over both the project and global sandbox
	//     settings (add-task-sandbox-override).
	//   - v5: diligence-profile model selection became backend-family-aware,
	//     so sessions spawned through arbitrarily named Claude/Codex/Pi/OpenCode
	//     backend instances use that family's configured archetype model.
	//   - v6: ResolveBackend gained a tiered backend-routing precedence tier
	//     (add-tiered-backend-routing), consulted between explicit task/project
	//     backend and the single configured default — a configured tier list can
	//     now change which backend a session with no explicit backend spawns
	//     with, from one probe tick to the next.
	//   - v7: KnownModels' curated Codex model list was refreshed from the
	//     retired gpt-5-codex/gpt-5 identifiers to the current Codex CLI
	//     lineup (using-default-codex-model) — a session spawned with an
	//     explicit or profile-resolved Codex model now validates against, and
	//     injects, different --model values than the previous build.
	//   - v8: Codex sessions use an Argus-only CODEX_HOME with builtin skills,
	//     preserving normal Codex configuration and state via links.
	//   - v9: Pi and OpenCode sessions receive Argus skills through per-process
	//     discovery hooks; OpenCode no longer needs a global skills entry.
	//   - v10: BuildCmd adds --auto when launching OpenCode, including stored
	//     commands and resumed sessions.
	//   - v11: task launches pass the actual Argus MCP listener to Claude and
	//     Codex as process-scoped CLI config, including supervisor starts; an
	//     unresolved credential mapping clears any inherited target variable.
	//   - v12: OpenCode model delivery moved from the unsupported top-level
	//     --model flag to child-only OPENCODE_CONFIG_CONTENT, merged with the
	//     session-scoped skills path.
	//   - v13: sandboxed sessions export PLAYWRIGHT_MCP_SANDBOX=false so the
	//     Playwright MCP's Chrome can launch inside the sandbox-exec profile.
	//   - v14: CreateAndStart's task-creation-time backend stamp now resolves
	//     through the SAME project/tier/default precedence chain
	//     ResolveBackend uses, instead of blindly stamping cfg.Defaults.Backend
	//     (fix-backend-routing-semantics) — a project-level Backend override
	//     or a configured [backend_routing] tier list can now actually change
	//     which backend a freshly created task spawns with, where previously
	//     neither was ever reachable. Hera coordinator/sub-coordinator spawn is
	//     the deliberate exception: it always forces a Claude-capable backend
	//     regardless of this resolution (resolveCoordinatorBackend) and the old
	//     [hera.worker_budget] one-way Claude→codex fallback for hera worker
	//     spawn was retired in favor of the same shared tier list.
	//   - v15: per-task accounts (add-agent-accounts). A Claude task on an
	//     explicit account spawns with CLAUDE_CONFIG_DIR=<account dir> (the dir
	//     bootstrapped with inherited links and a one-time settings.json copy),
	//     that dir granted in the sandbox, and inherited ANTHROPIC_API_KEY /
	//     ANTHROPIC_AUTH_TOKEN / CLAUDE_CODE_OAUTH_TOKEN stripped; every spawn
	//     drops an inherited CLAUDE_CONFIG_DIR. A Codex task on an explicit
	//     account builds its Argus CODEX_HOME overlay from the account's
	//     codex_home (CODEX_SQLITE_HOME pointed there too), grants that home in
	//     the sandbox, and strips inherited OPENAI_API_KEY / CODEX_API_KEY. The settings.json seed also omits login-bound keys (forceLogin*, aws*, otel helper), inherit entry names match case-insensitively, and account dirs inside ~/.ssh, ~/.argus, ~/.aws, ~/.gnupg, ~/.kube or ~/Library are rejected. An
	//     unknown stored account now refuses to spawn.
	//   - v16: backend behavior is declared once per family in
	//     internal/agent/backends.go (add-antigravity-backend). BuildCmd gains
	//     the antigravity family (`agy`: --prompt-interactive, mapped
	//     permission flags, --model, --conversation resume) and the sandbox
	//     profile's backend grants are generated from the registry, adding
	//     ~/.gemini. Families without a per-launch MCP flag (opencode, agy)
	//     re-run their idempotent global-config registration before each
	//     launch (ungated for agy: the launch proves it's installed), and
	//     pre-create the launching family's sandbox grant dirs (agy gets
	//     ~/.gemini/{antigravity-cli,config,jetski}, never all of ~/.gemini).
	//     A stale supervisor spawns agy as a custom backend.
	//   - v17: BuildCmd gains the cursor family (`cursor-agent`: --trust launch
	//     flag, `-- <prompt>`, --resume, --model, --force/--plan permission
	//     mapping, routing prefix), re-registers Argus in ~/.cursor/mcp.json
	//     before each launch, and grants/pre-creates ~/.cursor/{chats,projects} for cursor
	//     launches only. A stale supervisor spawns cursor-agent as a custom
	//     backend.
	//   - v18: every spawn strips a parent Claude Code session's runtime
	//     markers (internal/claudeenv.ParentSessionMarkers: CLAUDECODE,
	//     CLAUDE_CODE_CHILD_SESSION, ...) from the inherited env for every
	//     backend, and Claude-family spawns export
	//     CLAUDE_CODE_FORCE_SESSION_PERSISTENCE=1 before backend env_vars
	//     (fix-inherited-claude-session-marker). A stale supervisor started
	//     from inside Claude Code keeps spawning agents with transcript saving
	//     off.
	//   - v19: missing Claude transcripts recover with a fresh pinned ID and
	//     original prompt; start RPC responses carry the effective session ID.
	//     Lookup honors backend config-dir mappings and physical worktree paths.
	//     Uncertain inspection preserves the ID and attempts resume.
	//   - v20: BuildCmd reserves ARGUS_SANDBOXED, stripping inherited/configured
	//     values and exporting exactly 1 only after successful sandbox wrapping
	//     across all backends and fresh/resume/recycle launches.
	//   - v21: Claude-family spawns append `--plugin-dir <materialized
	//     argus-bridge mod dir>` when [bridge] is enabled (add-argus-bridge-shadow),
	//     loading a mod that reports session state to the daemon. The mod ships
	//     embedded in the supervisor's own binary, so a stale supervisor spawns
	//     Claude sessions without it (or with an older mod) until restarted. The mod is materialized under
	//     ~/.argus/cache/bridge-mod (the sandbox-writable part of ~/.argus).
	//   - v22: bridge reports carry a per-launch generation and heartbeat state
	//     snapshots; backend usage routing respects the task's account.
	//   - v23: bridge mod pulls and submits idle messages with fenced delivery
	//     receipts and submits throttled non-blocking coordinator nudges.
	//   - v24: bridge mod renders a composable Hera band, toasts arrivals and
	//     answers local inbox/status commands with live band/toast settings.
	//   - v25: bridge band drops context, names the newest unread sender, rolls
	//     up a coordinator's workers, uses theme colors and keeps the last
	//     snapshot flagged offline when the daemon is unreachable.
	//   - v26: bridge mod drops a permission dialog once the engine draws the
	//     call's run-in-background pill and reports the rest as `pending`, which
	//     the daemon shows without scraper corroboration.
	//   - v27: coordinator bridge band shows board unread and newest subject
	//     separately from mail.
	//   - v28: agent sessions support an opt-in child-only unsigned Git policy.
	//   - v29: managed Claude/Codex/OpenCode MCP deadlines exceed the shared
	//     Hera inbox wait cap, with Claude's child environment fallback.
	//   - v30: routing orientation is delivered natively per family instead of
	//     prepended to the first prompt (Codex/opencode/agy/cursor no longer get
	//     a prompt prefix): Pi gets --append-system-prompt, opencode an
	//     `instructions` entry in its inline config, Codex a generated
	//     AGENTS.md in its Argus-only CODEX_HOME overlay (the user's own
	//     AGENTS.md[.override] folded in, no longer linked), and agy an
	//     always-on ~/.gemini/config/rules file written before each launch.
	//     A stale supervisor still prepends the prefix and builds the old overlay.
	// 31: BuildCmd appends ~/.local/bin to the spawned session PATH when absent.
	//     A stale supervisor spawns with the inherited PATH unchanged.
	// 32: quota-aware backend/account routing and ordinary-worker guidance;
	//     explicit default account pins survive task creation and inheritance.
	// 33: hera skills tell coordinators to omit a worker backend unless one of
	//     three concrete needs applies, and to prefer archetype over a
	//     backend-specific model. A stale supervisor serves the older guidance.
	// 34: omp (Oh My Pi) backend family: capture-style sessions, per-launch
	//     MCP via a generated --plugin-dir plugin, skills via a --config
	//     overlay; Argus default permission asks (omp defaults to yolo). A stale
	//     supervisor launches omp as a custom command.
	// 35: sandbox profile allows file-read-metadata on ~/.aws so omp's startup
	//     stat no longer fails with EPERM. A stale supervisor spawns omp with the
	//     old profile and it crashes on launch.
	// 36: the bridge mod reads context categories after throttle selection,
	//     in background single-flight work with a deadline. A stale supervisor
	//     spawns sessions with the older mod, whose measurements carry no
	//     categories.
	// 37: the bridge mod hooks prompt.suggest and reports the engine's suggested
	//     next prompt. A stale supervisor spawns sessions with the older mod,
	//     which never reports a suggestion.
	// 38: the argus-bridge mod reports the Claude composer draft and puts a
	//     handed-back draft into a resumed session's box (kick-timing-keep-place).
	//     A stale supervisor's sessions never report drafts, so the TUI falls
	//     back to its typed-since-submit signal and a kick restores nothing.
	// 39: a recycle's fresh pinned --session-id rides RecycleReq.SessionID into
	//     the supervisor's BuildCmd (fix-recycle-session-id). A stale supervisor
	//     recycles Claude sessions with no --session-id, leaving the task row
	//     without a resumable ID (ctrl+n re-render refuses).
	// 40: BuildCmd exports ARGUS_ARTIFACT_ACCOUNT (the project's artifact home
	//     account) when the agent must publish claude.ai artifacts via Argus,
	//     strips an inherited value, and the injected routing content gains the
	//     argus-artifacts snippet (add-artifact-home-account). A stale
	//     supervisor never exports it, so routed-away tasks keep publishing to
	//     the wrong account. The home account must be Claude-capable (a
	//     codex_home-only entry is skipped), and a stripped inherited value is
	//     logged under [artifacts].
	// 41: the resident agent's launch carries its ask/deny tool rules as an
	//     inline --settings flag and a non-bypass permission mode is forced
	//     (add-resident-agent D6), and its Argus MCP URL is bound to its own task
	//     (?caller=). A stale supervisor spawns the resident without them, so outward actions would not prompt.
	//     The supervisor also rebuilds Task.Kind from the wire (protocol v13);
	//     without it BuildCmd cannot tell the resident from a plain task. The
	//     resident spawn also exports ARGUS_RESIDENT=1 (its Stop hook gates the
	//     resident lookup on it), strips bypass flags with a shell-words parser
	//     and refuses an unparseable command, and carries the widened default
	//     ask list. It launches with --setting-sources project and an inline
	//     --settings carrying its permissions (user deny/ask merged, never user
	//     allow), defaultMode, disableBypassPermissionsMode and its own Stop
	//     coord-hook; the user's CLAUDE.md rides the appended system prompt and
	//     user skills an --add-dir symlink root. It also carries the account's
	//     sandbox block with its Bash auto-approve escapes forced off,
	//     reads user files from the account dir (never an inherited
	//     $CLAUDE_CONFIG_DIR).
	//     The sandbox carry is an allowlist of restrictive keys (no `enabled`
	//     under Argus's own sandbox), the backend command must pass a flag
	//     allowlist (else the resident refuses to start), and its prompt file
	//     and skills root live in a private 0700 ~/.argus/resident-launch
	//     (--allowedTools is refused by that allowlist, not stripped). The
	//     backend command must also be a single line (an unescaped newline
	//     would split off every appended flag in sh).
	// 42: Pi launches register the native Argus MCP server.
	// 43: the injected argus-artifacts routing snippet tells agents to publish
	//     through the daemon's artifact_publish MCP tool and, on an unavailable
	//     home account, to ask the user (publish elsewhere / open / reveal /
	//     park) instead of an external publishing CLI that was never built
	//     (add-argus-artifact-publish). A stale supervisor injects the old
	//     CLI guidance until restarted.
	// 44: standing-team coordination policy and sandbox-gated unattended workers
	//     (add-resident-coordinator): a resident worker launches bypass-active
	//     with question/plan tools disallowed, only under the Argus sandbox, and
	//     its identity is re-evaluated from the DB on every launch/restart. A
	//     stale supervisor launches workers attended, so they stall on prompts;
	//     the client refuses worker launches to a supervisor below 44. The
	//     resident's launch also writes a fresh per-launch MCP identity token
	//     (hash + 0600 --mcp-config file in ~/.argus/resident-launch, never argv
	//     or env) and every non-resident sandbox profile denies reading that
	//     dir; a stale supervisor launches the resident unverified, so the
	//     client refuses resident launches to it too. A worker launch also
	//     hard-denies the resident's outward ask+deny tiers (--disallowedTools).
	// 45: Codex overlay setup keeps app-server-daemon as a real local directory
	//     and repairs stale symlinks before spawn (fix-codex-daemon-state-symlink).
	//     A stale supervisor still links the source daemon state and can fail
	//     every new Codex task at startup.
	// 46: the resident allows ordinary built-ins and non-structural Argus
	//     tools plus reviewed connector reads/drafts (widen-resident-allow-tier).
	//     A stale supervisor retains the old narrow defaults and keeps prompting.
	// 47: Codex receives a process-scoped inline projects-table trust override
	//     for its physical worktree on fresh and resumed launches, gated by
	//     [agents] trust_worktrees. A stale supervisor still shows the folder
	//     trust dialog even with approval/sandbox bypass enabled.
	// 48: dash-leading Pi positional prompts receive a leading newline so the
	//     CLI treats frontmatter and option-like text as messages, not flags.
	// 49: resident connector permission rules expand historical and lowercase
	//     server aliases for both the resident and unattended-worker denials.
	// 50: automatic recovery carries a resume-only launch constraint.
	// 51: resident launches force auto permission mode with native Manual
	// fallback; the shipped allow tier no longer blanket-approves Bash.
	// 52: resident launches install an authenticated PermissionRequest hook
	// that defers exact calls to the human board without blocking the session.
	// 53: resident Claude launches seed folder trust in the launched account
	// for the resident work dir and its --add-dir skills roots. A stale
	// supervisor launches the resident without it and may stop at a trust
	// dialog after an account switch.
	// 54: fresh Codex launches register an inline SessionStart hook that
	// reports the thread ID at launch. A stale supervisor launches without it,
	// so a supervisor restart can still lose that session's ID.
	// 55: new sessions receive structured board-decision guidance in the
	// materialized Hera builtin skill (add-board-decision-page).
	// 56: new sessions receive FYI comment/dismissal and durable receipt
	// recovery guidance in the Hera builtin skill (add-decide-fyi-and-phone).
	// 57: coordinator spawn/reclaim and the materialized Hera skill require
	// addressing typed annotations and recovering full decision/FYI receipts.
	// 58: new sessions receive action/todo board guidance, explicit trigger
	// readiness and Done/Dropped semantics in the materialized Hera skills.
	// 59: injected Hera guidance reserves deferred_at for human deferral and
	//     names non-blocking future steps later (add-board-deferral).
	// 60: the codex KnownModels list gained gpt-6.2-sol and gpt-6.2-astra, so a
	// task or profile naming a GPT-6.2 model now receives its --model flag.
	// 61: git.agent_commit_signing = "agent-key" exports commit.gpgsign=true,
	// gpg.format=ssh, the agent key's public half and gpg.ssh.program=<argus>
	// (add-agent-signing-key). A stale supervisor fails config validation on
	// agent-key, so its FileLoader warns and drops the WHOLE config.toml
	// overlay, launching with the inherit policy (personal-key prompts) and
	// every other config.toml setting ignored until it is restarted.
	// 62: a present-but-rejected config.toml makes agent commit signing fail
	// closed: sessions route signing through the argus helper and receive
	// ARGUS_GIT_SIGN_CONFIG_ERROR (the load error) instead of the default
	// inherit policy; an inherited copy of that variable is always stripped
	// (fail-closed-signing-on-bad-config).
	// 63: the codex KnownModels list narrowed to gpt-6.2-sol and gpt-6.2-astra,
	// so a task, profile or schedule naming any older Codex id no longer
	// receives a --model flag (tasks fall through to the default; explicit
	// create and schedule validation reject it).
	// 64: fresh Pi launches default to Sonnet and only explicitly selected
	// Ollama models block on local warmup (default-pi-to-sonnet).
	// 65: new sessions receive Hera skill guidance for started board todos
	// and coordinator follow-through (add-board-todo-start).
	// 66: new sessions receive argus-handoff instructions for choosing
	// the follow-up task's backend (allow-argus-handoff-specify-backend).
	// 67: materialized Hera skills guide coordinators to track team work as
	// board Tasks and reserve board Todos for Aaron-owned stories.
	// 68: new sessions receive the argus-artifact builtin and routing guidance
	// for saving HTML to the current task (add-argus-artifact-skill).
	// 69: signing-key public lookups use service-account-only authentication
	// and carry the safe cause of a lookup failure into the helper.
	// 70: signing lookups omit competing 1Password authentication settings.
	// 71: materialized argus-handoff instructions no longer prescribe skills.
	// 72: argus-handoff uses the current global default unless explicitly overridden.
	// 73: spawned sessions export TAKK_PLUGIN_DISABLED=1 and Claude launches disable the standalone Takk plugin through inline enabledPlugins settings.
	// 74: spawn-time routing skips signed-out and duplicate-login Claude
	// accounts and ranks unreadable ones last (fix-unreadable-account-routing).
	// 75: Claude launches carry the Chrome redirect PreToolUse hook in their
	// inline settings (add-chrome-redirect-hook).
	// 76: Claude launches load the argus-hint mod beside argus-bridge and every
	// task launch exports ARGUS_BOARD_HINT (add-board-hint).
	// 77: Claude and Codex launches tag their MCP URL with ?agent=<task id>
	// (finish-board-hint).
	// 78: PTY-owner Pi quota routing and transcript-owned resume models.
	// 79: launch reuses the agent signing public key with a background refresh.
	// 80: antigravity bypass-active also sets toolPermission=always-proceed via --settings.
	// 81: antigravity curated KnownModels; an explicit agy model outside it falls open at launch.
	// 82: materialized Hera skills describe the Markdown Decide renders in board bodies.
	// 83: the materialized Hera skill explains sent-back board actions.
	// 84: Codex launches accept GPT-6.3 Astra as a curated model.
	// 85: the materialized Hera skill covers sent-back board todos.
	SupervisorSpawnSurface = 85

	// SupervisorStreamSurface names the observable behavior of the live-session
	// stream core.
	//
	// History:
	//   - v1: initial declaration (reduce-supervisor-skew-blast-radius, Layer 1).
	//   - v2: the PTY session answers startup OSC 10/11 color queries before a
	//     renderer attaches, so Codex can highlight its composer immediately.
	//   - v3: rerender and coordinator recycle carry the live MCP port through
	//     the supervisor RPC so their replacement sessions keep Argus tools.
	//   - v4: sessionCore.StartSession now sets StartResp.Ambiguous when the
	//     runner's own Start call (itself a second RPC hop to the supervisor
	//     in P4 supervisor mode) failed with agent.ErrStartAmbiguous, so the
	//     distinction survives across that hop instead of being flattened
	//     into a plain error string (fix-ambiguous-start-timeout-unwind). A
	//     stale supervisor built before this change never sets the field, so
	//     a daemon on the new build talking to an old supervisor silently
	//     loses the distinction again until the supervisor is bounced.
	//   - v5: Runner.Start(resume) on a Claude backend stops the Claude Code
	//     background session holding the task's own conversation before
	//     launching, so a resume no longer dies on Claude's "session is
	//     running in the background" guard (reap-background-session-on-resume).
	//     A stale supervisor lacks the pre-launch reap, so the resume still
	//     fails there until the supervisor is bounced.
	//   - v6: the Claude background-session reap (Runner.Stop's orphan reap and
	//     the pre-resume reap) runs `claude agents`/`claude stop` under the
	//     session's own CLAUDE_CONFIG_DIR, since Claude scopes that registry per
	//     config dir (add-agent-accounts). A stale supervisor reaps only the
	//     default account's registry, missing explicit-account orphans.
	//   - v7: a full stop (Runner.Stop / StopSession with the zero
	//     agent.StopTree scope) signals the agent's whole process group
	//     (SIGTERM, then SIGKILL after a grace period) instead of only its
	//     PID, so the agent's stdio MCP servers die with it; kick, recycle and
	//     StopSession with StopAgentOnly keep the PID-only signal so a bounced
	//     agent's background processes survive (stop-finished-task-sessions).
	//     A stale supervisor still stops the PID alone for every stop.
	//   - v8: rerender kicks defer until the recorded Claude transcript exists.
	//     Exact lookup checks logical/physical paths and fails closed on errors.
	//     Explicit revive opts into fresh recovery and returns the replacement ID.
	//   - v9: transcript-guarded width repairs use StopRerender and
	//     KickWidthRerender for three-second PID-only escalation; ordinary
	//     switch/revive kicks remain non-escalating.
	//   - v10: escalated width repairs reap captured descendants, including
	//     setsid helpers; cooperative exits preserve background processes.
	//   - v11: escalation preserves shared Claude daemons and their hosted
	//     subtrees; unknown argv cannot establish cleanup ownership.
	//   - v12: WriteInput/Resize wait (bounded) for an in-flight start or queued
	//     kick-restart to publish its session instead of "session not found".
	//   - v13: a stream attaching to a live session discards (by owner identity) the previous
	//     incarnation's cached ExitInfo, so a kick/recycle's stale
	//     PendingRestart=true entry can no longer be served as the replacement's
	//     exit (which skipped the daemon's status flip).
	//   - v14: SessionStatus/ListSessions expose the immutable bridge launch
	//     generation so a resumed transcript cannot inherit old authority.
	//   - v15: GetExitInfo answers StreamLost=true (never a zero, clean-looking
	//     ExitInfo) when it has no recorded exit for the reader, and
	//     SessionStatus surfaces a failed supervisor probe as an error instead
	//     of Alive=false — a post-restart probe can no longer manufacture a
	//     clean exit that completes a live coordinator.
	//   - v16: Session.Resize records each PTY size change in the append-only
	//     <task>.sizes index (log-offset, cols, rows) beside the session log, and
	//     the log is truncated together with it at session start
	//     (add-session-width-index). A supervisor that predates this writes no
	//     index and the replay falls back to a single width. No wire change.
	// v17: restart/kick preflight consults authoritative resident-worker identity.
	// v18: supervisor shutdown records live tasks; resume-only launches refuse
	// missing conversations instead of replaying the original prompt.
	// v19: resident PTY startup output best-effort logs fallback notices once
	// to the supervisor log within 64 KiB/60s, preserving ANSI/UTF-8 boundaries.
	// v20: full session stops also snapshot and clean detached task browsers.
	// v21: StopSettledSession arbitrates a voice stop against starting and
	// restarting the target session under the runner lock. Retirement clears
	// stop bookkeeping before the next session can own that task ID.
	// v22: AttachableSession checks owner-side retirement and replacement
	// state before reuse. External starts cannot take a queued restart's slot.
	// PID-scoped width repairs verify the process when claiming a restart.
	// v23: exit records, stream attachment, resize, and width-repair stops
	// carry the producing or targeted PID across each owner boundary.
	// v24: scoped exit lookups retain managed restart chains, and full-tree
	// Hera reclaim stops verify the retiring PID at the owner.
	// v25: session listings preserve pending restarts during prelaunch, and
	// PID-scoped tree stops avoid worktree-wide detached process cleanup.
	// v26: session listings and status retain ordinary launch reservations.
	// v27: owner snapshots identify managed predecessors and report failed
	// launches as retired while admission stays closed through finalization.
	// v28: a queued managed restart identifies its predecessor before the
	// retiring session's exit callback publishes its receipt.
	// v29: slot observations and exit baselines are captured together.
	// v30: live agents sign through the supervisor's memory-only signer.
	// v31: the signer uses the corrected service-account environment shared
	// with public-key lookups on the spawn surface.
	SupervisorStreamSurface = 31
)

// SurfaceVersion is a supervisor's declared executed-surface identity: the pair
// of component versions it reports over Hello.
//
// The zero value means "not reported" — a pre-v6 supervisor omits both fields,
// so they decode as 0. That is the additive-protocol feature-detect, and it maps
// to SurfaceUnknown, never to stale (same treatment an empty BinaryHash gets).
type SurfaceVersion struct {
	Spawn  int
	Stream int
}

// CurrentSupervisorSurface is the surface version THIS binary implements.
func CurrentSupervisorSurface() SurfaceVersion {
	return SurfaceVersion{Spawn: SupervisorSpawnSurface, Stream: SupervisorStreamSurface}
}

// Known reports whether a surface version was reported at all. A supervisor
// speaking a protocol older than v6 reports the zero value.
func (v SurfaceVersion) Known() bool { return v.Spawn != 0 || v.Stream != 0 }

// String renders a surface version for logs and the doctor table.
func (v SurfaceVersion) String() string {
	if !v.Known() {
		return "unknown"
	}
	return fmt.Sprintf("spawn=%d stream=%d", v.Spawn, v.Stream)
}

// SurfaceSkew is the tiered supervisor-coherence verdict.
type SurfaceSkew int

const (
	// SurfaceCoherent: the supervisor runs the same executed surface as this
	// build. Its binary hash may well differ — that is the ~90% case this whole
	// mechanism exists to stop reporting as skew.
	SurfaceCoherent SurfaceSkew = iota
	// SurfaceUnknown: the supervisor reports no surface version (pre-v6). Present
	// but unidentifiable — NEVER treated as stale on that basis alone.
	SurfaceUnknown
	// SurfaceSpawnStale: only the spawn component differs. Running agents are
	// untouched; sessions started from now on use the previous build's spawn
	// configuration.
	SurfaceSpawnStale
	// SurfaceStreamStale: the stream component differs (possibly along with
	// spawn). Live sessions are affected — the only tier that justifies
	// interrupting agents.
	SurfaceStreamStale
	// SurfaceLegacyStale: a supervisor too old to report a surface version at
	// all, whose whole-binary hash nonetheless differs from this build's.
	//
	// The MISSING surface version is never itself evidence of staleness — that is
	// the additive-protocol feature-detect. But the hash remains the fallback
	// signal for a pre-v6 supervisor, exactly as it was before surface versions
	// existed, so a genuine skew in the one-release transition window is not
	// silently dropped. The tier is unknowable here, so it is treated as the
	// stricter one.
	SurfaceLegacyStale
)

// Stale reports whether a verdict means the supervisor is genuinely behind.
// Unknown is deliberately NOT stale.
func (s SurfaceSkew) Stale() bool {
	return s == SurfaceSpawnStale || s == SurfaceStreamStale || s == SurfaceLegacyStale
}

// AffectsLiveSessions reports whether a verdict means running agents are on
// affected code — the only condition under which interrupting them is warranted.
func (s SurfaceSkew) AffectsLiveSessions() bool {
	return s == SurfaceStreamStale || s == SurfaceLegacyStale
}

// String returns a short label for logs.
func (s SurfaceSkew) String() string {
	switch s {
	case SurfaceCoherent:
		return "coherent"
	case SurfaceUnknown:
		return "unknown"
	case SurfaceSpawnStale:
		return "spawn-stale"
	case SurfaceStreamStale:
		return "stream-stale"
	case SurfaceLegacyStale:
		return "legacy-stale"
	default:
		return fmt.Sprintf("surfaceskew(%d)", int(s))
	}
}

// Consequence renders what a verdict COSTS, in the operator's terms. This is the
// point of tiering: the verdict has to say whether interrupting agents is
// warranted, so nobody has to reverse-engineer a diff mid-incident.
func (s SurfaceSkew) Consequence() string {
	switch s {
	case SurfaceSpawnStale:
		return "running agents are unaffected; newly started sessions will use the previous build's spawn config — restart when convenient"
	case SurfaceStreamStale:
		return "live sessions are affected — a supervisor restart is warranted, and it interrupts every running agent"
	case SurfaceLegacyStale:
		return "supervisor predates surface-version reporting and its binary differs — the tier is unknowable, so it is treated as if live sessions are affected"
	case SurfaceUnknown:
		return "supervisor surface version unknown (older protocol) — reported as unknown, never stale"
	default:
		return "supervisor runs the same executed surface as this build"
	}
}

// Headline is Consequence compressed to a single short clause, for surfaces too
// narrow for the full sentence (the skew modal's 72-column body).
func (s SurfaceSkew) Headline() string {
	switch s {
	case SurfaceSpawnStale:
		return "spawn config only — running agents are unaffected"
	case SurfaceStreamStale:
		return "live sessions are affected"
	case SurfaceLegacyStale:
		return "older protocol — extent unknown, assume live sessions"
	case SurfaceUnknown:
		return "surface version unknown"
	default:
		return "same executed surface"
	}
}

// CompareSupervisorSurface classifies a supervisor's reported surface against
// this build's. Stream outranks spawn: when both differ the verdict is
// stream-stale, because that is the strictly larger consequence.
func CompareSupervisorSurface(reported SurfaceVersion) SurfaceSkew {
	if !reported.Known() {
		return SurfaceUnknown
	}
	cur := CurrentSupervisorSurface()
	switch {
	case reported.Stream != cur.Stream:
		return SurfaceStreamStale
	case reported.Spawn != cur.Spawn:
		return SurfaceSpawnStale
	default:
		return SurfaceCoherent
	}
}

// SupervisorSpawnPaths declares every source file whose content the supervisor
// reads when it CONSTRUCTS a session. Repo-relative, slash-separated.
//
// The manifest is a declaration, not a derivation: nothing computes it, and
// keeping it honest is the same judgment ProtocolVersion already asks for. When
// new supervisor-resident code lands in a file not listed here, ADD IT — an
// omission from this list is exactly the silent false-negative the surface
// version is guarded against.
var SupervisorSpawnPaths = []string{
	"internal/agent/unattended.go",                                   // authoritative resident-worker launch gate
	"internal/db/resident_hera.go",                                   // worker identity includes live standing-team membership
	"internal/agent/agent.go",                                        // BuildCmd: argv, env, dir, cache-dir redirection
	"internal/agent/routing.go",                                      // shared backend/account routing used by ResolveBackend
	"internal/backendtier/choice.go",                                 // account-aware tier choice
	"internal/agent/launch_routing.go",                               // PTY owner's quota policy and OAuth launch gate
	"internal/config/launch_routing.go",                              // opt-in launch policies
	"internal/db/launch_routing.go",                                  // durable owner decisions and bounded quota handoff
	"internal/launchrouting/evaluate.go",                             // exact-target eligibility
	"internal/launchrouting/legacy.go",                               // compatibility ranking
	"internal/launchrouting/snapshot.go",                             // timestamped usage and auth snapshots
	"internal/agent/git_policy.go",                                   // child-only Git signing policy
	"internal/config/git.go",                                         // Git policy schema and validation
	"internal/gitsign/refs.go",                                       // PublicKeyRef: the agent key's public-field reference
	"internal/agent/backends.go",                                     // backend family registry BuildCmd dispatches on
	"internal/agent/codextrust.go",                                   // process-scoped Codex worktree trust flag
	"internal/config/agenttrust.go",                                  // shared trust switch/default used by launches
	"internal/mcplimits/limits.go",                                   // shared inbox cap and derived MCP client deadline
	"internal/agent/bridge_mod.go",                                   // --plugin-dir bridge mod materialization seam BuildCmd calls
	"internal/bridgemod/bridgemod.go",                                // embedded argus-bridge mod + content-addressed materialization
	"internal/bridgemod/mod/argus-bridge/.claude-plugin/plugin.json", // the mod the spawned session loads
	"internal/bridgemod/mod/argus-bridge/hooks/hooks.json",
	"internal/bridgemod/mod/argus-bridge/hooks/delivery.ts",
	"internal/bridgemod/mod/argus-bridge/hooks/draft.ts",
	"internal/bridgemod/mod/argus-bridge/hooks/measure.ts",
	"internal/bridgemod/mod/argus-bridge/hooks/register.ts",
	"internal/bridgemod/mod/argus-bridge/hooks/reporter.ts",
	"internal/bridgemod/mod/argus-bridge/hooks/tracker.ts",
	"internal/bridgemod/mod/argus-bridge/hooks/ui.tsx",
	"internal/bridgemod/mod/argus-bridge/types/index.d.ts",
	"internal/bridgemod/mod/argus-hint/.claude-plugin/plugin.json", // the board hint mod, materialized beside it
	"internal/bridgemod/mod/argus-hint/hooks/hint.ts",
	"internal/bridgemod/mod/argus-hint/hooks/hooks.json",
	"internal/bridgemod/mod/argus-hint/hooks/register.ts",
	"internal/backendkind/backendkind.go",         // command → family classification
	"internal/inject/antigravity/antigravity.go",  // agy global config BuildCmd refreshes before launch
	"internal/inject/atomicfile/atomicfile.go",    // atomic writer the global-config injectors use
	"internal/inject/claudelock.go",               // Claude config lock held by resident trust seeding
	"internal/inject/claudetrust.go",              // resident launch folder-trust writer
	"internal/inject/opencode/opencode.go",        // opencode global config BuildCmd refreshes before launch
	"internal/agent/claudetrust.go",               // resident launch folder trust (account config path)
	"internal/agent/claudeaccount.go",             // per-task account dir bootstrap, env hygiene, sandbox grant
	"internal/agent/resident_approval.go",         // private per-launch approval hook material and command
	"internal/claudeenv/claudeenv.go",             // parent-session marker denylist + persistence flag BuildCmd applies
	"internal/agent/codexaccount.go",              // per-task Codex home, env hygiene, sandbox grant
	"internal/config/accounts.go",                 // account → config dir resolution BuildCmd reads
	"internal/config/resident.go",                 // resident allow/ask/deny defaults BuildCmd turns into --settings
	"internal/agent/chrome_hook.go",               // Chrome redirect PreToolUse hook BuildCmd injects
	"internal/config/chrome.go",                   // [chrome] redirect switch BuildCmd reads
	"internal/config/board.go",                    // [board] plugin suppression and hint thresholds BuildCmd reads
	"internal/db/resident.go",                     // ResidentWorkDir BuildCmd checks for the resident
	"internal/model/task.go",                      // Task.IsResident, the gate on every resident spawn flag
	"internal/agent/nonclaude_context.go",         // OpenCode child-only skills config content
	"internal/agent/omp.go",                       // omp MCP plugin + skills overlay materialization, permission flags
	"internal/agent/cachedir.go",                  // content-addressed ~/.argus/cache materialization omp launches use
	"internal/agent/prelaunch.go",                 // backend prelaunch (pi/ollama) run before the fork
	"internal/agent/pi_launch.go",                 // Pi model selection for argv and prelaunch
	"internal/ollama/ollama.go",                   // local daemon probe/start and model preload
	"internal/agent/routing_prompt.go",            // --append-system-prompt-file routing injection
	"internal/agent/sandbox.go",                   // the sandbox-exec wrapper the command is wrapped in
	"internal/agent/spawnpath.go",                 // ~/.local/bin PATH guarantee BuildCmd applies
	"internal/agent/secret.go",                    // point-of-use secret resolution inside BuildCmd
	"internal/agent/secretregistry.go",            // the resolver registry BuildCmd resolves through
	"internal/agent/signing_secret.go",            // service-account policy for signing fields
	"internal/skills/builtin.go",                  // builtin skills materialized at spawn time
	"internal/skills/builtin/hera/SKILL.md",       // bridge delivery instructions materialized for Hera agents
	"internal/skills/skills.go",                   // --add-dir skill provisioning
	"internal/routing/builtin/argus-artifacts.md", // artifact publishing guidance injected at spawn
	"internal/skills/builtin/argus-handoff/SKILL.md",
	"internal/skills/builtin/argus-artifact/SKILL.md",
}

// SupervisorStreamPaths declares every source file whose content the supervisor
// reads while SERVING a live session. Repo-relative, slash-separated.
//
// See SupervisorSpawnPaths for the honesty contract. runner.go lives here rather
// than in the spawn set even though Runner.Start calls BuildCmd: it also owns the
// live session map, the pendingRestart bookkeeping, and Stop/StopAll, so a change
// to it is far more likely to reach a running agent than not. Classifying an
// ambiguous file as STREAM is the safe direction.
var SupervisorStreamPaths = []string{
	"internal/agent/browsercleanup.go",        // detached browser cleanup on full stop
	"internal/browserproc/browser.go",         // ownership inspection and verified browser signals
	"internal/daemon/bounce.go",               // supervisor shutdown liveness snapshot writer
	"internal/daemon/types.go",                // resume-only launch constraint and typed refusal
	"internal/agent/bridge.go",                // per-launch bridge identity read through SessionStatus
	"internal/agent/rerender_tree.go",         // identity-scoped descendants on repair escalation
	"internal/agent/width_rerender.go",        // opt-in bounded width repair
	"internal/claudesession/claudesession.go", // exact transcript path inspection
	"internal/agent/resume.go",                // transcript availability gate before kick/stop
	"internal/agent/bgsessionreap.go",         // Claude background-session reap on Stop and before resume
	"internal/agent/ringbuffer.go",            // the ring the sole readLoop tees into
	"internal/claudeagents/claudeagents.go",   // `claude agents`/`claude stop` under the session's config dir
	"internal/agent/runner.go",                // live session map, pendingRestart, Stop/StopAll, KickRerender
	"internal/agent/iface.go",                 // owner-side attachability dispatch
	"internal/agent/errors.go",                // typed stop refusal sent across the R/S boundary
	"internal/agent/session.go",               // the single readLoop: PTY read → ring + writers, session log
	"internal/agent/resident_auto.go",         // resident native permission fallback diagnostics
	"internal/agent/terminal_color.go",        // PTY startup OSC color-query replies and duplicate filtering
	"internal/agent/sessionsize.go",           // the PTY-size sidecar session.go writes on resize
	"internal/daemon/sessioncore.go",          // the R/S handlers both daemon and supervisor mount
	"internal/daemon/supervisor.go",           // the supervisor process itself: Hello, exit caching, serve loop
	"internal/daemon/git_signer.go",           // authenticated signing RPC and signer lifetime
	"internal/gitsign/gitsign.go",             // SSHSIG wire construction and signing
	"internal/gitsign/keyholder.go",           // lazy, single-flight private-key holder
}

// SpawnSurfaceDigest and StreamSurfaceDigest are the recorded SHA-256 of each
// manifest's file contents AS OF the surface-component values above.
//
// They exist so that touching supervisor-resident code cannot be SILENT. The
// guard test recomputes them and fails when they drift, which forces the author
// to make the judgment call explicitly: bump the component (the change is
// observable), or re-record the digest alone (the change is not — a comment, a
// rename, a pure refactor).
//
// Honest about what this does and does not catch: it makes OMISSION mechanical
// to detect, which is design D3's stated goal. It cannot stop a deliberate wrong
// call — re-recording a digest without bumping a genuinely-observable change
// yields a false negative — and no in-tree check can, since any recorded value
// is itself editable. That residual risk is why the bumping rule above says to
// bump STREAM when in doubt, and why doctor keeps both binary hashes visible.
//
// To re-record after an intentional change: run the guard test; its failure
// message prints the computed digest to paste back here.
const (
	SpawnSurfaceDigest  = "cfb2e6df8339dfd6adc4d058b099843c343eeffdf6f77a84e455a1c5bbcd0835"
	StreamSurfaceDigest = "339df9f0e3c2ae9b0af2cac93a020f21522a951b75660ad09df0d3ba8f9941b0"
)

// SurfaceDigest computes the SHA-256 over the declared manifest's file contents,
// resolved against root. Path names and lengths are folded in alongside the
// bytes, so a rename or a move of content between two declared files also
// changes the digest.
//
// Test-time only by design: D3 rules out computing a fingerprint at build time on
// the real deploy path, so this never runs in a shipped process — it defines what
// "the declared surface content" MEANS for the guard test.
func SurfaceDigest(root string, paths []string) (string, error) {
	sorted := append([]string(nil), paths...)
	sort.Strings(sorted)

	h := sha256.New()
	for _, p := range sorted {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p))) //nolint:gosec // p comes from a compile-time manifest
		if err != nil {
			return "", fmt.Errorf("surface digest: %s: %w", p, err)
		}
		// hash.Hash's Write never returns an error, so neither can Fprintf here.
		fmt.Fprintf(h, "%s\n%d\n", p, len(b)) //nolint:errcheck // hash.Hash.Write never errors
		h.Write(b)                            //nolint:errcheck // hash.Hash.Write never errors
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
