## Context

New users arrive via `go install` and the README. Prerequisite failures (a missing CLI, a CLI that is not signed in) are best fixed in a real terminal before any daemon exists, so the first slice is a terminal command. Later slices add steps; the engine must not need rework for them.

## Goals / Non-Goals

**Goals:**

- A tryable, Argus-looking wizard shell with one useful step (prerequisites) and a safe, idempotent Finish.
- An engine in which later steps are just new `Step` values.
- A legend that cannot disagree with the keys handled.

**Non-Goals:**

- Everything on the proposal's "Later slices" list.
- Installing or changing anything on the machine. W1 only observes.
- A TUI-embedded wizard or first-launch trigger (W6).

## Decisions

- **D1: the engine is pure.** `Run(ctx, steps, ui, deps)` walks applicable steps; a step returns `Next`, `Back` or `Quit`. `Deps` holds the side effects (prerequisite runner, state store) so every step runs against fakes. A scripted `FakeUI` rejects any action that is not one of the screen's declared bindings, so a step cannot be tested through a key its real legend does not offer.
- **D2: bindings are data.** A screen carries `[]Binding{Keys, Display, Label, Action}`. The renderer draws the legend from that list and dispatches keys from the same list. Aliases (for example `ctrl+c` on the quit binding) live inside a listed binding, so every handled key appears in the legend. When a page overflows, the renderer adds a `↑/↓ scroll` binding itself.
- **D3: a blocked Prerequisites screen does not offer Next.** Any `fail` result blocks; the `enter next` binding is simply absent, so the legend stays honest. Optional backends already report `warn`, not `fail`, in `internal/prereq`. Finish re-checks defensively and refuses if a failure got through.
- **D4: one state write.** Finish writes `onboarding.completed_version` through a `Store`; quitting writes nothing. The CLI opens the database lazily on that first write, so quitting leaves `~/.argus` untouched.
- **D5: the renderer owns the terminal.** The engine runs on its own goroutine and talks to tview only through queued updates; a screen that fails to start (no tty) ends the run with the error instead of hanging.
- **D6: `--check` reuses `argus doctor`'s printer.** Same checks, same text, exit 1 on a required failure.

## Risks / Trade-offs

- [Any `fail` blocks, which is stricter than the later "platform, git, or no usable backend" rule] → Matches W1's "required failures block Next"; the later slices refine which checks are required.
- [The renderer is tested on a SimulationScreen, not a real terminal] → The try-it recipe in the PR covers the real terminal by hand.
