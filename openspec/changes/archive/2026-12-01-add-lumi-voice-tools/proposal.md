# Add Lumi voice-control tools

## Why

Lumi, a voice assistant, drives Argus over MCP (`http://127.0.0.1:7742/mcp`). The existing `argus_command` surface can start, stop, resume and send, but each of those needs the Argus API master token, there is no clean view of what an agent is doing, no structured way to see or answer an approval prompt, no pull-request tools and no spoken-friendly session or project listing.

## What changes

New MCP tools, all returning `{ok, speech, ...}` JSON, registered when the REST API wires the backend:

- `task_overview`, `task_activity`, `task_changes`: live-session overview with fuzzy name lookup, a clean activity feed read from the agent's JSONL transcript (terminal output with control sequences stripped for other backends), and a worktree change summary.
- `task_send_input`: type into a live session, no token, loopback callers only.
- `task_pending_prompts`, `task_answer_prompt`: structured question / plan / permission prompts and an answer tool with a destructive-action gate.
- `task_pr_status`, `task_pr_open`, `task_pr_merge`: pull-request wrappers; merge needs `confirm`.
- `argus_projects`, `task_start`: spoken project list, model aliases, duplicate-name check returning the existing task.
- `skill_list`, `skill_read`, `skill_save_from_task`: read skills, save a draft.
- Builtin skill `argus-voice-control` documents the workflow.

## Decisions (non-destructive design choices, safest option taken)

- **Auth:** mutating tools require a loopback request (Host loopback, no foreign Origin) instead of the master token, as asked. Existing `argus_command` keeps its token requirement.
- **Answering:** approval fails closed: anything not recognized as routine (including unidentifiable prompts and any pending parallel call) refuses approval without `confirmed_by_user`; `prompt_id` is required.
- **Trust boundary:** loopback does not identify the caller; local agents can reach these tools and the confirm flags are caller-asserted. `approve` never selects a "don't ask again" grant. Multi-question and multi-select prompts are refused.
- **send while blocked:** `task_send_input` refuses a session blocked on a prompt; typing there would corrupt the chooser.
- **Only the Enter key** can be pressed; Escape is reachable only as `deny` on a prompt, because Escape mid-turn interrupts the agent.
- **Skills:** saved to `~/.argus/skill-drafts/<name>/SKILL.md`, never the knowledge base and never a live skills directory; existing names and credential-looking text are refused.
- **Merge:** also refused while CI is failing or pending, draft, changes requested, or conflicting; no `--admin`, no branch deletion.

## Non-goals

No REST endpoint, TUI, web or macOS change (MCP-only surface; no daemon REST contract changes). No stop, archive or delete tool. No change to the KB tools.
