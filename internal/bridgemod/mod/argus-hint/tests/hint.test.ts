import { expect, test } from 'claude-code/testing'
import { decideHint, isArgusNotice, isAutomatedOrigin, readHistory, startsUnattended } from '../hooks/hint'
import * as f from './fixtures/transcript'

const decide = (transcript: string, over: { turns?: number; awayMinutes?: number } = {}) =>
  decideHint({ transcript, now: f.NOW, turns: 3, awayMinutes: 5, product: 'argus', ...over })

const asked = [f.typed(2), f.says(1, 'I can merge it.\n\nShould I merge it now?')]

test('an unanswered question gets a hint that names it', async () => {
  const hint = decide(f.jsonl(...asked))
  expect(hint?.trigger).toBe('unanswered')
  expect(hint?.text).toBe('Consider using the Argus board if it makes sense to do so. Your question "Should I merge it now?" got no reply.')
})

test('markdown around the question mark does not hide it', async () => {
  expect(decide(f.jsonl(f.typed(2), f.says(1, '**Merge it?**')))?.trigger).toBe('unanswered')
})

test('Aaron answered → no hint', async () => {
  for (const reply of [f.typed(0.5), f.queued(0.5), f.desktop(0.5), f.slashCommand(0.5), f.localCommand(0.5), f.shellInput(0.5), f.interrupt(0.5), f.midTurn(0.5, 'human')]) {
    expect(decide(f.jsonl(...asked, reply))).toBeUndefined()
    // Even with the agent's reply to that message and later automated turns.
    expect(decide(f.jsonl(...asked, reply, f.says(0.4, 'Merged.'), f.taskNotification(0.2), f.says(0.1, 'Done.')))).toBeUndefined()
  }
})

test('automated messages are not answers', async () => {
  for (const row of [f.taskNotification(0.5), f.pluginPrompt(0.5), f.subagentReport(0.5), f.scheduledWakeup(0.5), f.autoContinuation(0.5), f.compactSummary(0.5), f.skillBody(0.5), f.midTurn(0.5, 'task-notification'), f.midTurn(0.5, 'peer')]) {
    expect(decide(f.jsonl(...asked, row))?.trigger).toBe('unanswered')
  }
})

test('a later reply with no question ends the unanswered trigger', async () => {
  expect(decide(f.jsonl(...asked, f.taskNotification(1), f.says(0.5, 'The build passed.')))).toBeUndefined()
})

test('narration before a tool call is not the final reply', async () => {
  expect(decide(f.jsonl(f.typed(2), f.says(1, 'Is it there?'), f.calls(1, 'Bash', 't1'), f.result(1, 't1')))).toBeUndefined()
})

test('AskUserQuestion: answered or rejected by the person is no hint, a timeout is', async () => {
  const start = [f.typed(10), f.asks(9, 'q1')]
  expect(decide(f.jsonl(...start, f.answered(8, 'q1'), f.says(8, 'Using SQLite.')))).toBeUndefined()
  expect(decide(f.jsonl(...start, f.rejected(8, 'q1')))).toBeUndefined()
  const hint = decide(f.jsonl(...start, f.timedOut(8, 'q1'), f.says(8, 'I went with SQLite.')))
  expect(hint?.trigger).toBe('unanswered')
  expect(hint?.text).toContain('Which database?')
})

const away = (count: number, minutes: number) => [
  f.typed(minutes),
  f.says(minutes, 'Started.'),
  ...Array.from({ length: count }, () => [f.taskNotification(0.5), f.says(0.5, 'Noted.')]).flat(),
]

test('the third automated turn with the person away gets the streak hint', async () => {
  expect(decide(f.jsonl(...away(1, 10)))).toBeUndefined()
  const hint = decide(f.jsonl(...away(2, 10)))
  expect(hint).toEqual({ trigger: 'away', turns: 3, awayMinutes: 10, text: 'Consider using the Argus board if it makes sense to do so. No message from the user in 3 turns (10 minutes).' })
})

test('rapid automated turns while the person was active 1 minute ago → no away hint', async () => {
  expect(decide(f.jsonl(...away(20, 1)))).toBeUndefined()
})

test('the age must be more than the threshold', async () => {
  expect(decide(f.jsonl(...away(2, 5)))).toBeUndefined()
  expect(decide(f.jsonl(...away(2, 5.1)))?.trigger).toBe('away')
})

test('both thresholds are configurable', async () => {
  expect(decide(f.jsonl(...away(0, 10)), { turns: 1 })?.trigger).toBe('away')
  expect(decide(f.jsonl(...away(2, 10)), { turns: 4 })).toBeUndefined()
  expect(decide(f.jsonl(...away(2, 10)), { awayMinutes: 30 })).toBeUndefined()
})

test('the streak hint fires once per streak, and again after the person speaks', async () => {
  const first = decide(f.jsonl(...away(2, 20)))!
  const rows = [...away(2, 20), f.taskNotification(0.4), f.hintRow(0.4, first.text), f.says(0.4, 'Noted.')]
  expect(decide(f.jsonl(...rows))).toBeUndefined()
  expect(decide(f.jsonl(...rows, ...away(2, 8)))?.trigger).toBe('away')
})

