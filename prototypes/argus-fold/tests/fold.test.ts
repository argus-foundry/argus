// Invented fixtures only.
import { expect, test } from 'claude-code/testing'
import { fromTranscript, initial, isArgusDelivery, step, summary, type FoldEvent, type FoldState } from '../hooks/fold'

const person = (id: string, midTurn = false): FoldEvent => ({ type: 'prompt', id, origin: { kind: 'composer' }, text: 'what is up with the foo?', midTurn })
const bridge = (id: string, midTurn = false): FoldEvent => ({ type: 'prompt', id, origin: { kind: 'plugin', name: 'argus-bridge' }, text: `The argus-bridge plugin sent a message:\n[argus-delivery:${id}]\n[hera from w] done`, midTurn })
const typed = (id: string, midTurn = false): FoldEvent => ({ type: 'prompt', id, origin: { kind: 'composer' }, text: '[hera from w] done', midTurn })
const reply = (id: string): FoldEvent => ({ type: 'assistant', id, hasText: true, tools: [] })
const call = (id: string, name = 'Bash', input: unknown = {}): FoldEvent => ({ type: 'assistant', id: `row-${id}`, hasText: false, tools: [{ id, name, input }] })
const result = (id: string, isError = false): FoldEvent => ({ type: 'toolResult', results: [{ id, isError }] })
const end = (id: string): FoldEvent => ({ type: 'turnEnd', id })

const run = (...events: FoldEvent[]): FoldState => {
  const state = initial()
  for (const event of events) step(state, event)
  return state
}
/** A session the person opened, so later deliveries are not the opening prompt. */
const opened = [person('p0'), reply('a0'), end('d0')]
const folded = (state: FoldState) => [...state.rows.keys()]

test('detects deliveries, and fails open on anything doubtful', () => {
  expect(isArgusDelivery({ kind: 'plugin' }, 'x sent a message:\n[argus-delivery:1]\nhi')).toBe(true)
  expect(isArgusDelivery({ kind: 'plugin' }, 'some other plugin prompt')).toBe(false)
  expect(isArgusDelivery({ kind: 'composer' }, '[argus] recycle yourself')).toBe(true)
  expect(isArgusDelivery({ kind: 'human' }, '[hera from coord] hi')).toBe(true)
  expect(isArgusDelivery({ kind: 'composer' }, 'did you see the [hera from w] message?')).toBe(false)
  // A pasted delivery line inside the person's own words is theirs.
  expect(isArgusDelivery({ kind: 'composer' }, 'look:\n[argus-delivery:1]\n')).toBe(false)
  expect(isArgusDelivery({ kind: 'composer' }, '[hera from w] x\nArgus notice: the user may have left unsent text in this composer.')).toBe(false)
  expect(isArgusDelivery({ kind: 'task-notification' }, '[argus] x')).toBe(false)
  expect(isArgusDelivery({ kind: 'composer' }, '<system-reminder>\nThe user sent a new message while you were working:\n[hera from w] x\n\nThis is how…')).toBe(true)
})

test('folds a contiguous run into one group headed by its first delivery', () => {
  const state = run(...opened, bridge('1'), call('t1'), result('t1'), reply('a1'), end('d1'), typed('2'), reply('a2'), end('d2'))
  expect(folded(state)).toEqual(['1', 't1', 'a1', 'd1', '2', 'a2', 'd2'])
  expect(new Set(state.rows.values())).toEqual(new Set(['1']))
  expect(state.runs.get('1')).toEqual({ count: 2, needs: 0 })
})

test('the person speaking ends the run, and the next noise is a new one', () => {
  const state = run(...opened, bridge('1'), reply('a1'), person('p1'), reply('a2'), end('d2'), bridge('3'), reply('a3'))
  expect(folded(state)).toEqual(['1', 'a1', '3', 'a3'])
  expect(state.rows.get('3')).toBe('3')
})

test('typing during a noise turn shows everything from the message on', () => {
  const state = run(...opened, bridge('1'), call('t1'), person('p1', true), result('t1'), reply('a1'), call('t2'), end('d1'))
  expect(folded(state)).toEqual(['1', 't1'])
})

