## Context

This change starts from refreshed `origin/master` at `acdae4ebd`, which includes `3ab52d7a1` (Pi subscription quota routing). Backend/account tier selection runs before Pi's within-backend model and credential policy. The checkout still carries `fix-backend-usage-routing`. Its two strategies are already in code, but its pending spec says weekly-only, config-file-only, and uses earlier headroom fallbacks. Later code and base specs already use both Claude windows and updated headroom fallbacks.

## Goals and non-goals

- Use existing account-specific quota observations to spend the quota that expires first while the tier has room.
- Keep explicit and inherited account pins, project account precedence, explicit backend restrictions, and the Claude-only automatic coordinator constraint.
- **Resident account ordering** is out of scope, including the resident's trailing `auto` behavior. It follows the resident's own list and policy.
- **Remote TUI routing strategy editing**, **web routing strategy editing**, and **macOS routing strategy editing** are named follow-ups. All three surfaces consume the daemon's routing results in this change.
- Named Codex probes, new probes or probe cadence, Pi subscription-policy changes, and live-session quota enforcement are outside this change.

## Decisions

### Use weekly reset for order and the fullest valid window for eligibility

Recommend carrying two independent values to the ranker. `usagebudget.SelectReading` projects the fullest valid Claude window into the top-level percentage, reset and timestamp, but retains `FiveHour` and `SevenDay`. `backendtier.Usage` relays both over daemon RPC. `timesOf` keeps the percentages and resets for recall but drops window identity, and `recallReading` returns only a percentage and age. Carry the weekly identity and timestamp through both the live and last-known paths. Recheck each window at decision time, including snapshots cached in the TUI. Keep the original measurement age when recalling within the existing six-hour bound. Use the measurement timestamp associated with the limiting window for the burst penalty, retaining the conservative penalty if that timestamp is unavailable. A fuller five-hour window can block a tier but its reset never sets weekly order.

For default Codex the rollout parser already identifies weekly by duration (10,080 minutes); it currently ignores five-hour data. Retain any 300-minute window from those same events for the new strategy's threshold check and expire the two independently. Keep the existing legacy percentage projection and Pi's own quota inputs. The optional PTY parser currently takes the highest percentage and first reset independently. Use its aggregate for the threshold when valid and treat weekly reset as unknown unless the parser can attribute a timestamp to a labeled weekly window. Keep depleted readings at 100% under the existing hold. Do not treat a missing or zero rollout timestamp as a real reset, or borrow a reset from another window or account.

### Rank eligible accounts by exact reset, then use headroom

Recommend the following order within the existing candidate scope.

1. Known usage below threshold with a valid future weekly reset. Compare absolute reset instants. At exactly equal instants use the most remaining room under each tier's threshold, then config order. A near-tie still goes to the earlier reset. A time tolerance would sometimes route quota that expires later and creates another cutoff to explain.
2. Known usage below threshold without a usable weekly reset. Pick the most room, then config order. A five-hour-only reading belongs here. A weekly reset at or before the decision instant expires that window's usage too. Re-evaluate with any valid remaining window. With none, usage is unknown until a qualifying observation arrives. Do not project the old reset into next week or infer 0%.
3. No usable reading on a tier without an unhealthy flag. Named Codex accounts and `probe = "none"` belong here. Pick the fewest recent spawns, then config order. Missing telemetry permits fallback without conferring top rank. Signed-out and duplicate Claude accounts remain excluded. An unreadable Claude account with a usable last-known reading can qualify on that reading; without one it remains a last resort only if no tier was quota-blocked.

### Stop automatic selection when all permitted routes are quota-blocked

Recommend an explicit quota-blocked outcome when at least one otherwise eligible tier is blocked by quota and no tier qualifies through the existing search scopes. Try the existing cross-backend search after a constrained project backend when allowed, and use a healthy unknown or uncapped tier if available. The current headroom least-used fallback can admit a request that already crossed the configured buffer. Merely returning an empty choice would also be unsafe because `resolveTaskChoiceWith` can silently use the concrete default. Propagate the quota outcome through preview and creation so a matching exhausted tier cannot re-enter through that fallback. Missing or inapplicable tier configuration retains the existing default behavior. Explicit account pins still override automatic account selection.

Use the existing launch preview projection to show the reason and a 422 creation response for a quota-blocked REST launch. Local and remote TUI, web and macOS task forms should surface that state or creation message. A rejection must precede persistent task, worktree, and session creation. It must not reserve a slot.

### Use existing reservations for the cutoff

Recommend retaining the atomic resolve-and-reserve path and its 5-point placeholder, 5-minute settlement rule, and 30-minute backstop. Rank by weekly timestamp after eligibility, so several spawns can deliberately use one account while it has room. Keep the cutoff at `measured usage + pending points >= threshold_pct`. Also decline a measured tier if the next 5-point reservation would bring its estimate to 100% or above, including when configured threshold is 100. This uses the existing placeholder for a bounded guard without adding a tuning setting or changing the other strategies. A failed launch releases its reservation and a preview never reserves.

The ledger only approximates unmeasured startup usage and is process-local. Multiple busy live agents or outside clients can consume the remaining buffer between readings, or after placeholders settle or expire. New-session routing cannot stop already-running agents or guarantee an account stays below 100%. Use the existing refresh path, keep the buffer and the prospective guard, and show concise decision reasons in launch diagnostics. A live-session cap or a switch to another account mid-session would require a separate design.

### Expose the strategy as an opt-in setting

Recommend `strategy = "soonest_reset"` under `[backend_routing]` in `config.toml`, with `ordered` as the default and `headroom` unchanged. Add **Soonest weekly reset** to local TUI Settings alongside **Ordered** and **Most headroom** in Backend Tiers. Settings persists the strategy in the DB independently of tier-list storage. An explicit TOML strategy wins and locks only the strategy control. The effective value applies to the next automatic selection without a restart. The Settings mutation must reject invalid values. An unrecognized TOML value still logs once and uses ordered.

Treat the pending `fix-backend-usage-routing` delta as the predecessor for `ordered` and `headroom`; this change extends the same key. Coordinate before either overlapping spec is archived. Keep the base spec's later Claude dual-window and headroom rules, scope the predecessor's config-file-only statement to its original rollout, and reconcile the shared strategy requirement with this change's effective values and precedence. The predecessor's unrelated probe improvements stay with that change.

Use the same reset ranker for local and daemon resolution, including preview, in every `launch_routing.legacy_mode`. The shadow/unified comparison added with Pi only compares existing ordered/headroom semantics. Bypass that compatibility comparison for the new strategy so a legacy ranker cannot silently substitute an older result. Pi model/credential evaluation continues after backend/account choice.

## Risks and tradeoffs

- A first-run or expired snapshot may favor an account with a usable reading. A healthy unknown can still receive work when measured candidates are unavailable.
- Quota-blocked routing can delay automatic starts when all observed accounts are near their limits. An eligible explicitly configured overflow tier can preserve automatic starts.
- Time comparison uses a single decision instant. Reset timestamps remain only as reliable as provider observations, and expired data cannot manufacture headroom.

## Migration plan

Existing setups keep the configured strategy and default. Opt in through the TOML key or local Backend Tiers Settings. To roll back, select the previous strategy at its governing source. Removing a TOML override exposes the stored Settings value, or ordered if none is stored. No task data or historical quota needs migration.

## Open questions

None beyond approval of the proposed behavior.
