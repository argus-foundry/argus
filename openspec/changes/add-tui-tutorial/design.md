## Context

The App already routes every key through `keymap.Resolve` and already observes the needed state changes: task refresh results, the events bus (task.created, task.updated, session events), Hera model rebuilds, and board snapshots. The tutorial adds observers, not new behavior. No key handler changes because of the tutorial.

## Goals / Non-Goals

**Goals:**

- Teach by doing, with real agents, on throwaway code.
- Rebinds are reflected in every instruction.
- The tutorial can be resumed, skipped, and cleaned up.

**Non-Goals:**

- Web or macOS tutorials (named follow-ups).
- Simulated agents. Real work is the requirement; cost is controlled by model choice.
- Teaching every key. The lessons cover the core loop, and the palette lesson teaches how to find the rest.

## Decisions

- **D1: an observer, not a modal.** The coach strip is a non-focusable box drawn under the page content and above the status bar. Taking focus would teach the wrong muscle memory and fight the real handlers. Coach controls live in the palette, so the tutorial claims no global key.
- **D2: goals are predicates over a small event struct**, published by the App from existing hooks: `{Kind, TaskID, Project, Status, Tab, RoleCount, BoardItemState}`. The engine is pure and fully table-tested; the App adapter has smoke tests.
- **D3: lesson content is an embedded TOML file** with step text, goal kind and parameters, and hint text. Goal kinds are a closed Go enum, so content cannot ask for a goal the engine cannot detect. A content test validates every step's goal kind, every `{key:...}` reference against the keymap, and every prefilled prompt.
- **D4: prefilled prompts tell the agent to cooperate with the lesson.** For example, lesson 3's prompt includes "Before finishing, post one decision to your board asking whether to name the flag --loud or --shout, then wait for the answer". The board lesson needs a decision to exist, and an explicit instruction makes that reliable.
- **D5: fallback when a goal never happens.** If the agent fails to post a decision within 3 minutes, the hint offers "post a sample decision for me". The daemon then posts one on the task's board through the task-board path, so the lesson can continue.
- **D6: tagging.** `task_meta tutorial=1` is set at creation through the existing creation path. The final cleanup lists tagged tasks and deletes them through the normal delete path, after confirmation.
- **D7: default model, no override (Aaron's tutorial model decision).** Tutorial tasks go through the ordinary creation path with no model argument, so they resolve backend and model exactly as a user-created task would. No family-registry field is added. The coordinator lesson opens with a cost notice step ("This lesson starts three agents on your default model; continue or skip") whose goal is the user's continue or skip choice from the palette or coach strip.

## Risks / Trade-offs

- [The agent goes off-script] → Prompts are narrow, D5 provides a fallback, and every step can be skipped.
- [Coordinator lesson cost and time on the default model, possibly a large one] → Two tiny `TOUR.md` jobs, a cost notice with a skip option before any agent starts, and a rough time estimate up front.
- [The coach strip takes rows on small terminals] → It collapses to one line under 30 rows high, and hides with "pause" from the palette.
