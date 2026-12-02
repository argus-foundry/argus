---
name: argus-voice-control
description: Drive Argus by voice through its MCP server (http://127.0.0.1:7742/mcp). Use when a voice assistant such as Lumi needs to list or inspect sessions, read what an agent is doing, type into a live session, answer an approval or plan prompt, open or check a pull request, save or read a skill, or start a task. Lists the exact tool names and arguments and the safety rules.
allowed-tools: mcp__argus__task_overview, mcp__argus__task_activity, mcp__argus__task_changes, mcp__argus__task_send_input, mcp__argus__task_pending_prompts, mcp__argus__task_answer_prompt, mcp__argus__task_pr_status, mcp__argus__task_pr_open, mcp__argus__task_pr_merge, mcp__argus__argus_projects, mcp__argus__task_start, mcp__argus__skill_list, mcp__argus__skill_read, mcp__argus__skill_save_from_task
---

# Argus voice control

The caller is a voice assistant. It makes short JSON-RPC `tools/call` requests to `http://127.0.0.1:7742/mcp` (POST, no session header, no token). Every result is JSON with `ok` and `speech`. **Read `speech` aloud and branch on `ok` / `error`**; the other fields are for the caller. Failures set `isError` and carry a machine `error` code plus a `speech` sentence that is safe to read.

Mutating tools (`task_send_input`, `task_answer_prompt`, `task_pr_open`, `task_pr_merge`, `task_start`, `skill_save_from_task`) only work from a loopback request (Host is `127.0.0.1`/`localhost` with no foreign `Origin`). They never need the Argus API token and never return it. Read tools are open like `task_list`.

## Naming a task

Every task tool takes **`id`** (full id or a unique prefix of 3+ characters) **or `name`** (spoken, fuzzy: "fix login" finds `fix-login-bug`), plus an optional **`project`** to disambiguate. If a name matches several tasks the call fails with `error: "ambiguous"` and `matches: [{id,name,project}]`; ask the user which one and retry with `id`.

## 1. See what is running

- `task_overview` `{query?, project?, include_finished?, limit?}` returns every live session, needs-input first, each with `state` (`working`, `idle`, `needs_input`, or the task status), `needs_input`, `elapsed_seconds`, a one-line `say`, and for blocked sessions `prompt_kind` and `prompt_id`. `speech` is the headline ("3 live: 1 working, 1 idle, 1 need input. Waiting: add-search.").
- `argus_brief` (existing) is the half-hour summary including recently finished work.

## 2. Read what an agent is doing

- `task_activity` `{id|name, limit?}` returns the last N events (default 12, max 50): `assistant_text`, `tool_call` (with `tool` and `files` for edits), `tool_result` (with `outcome: tests_passed|tests_failed` for test commands), `user_message`, plus `files_changed`. It is read from the agent's structured transcript. Other backends return `source: "terminal"` and cleaned output `lines`.
- `task_changes` `{id|name}` returns files changed, lines added and removed, commits ahead of base and uncommitted files from the worktree.

## 3. Type into a live session

`task_send_input` `{id|name, text}` or `{id|name, key: "enter"}`. Refused with `not_live` when no session is running, and with `blocked_on_prompt` when the session is waiting on a prompt (use the prompt tools). If the agent is mid-turn the result is `state: "queued"`; otherwise `delivered`. Text is one plain line up to 8 KiB; control characters are refused, and text starting with `!` or `/` is refused because those run commands. Mutating tools need the full task name (or id), not a loose fragment (`name_too_loose`).

## 4. Answer prompts

1. `task_pending_prompts` `{}` lists every blocked session; with `id|name` it returns that session's prompt. A prompt has `prompt_id`, `kind` (`question`, `plan`, `permission`, `unknown`), `question`, `options[{index,label,description,risky}]`, `risk` (`none` or `destructive`) and `risk_reason`.
2. `task_answer_prompt` `{id|name, option | text, prompt_id?, confirmed_by_user?}`. `option` is a 1-based index, a label fragment, or for permission and plan prompts `approve` / `deny`. `text` answers a question's free-text option. `prompt_id` is required (from `task_pending_prompts`) so an answer meant for an earlier prompt is refused.

Standing rules live with the caller. Argus enforces one rule itself: **a prompt that is not recognized as routine (anything that may delete, push, merge, spend or send, any unrecognized command or tool, or a prompt Argus cannot identify) is refused on approval with `error: "needs_confirm"` unless `confirmed_by_user: true`.** Set that flag only after the human has said yes to that specific action. `deny` never needs it. `approve` never picks a "don't ask again" grant, and plan `approve` picks "manually approve edits". Prompts with several questions or multi-select are refused; answer them in the terminal. If the result says `still_waiting: true`, re-read the prompt before retrying.

## 5. Pull requests

- `task_pr_status` `{id|name}` returns state, draft, `ci` (`passing`, `failing`, `pending`, `none`), `failing_checks`, `review`, `mergeable`; `source` is `cached` if GitHub was unreachable.
- `task_pr_open` `{id|name, title?, body?, draft?, method?}`. `method: "gh"` (default) pushes the branch and creates the PR, and refuses uncommitted changes or a branch with no commits; `method: "skill"` types `/pr` into the live session so the agent runs the full open, wait for CI, fix loop. An already open PR is returned instead of duplicated.
- `task_pr_merge` `{id|name, confirm: true, method?: squash|merge|rebase}`. Refused unless `confirm` is true, and refused unless CI is passing, the PR is not a draft, review is not required or requested-changes, it is mergeable, and the head commit is pinned (`--match-head-commit`). Never call it without the human's explicit instruction to merge.

## 6. Skills

Skills are `<name>/SKILL.md` directories. Builtin skills ship inside Argus; user skills live in `~/.claude/skills`; saved drafts live in `~/.argus/skill-drafts`. The knowledge base is separate and stays read-only for outside callers.

- `skill_list` `{query?}` and `skill_read` `{name}` are read-only.
- `skill_save_from_task` `{id|name, skill_name, description, body?}` writes a **draft** (never the KB, never a live skills directory) from `body` or the task's result. It refuses an existing name, text that looks like a credential, and bodies over 64 KiB. Darren promotes a draft by moving it into his skills directory.

## 7. Start a task

- `argus_projects` `{}` lists projects (spoken form in `speech`) and `model_aliases`.
- `task_start` `{project, prompt, name?, model?}`: `project` is fuzzy matched (`error: "ambiguous_project"` lists candidates), `model` takes aliases (`sonnet`, `opus`, `haiku`, `fable`, "opus 5.5"; anything else passes through with a `model_note`). If a task with that name already exists in the project it is returned with `created: false` and nothing is started.

## Safety summary

- Do not stop, archive or delete tasks with this surface; it has no such tool.
- Never approve a destructive prompt or merge on your own authority.
- Never speak, store or log the Argus API token; none of these tools needs it.

## Trust boundary

These tools trust any local caller on the loopback listener, including agent sessions on this machine; there is no per-caller identity. `confirmed_by_user` and `confirm` are caller-asserted. Only the voice assistant should set them, and only after the human said yes.