test('a delivery during the person’s turn leaves that answer visible', () => {
  const state = run(...opened, person('p1'), call('t1'), bridge('1', true), result('t1'), reply('a1'), end('d1'))
  expect(folded(state)).toEqual(['1'])
  expect(state.runs.get('1')?.count).toBe(1)
})

test('a delivery during a noise turn joins the run', () => {
  const state = run(...opened, bridge('1'), call('t1'), typed('2', true), result('t1'), reply('a1'), end('d1'))
  expect(state.runs.get('1')?.count).toBe(2)
  expect(folded(state)).toEqual(['1', 't1', '2', 'a1', 'd1'])
})

test('the opening prompt is never folded', () => {
  expect(folded(run(typed('seed'), reply('a1'), end('d1')))).toEqual([])
})

test('a turn started by something else is visible', () => {
  const notice: FoldEvent = { type: 'prompt', id: 'n', origin: { kind: 'task-notification' }, text: '<task-notification>', midTurn: false }
  expect(folded(run(...opened, bridge('1'), notice, reply('a1'), end('d1')))).toEqual(['1'])
})

test('a background notice inside a noise turn does not unfold it', () => {
  const notice: FoldEvent = { type: 'prompt', id: 'n', origin: { kind: 'unclassified' }, text: '<system-reminder>\n[SYSTEM NOTIFICATION', midTurn: true }
  expect(folded(run(...opened, bridge('1'), notice, reply('a1')))).toEqual(['1', 'a1'])
})

test('a question to the person is shown, and answering it is speaking', () => {
  const state = run(...opened, bridge('1'), call('q', 'AskUserQuestion'), result('q'), reply('a1'), end('d1'))
  expect(folded(state)).toEqual(['1'])
})

test('counts decisions and blocking actions that were posted', () => {
  const post = 'mcp__argus__hera_board_post'
  const state = run(
    ...opened,
    bridge('1'),
    call('b1', post, { kind: 'decision' }), result('b1'),
    call('b2', post, { kind: 'action', blocking: true }), result('b2'),
    call('b3', post, { kind: 'action', blocking: false }), result('b3'),
    call('b4', post, { kind: 'fyi' }), result('b4'),
    call('b5', post, { kind: 'decision' }), result('b5', true),
  )
  expect(state.runs.get('1')).toEqual({ count: 1, needs: 2 })
  expect(summary({ count: 12, needs: 1 }, false)).toContain('Argus managed 12 things · 1 needs you')
})

test('replays transcript rows the same way', () => {
  const rows = [
    { type: 'user', uuid: 'p0', origin: { kind: 'human' }, message: { content: 'hi' } },
    { type: 'assistant', uuid: 'a0', message: { content: [{ type: 'text', text: 'hello' }] } },
    { type: 'system', subtype: 'turn_duration', uuid: 'd0' },
    { type: 'user', uuid: 'n1', origin: { kind: 'plugin', name: 'argus-bridge' }, message: { content: 'The argus-bridge plugin sent a message:\n[argus-delivery:1]\nx' } },
    { type: 'assistant', uuid: 'think', message: { content: [{ type: 'thinking', thinking: '' }] } },
    { type: 'assistant', uuid: 'c', message: { content: [{ type: 'tool_use', id: 't1', name: 'Read', input: {} }] } },
    { type: 'user', uuid: 'r', message: { content: [{ type: 'tool_result', tool_use_id: 't1' }] } },
    { type: 'attachment', uuid: 'n2', attachment: { type: 'queued_command', commandMode: 'prompt', origin: { kind: 'human' }, prompt: '[hera from w] again' } },
    { type: 'assistant', uuid: 'side', isSidechain: true, message: { content: [{ type: 'text', text: 'sub' }] } },
    { type: 'assistant', uuid: 'a1', message: { content: [{ type: 'text', text: 'done' }] } },
  ]
  const state = initial()
  for (const row of rows) {
    const event = fromTranscript(row)
    if (event) step(state, event)
  }
  expect(folded(state)).toEqual(['n1', 't1', 'n2', 'a1'])
  expect(state.runs.get('n1')?.count).toBe(2)
})