test('batched notifications and mid-turn deliveries are one turn', async () => {
  const rows = [f.typed(10), f.says(10, 'Started.'), f.taskNotification(2), f.taskNotification(2), f.says(2, 'Noted.'), f.midTurn(1, 'task-notification')]
  expect(readHistory(f.jsonl(...rows)).automatedTurns).toBe(1)
  expect(decide(f.jsonl(...rows))).toBeUndefined()
})

test('a post since the last message from the person silences both triggers', async () => {
  for (const name of ['mcp__plugin_takk_takk__board_post', 'mcp__takk__board_update', 'mcp__argus__hera_board_post']) {
    const post = [f.calls(9, name, 'p1'), f.result(9, 'p1')]
    expect(decide(f.jsonl(f.typed(10), ...post, f.says(9, 'Posted. Anything else?')))).toBeUndefined()
    expect(decide(f.jsonl(f.typed(10), ...post, ...away(3, 10).slice(1)))).toBeUndefined()
  }
})

test('a failed post, a board read or a post before the last message does not count', async () => {
  const question = f.says(1, 'Merge it?')
  expect(decide(f.jsonl(f.typed(10), f.calls(9, 'mcp__takk__board_post', 'p1'), f.result(9, 'p1', {}, true), question))?.trigger).toBe('unanswered')
  expect(decide(f.jsonl(f.typed(10), f.calls(9, 'mcp__takk__board_list', 'p1'), f.result(9, 'p1'), question))?.trigger).toBe('unanswered')
  expect(decide(f.jsonl(f.calls(20, 'mcp__takk__board_post', 'p1'), f.result(20, 'p1'), f.typed(10), question))?.trigger).toBe('unanswered')
})

test('subagent rows, partial lines and unknown rows are ignored', async () => {
  const rows = f.jsonl(...asked, { ...f.typed(0.5), isSidechain: true }, { type: 'file-history-snapshot' })
  expect(decide(`ent":"cut off"}\n${rows}null\n{"type":`)?.trigger).toBe('unanswered')
  expect(decide('')).toBeUndefined()
})

test('with no message from the person at all, age counts from the first row', async () => {
  const rows = [f.scheduledWakeup(30), f.says(30, 'Checked.'), f.scheduledWakeup(15), f.says(15, 'Checked.')]
  expect(readHistory(f.jsonl(...rows)).sawPerson).toBe(false)
  expect(decide(f.jsonl(...rows))?.awayMinutes).toBe(30)
})

test('only prompts nobody sent by hand are automated', async () => {
  for (const kind of ['task-notification', 'plugin', 'peer', 'peer-send-message', 'scheduled-trigger', 'auto-continuation', 'coordinator', 'unclassified']) expect(isAutomatedOrigin(kind)).toBe(true)
  for (const kind of ['composer', 'bridge', 'sdk', 'slack-ping', 'channel']) expect(isAutomatedOrigin(kind)).toBe(false)
})

test('a [hera from …] doorbell is not mistaken for Aaron', async () => {
  for (const text of f.ARGUS_NOTICES) {
    for (const row of [f.typed(0.5, text), { ...f.typed(0.5, text), promptSource: 'queued' }, f.typedDuringTurn(0.5, text)]) {
      expect(decide(f.jsonl(...asked, row))?.trigger).toBe('unanswered')
    }
  }
  expect(decide(f.jsonl(...asked, f.bridgeDoorbell(0.5)))?.trigger).toBe('unanswered')
})

test('typed doorbells build the away streak', async () => {
  const turn = [f.typed(0.5, f.HERA), f.says(0.5, 'Noted.')]
  const rows = [f.typed(10), f.says(10, 'Started.'), ...turn, ...turn]
  expect(readHistory(f.jsonl(...rows)).automatedTurns).toBe(2)
  expect(decide(f.jsonl(...rows))?.trigger).toBe('away')
})

test('rapid typed and bridged doorbells while Aaron was active 1 minute ago → no away hint', async () => {
  const rows = [f.typed(1), f.says(1, 'Started.'), ...Array.from({ length: 10 }, () => [f.typed(0.5, f.HERA), f.says(0.5, 'Noted.'), f.bridgeDoorbell(0.4), f.says(0.4, 'Noted.')]).flat()]
  expect(decide(f.jsonl(...rows))).toBeUndefined()
})

test('prose that mentions the markers is still the person', async () => {
  for (const text of ['carrying an "[argus-delivery:" marker', 'what does [argus] mean?', 'see the [hera from x] line', 'the marker [argus-delivery:hera:1] is quoted here']) {
    expect(isArgusNotice(text)).toBe(false)
    expect(decide(f.jsonl(...asked, f.typed(0.5, text)))).toBeUndefined()
  }
})

test('a composer prompt is unattended only when Argus typed it', async () => {
  expect(startsUnattended('composer', f.HERA)).toBe(true)
  expect(startsUnattended('composer', 'merge it')).toBe(false)
  expect(startsUnattended('plugin', 'anything')).toBe(true)
  expect(startsUnattended('sdk', f.HERA)).toBe(false)
})

test('a marked launch prompt is the first automated turn, not the person', async () => {
  const later = [f.says(10, 'Started.'), f.taskNotification(0.5), f.says(0.5, 'Noted.')]
  expect(decide(f.jsonl(f.typed(10, '[argus] You are a worker agent'), ...later))?.trigger).toBe('away')
  expect(decide(f.jsonl(f.typed(10, 'Fix the bug'), ...later))).toBeUndefined()
})
