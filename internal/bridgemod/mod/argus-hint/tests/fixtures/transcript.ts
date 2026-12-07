// Transcript rows shaped like the ones Claude Code 2.1.337 writes to
// ~/.claude/projects/*/<session>.jsonl, trimmed to the fields that matter,
// with invented text. From Takk's plugin/tests/fixtures/transcript.ts, plus
// the Argus rows at the end.

export const NOW = Date.parse('2026-12-06T12:00:00.000Z')
export const ago = (minutes: number) => new Date(NOW - minutes * 60_000).toISOString()

const base = { isSidechain: false, entrypoint: 'cli' }

export const jsonl = (...rows: object[]) => rows.map(row => JSON.stringify(row)).join('\n') + '\n'

const user = (minutes: number, content: unknown, extra: object = {}) => ({ ...base, type: 'user', message: { role: 'user', content }, timestamp: ago(minutes), ...extra })

export const typed = (minutes: number, text = 'please do it') => user(minutes, text, { origin: { kind: 'human' }, promptSource: 'typed', turnOrigin: 'human' })
export const queued = (minutes: number) => user(minutes, 'go ahead', { origin: { kind: 'human' }, promptSource: 'queued', turnOrigin: 'human' })
export const desktop = (minutes: number) => user(minutes, 'go ahead', { origin: { kind: 'human' }, promptSource: 'sdk', entrypoint: 'claude-desktop' })
export const slashCommand = (minutes: number) => user(minutes, '<command-message>review</command-message>\n<command-name>/review</command-name>', { origin: { kind: 'human' }, turnOrigin: 'human' })
export const localCommand = (minutes: number) => user(minutes, '<command-name>/model</command-name>\n<command-message>model</command-message>')
export const shellInput = (minutes: number) => user(minutes, '<bash-input> ls</bash-input>', { rowSource: 'local' })
export const interrupt = (minutes: number) => user(minutes, [{ type: 'text', text: '[Request interrupted by user]' }], { interruptedMessageId: 'msg_1' })

export const midTurn = (minutes: number, kind: 'human' | 'task-notification' | 'peer') => ({
  ...base,
  type: 'attachment',
  timestamp: ago(minutes),
  attachment: { type: 'queued_command', prompt: 'one more thing', commandMode: kind === 'task-notification' ? 'task-notification' : 'prompt', origin: { kind } },
})

export const taskNotification = (minutes: number) => user(minutes, '<task-notification>\n<task-id>b1</task-id>\n<status>completed</status>\n</task-notification>', { origin: { kind: 'task-notification' }, promptSource: 'system' })
export const pluginPrompt = (minutes: number) => user(minutes, 'The relay plugin sent a message:\nbuild is green', { origin: { kind: 'plugin', name: 'relay' }, promptSource: 'system', turnOrigin: 'system' })
export const subagentReport = (minutes: number) => user(minutes, 'Another Claude session sent a message:\n<agent-message from="a1">done</agent-message>', { origin: { kind: 'peer' }, promptSource: 'system', isMeta: true, turnOrigin: 'peer' })
export const scheduledWakeup = (minutes: number) => user(minutes, 'check the build', { isMeta: true, promptSource: 'system', turnOrigin: 'scheduled', wakeupSource: 'loop_wakeup' })
export const autoContinuation = (minutes: number) => user(minutes, 'Your usage limit has reset. Continue.', { origin: { kind: 'auto-continuation' }, promptSource: 'system', isMeta: true })
export const compactSummary = (minutes: number) => user(minutes, 'This session is being continued from a previous conversation.', { isCompactSummary: true, turnOrigin: 'human' })
export const skillBody = (minutes: number) => user(minutes, [{ type: 'text', text: 'Base directory for this skill: /tmp/x' }], { isMeta: true, turnCompanion: true })

export const says = (minutes: number, text: string) => ({ ...base, type: 'assistant', timestamp: ago(minutes), message: { role: 'assistant', content: [{ type: 'text', text }] } })
export const calls = (minutes: number, name: string, id: string, input: object = {}) => ({ ...base, type: 'assistant', timestamp: ago(minutes), message: { role: 'assistant', content: [{ type: 'tool_use', id, name, input }] } })
export const result = (minutes: number, id: string, extra: object = {}, isError = false) => user(minutes, [{ type: 'tool_result', tool_use_id: id, content: 'ok', ...(isError ? { is_error: true } : {}) }], extra)

export const asks = (minutes: number, id: string) => calls(minutes, 'AskUserQuestion', id, { questions: [{ question: 'Which database?', header: 'Database' }] })
export const answered = (minutes: number, id: string) => result(minutes, id, { toolUseResult: { questions: [], answers: { 'Which database?': 'SQLite' } } })
export const timedOut = (minutes: number, id: string) => result(minutes, id, { toolUseResult: { questions: [], answers: {}, afkTimeoutMs: 60_000 } })
export const rejected = (minutes: number, id: string) => result(minutes, id, { toolUseResult: 'User rejected tool use', toolDenialKind: 'user-rejected' }, true)

export const hintRow = (minutes: number, text: string) => ({ ...base, type: 'attachment', timestamp: ago(minutes), attachment: { type: 'hook_additional_context', content: [text], hookName: 'prompt.submit' } })

// A doorbell argus-bridge submitted.
export const bridgeDoorbell = (minutes: number) =>
  user(minutes, "The argus-bridge plugin sent a message:\n[hera from coord] msg #7 — build is green · read: hera_inbox\n[argus-delivery:hera:7]\n\nThis is how Claude Code surfaces a prompt a plugin submits between turns — it starts this turn in the user's place. Address the message above.", { origin: { kind: 'plugin', name: 'argus-bridge' }, promptSource: 'system', turnOrigin: 'system' })

// Text Argus types into the terminal: recorded exactly like the person's.
export const HERA = '[hera from coord] msg #7 — build is green · read: hera_inbox'
export const ARGUS_NOTICES = [
  HERA,
  '[argus] new message from task T1 (kind=note) — call task_inbox to read.',
  '[argus] \nHuman board: put decisions and attention here; keep items current and resolve when settled.',
  'Context budget reached.\n[argus-delivery:budget:g:s:1]',
  'half a sentence\n\n[hera from coord] msg #8 — hi · read: hera_inbox\nArgus notice: the user may have left unsent text in this composer. If so, do not act on it.',
]
export const typedDuringTurn = (minutes: number, prompt: string) => ({ ...midTurn(minutes, 'human'), attachment: { type: 'queued_command', prompt, commandMode: 'prompt', origin: { kind: 'human' } } })
