// argus-hint: on a turn the person did not start, adds context suggesting the
// Argus board (rules in hint.ts). Inert unless ARGUS_TASK_ID is set.
//
// A mod of its own, not part of argus-bridge: the engine skips a mod's hooks on
// the prompts that mod submits, and argus-bridge submits the doorbells.
//
// The hook only adds context and fails open. `$` only goes to top-level
// function declarations, which is what `claude plugin validate` follows.
import type { Hook, Register } from 'claude-code'
import { decideHint, readHistory, startsUnattended, type Hint } from './hint'

type Engine = Parameters<Hook<'session.start'>>[0]

/** The transcript is read from its end, in chunks under the 4 MiB limit of one read. */
const CHUNK = 4 * 1024 * 1024 - 1024
const CHUNKS = 4
const POST_TIMEOUT_MS = 2_000

/** Reads back until `isEnough`, the start of the file or the fourth chunk. */
async function transcriptTail($: Engine, isEnough: (text: string) => boolean): Promise<string> {
  const { transcriptPath } = await $.session.info()
  if (!transcriptPath) return ''
  let end = (await $.fs.stat(transcriptPath)).size
  let text = ''
  for (let i = 0; i < CHUNKS && end > 0; i++) {
    const offset = Math.max(0, end - CHUNK)
    text = (await $.fs.read(transcriptPath, { offset, length: end - offset })) + text
    end = offset
    if (isEnough(text)) break
  }
  return text
}

/** `[board.hint]`, handed over at spawn as "<turns>:<away_minutes>". */
async function thresholds($: Engine): Promise<{ turns: number; awayMinutes: number }> {
  const [, turns, away] = /^(\d{1,6}):(\d{1,6})$/.exec((await $.env.get('ARGUS_BOARD_HINT')) ?? '') ?? []
  return { turns: Number(turns ?? 3), awayMinutes: Number(away ?? 5) }
}

/** The hint for a turn the person did not start; any failure means none. */
async function boardHint($: Engine): Promise<Hint | undefined> {
  try {
    if (!(await $.env.get('ARGUS_TASK_ID'))) return undefined
    const transcript = await transcriptTail($, text => readHistory(text).sawPerson)
    return decideHint({ transcript, now: await $.clock.now(), product: 'argus', ...(await thresholds($)) })
  } catch {
    return undefined
  }
}

/** Tells the daemon, which logs it. It carries no message text. */
async function report($: Engine, hint: Hint, origin: string): Promise<void> {
  const body = { session_id: await $.session.id(), trigger: hint.trigger, origin, turns: hint.turns, away_minutes: hint.awayMinutes }
  $.ui.log(`argus board hint: ${JSON.stringify(body)}`, { to: 'debug' })
  const task = await $.env.get('ARGUS_TASK_ID')
  const dir = (await $.env.get('ARGUS_BRIDGE_DIR')) || `${await $.env.get('HOME')}/.argus`
  const port = (await $.fs.read(`${dir}/api-port`)).trim()
  const token = (await $.fs.read(`${dir}/api-token`)).trim()
  if (!task || !/^\d+$/.test(port) || !token) return
  await Promise.race([
    $.http.fetch(`http://127.0.0.1:${port}/api/tasks/${encodeURIComponent(task)}/bridge/hint`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
    $.clock.sleep(POST_TIMEOUT_MS),
  ])
}

export const register: Register = on => {
  on('prompt.submit', async ($, e, next) => {
    // A delivery into a running turn (`turnId`) does not start one.
    const hint = e.turnId === undefined && startsUnattended(e.origin.kind, e.text) ? await boardHint($) : undefined
    if (!hint) return next(e)
    const result = await next({ ...e, context: [...(e.context ?? []), hint.text] })
    if (result.drop === undefined) {
      $.clock.after(0, () => {
        void report($, hint, e.origin.kind).catch(() => {})
      })
    }
    return result
  }).catch(($, e, next) => next(e))
}
