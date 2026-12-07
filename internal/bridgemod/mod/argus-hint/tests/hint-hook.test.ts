import { expect, mock, test } from 'claude-code/testing'
import * as f from './fixtures/transcript'

const QUESTION = f.jsonl(f.typed(2), f.says(1, 'Should I merge it now?'))
const HINT = 'Consider using the Argus board if it makes sense to do so. Your question "Should I merge it now?" got no reply.'

/** A prompt as the engine raises it, with its provenance. */
const WAKE = (text: string, kind = 'plugin') => ({ text, origin: { kind }, wait: false }) as any

function session(on: any, options: { transcript?: string; env?: Record<string, string>; unreadable?: boolean; denyFetch?: boolean } = {}) {
  const seen = { contexts: [] as (readonly string[] | undefined)[], posts: [] as { url: string; body: unknown }[] }
  const transcript = options.transcript ?? QUESTION
  const clock = mock.clock(on, { now: f.NOW })
  mock.env(on, options.env ?? { ARGUS_TASK_ID: 'T1', HOME: '/h' })
  on('session.info', () => ({ value: { transcriptPath: '/t.jsonl', platform: 'macos' } }))
  on('session.id', () => ({ value: 'session-1' }))
  on('fs.stat', () => ({ value: { size: transcript.length, mtimeMs: 0, isFile: true, isDirectory: false, isLink: false } }))
  on('fs.read', (_: unknown, e: { path: string }) => {
    if (options.unreadable) throw new Error('missing')
    return { value: e.path === '/t.jsonl' ? transcript : e.path.endsWith('api-token') ? 'tok' : '7743' }
  })
  on('http.fetch', (_: unknown, e: { url: string; init?: { body?: string } }) => {
    if (options.denyFetch) return { deny: 'network blocked' }
    seen.posts.push({ url: e.url, body: JSON.parse(e.init?.body ?? '{}') })
    return { value: { status: 204, ok: true, headers: {}, text: '' } }
  })
  on('ui.log', () => ({ value: undefined }))
  on('prompt.submit', (_: unknown, e: { text: string; context?: readonly string[] }) => {
    seen.contexts.push(e.context)
    return { text: e.text, context: e.context }
  })
  const settle = async () => {
    await clock.advance(0)
    await clock.settle()
  }
  return { ...seen, settle }
}

test('a bridge doorbell gets the hint as context, the prompt unchanged, and is reported without text', async ($, on) => {
  const seen = session(on)
  const result = await $.prompt.submit(WAKE('[hera from coord] msg #1 — hi'))
  await seen.settle()
  expect(result.text).toBe('[hera from coord] msg #1 — hi')
  expect(seen.contexts).toEqual([[HINT]])
  expect(seen.posts).toEqual([
    { url: 'http://127.0.0.1:7743/api/tasks/T1/bridge/hint', body: { session_id: 'session-1', trigger: 'unanswered', origin: 'plugin', turns: 1, away_minutes: 2 } },
  ])
})

test('a typed [hera from …] doorbell gets the hint', async ($, on) => {
  const seen = session(on)
  await $.prompt.submit(WAKE(f.HERA, 'composer'))
  expect(seen.contexts).toEqual([[HINT]])
})

test('the thresholds come from the launch environment', async ($, on) => {
  const seen = session(on, { transcript: f.jsonl(f.typed(4), f.says(4, 'Started.')), env: { ARGUS_TASK_ID: 'T1', HOME: '/h', ARGUS_BOARD_HINT: '1:3' } })
  await $.prompt.submit(WAKE('go'))
  expect(seen.contexts[0]?.[0]).toContain('No message from the user in 1 turns (4 minutes).')
})

for (const [name, options] of [
  ['the default thresholds', { transcript: f.jsonl(f.typed(4), f.says(4, 'Started.')) }],
  ['an answered question', { transcript: f.jsonl(f.typed(2), f.says(1, 'Merge?'), f.typed(0.5)) }],
  ['outside an argus task', { env: { HOME: '/h' } }],
  ['an unreadable transcript', { unreadable: true }],
] as const) {
  test(`${name}: the prompt passes through with no hint and no report`, async ($, on) => {
    const seen = session(on, options)
    expect((await $.prompt.submit(WAKE('go'))).text).toBe('go')
    await seen.settle()
    expect(seen.contexts).toEqual([undefined])
    expect(seen.posts).toEqual([])
  })
}

test('the person, a host, or a delivery into a running turn gets no hint', async ($, on) => {
  const seen = session(on)
  await $.prompt.submit(WAKE('merge it', 'composer'))
  await $.prompt.submit(WAKE('hosted', 'sdk'))
  await $.prompt.submit({ ...WAKE('into the turn'), turnId: 't1' })
  expect(seen.contexts).toEqual([undefined, undefined, undefined])
})

test('a failed report changes nothing', async ($, on) => {
  const seen = session(on, { denyFetch: true })
  expect((await $.prompt.submit(WAKE('go'))).text).toBe('go')
  await seen.settle()
  expect(seen.contexts).toEqual([[HINT]])
})
