// argus-fold (PROTOTYPE): draws each run of Argus noise as one line. Display
// only: it never rewrites a row, a prompt or what the model reads.
//
// A mod of its own: the engine skips a mod's hooks on the prompts that mod
// submits, and argus-bridge submits the doorbells.
import type { Hook, Register, RenderInput } from 'claude-code'
import { atom, memberOf, read, update } from 'claude-code'
import type { Open } from '../types'
import { assistantEvent, fromTranscript, initial, isArgusDelivery, resultEvent, step, summary, type Changes, type FoldEvent, type FoldState } from './fold'

type Engine = Parameters<Hook<'session.start'>>[0]

const rowAtom = atom({ plugin: 'argus-fold', key: 'row' } as const, '')
const runAtom = atom({ plugin: 'argus-fold', key: 'run' } as const, { count: 0, needs: 0 })
const openAtom = atom({ plugin: 'argus-fold', key: 'open' } as const, { all: false, runs: {} } as Open)

/**
 * Whether the view shows rows in full (ctrl+o, --verbose). Reply rows carry no
 * such flag, so they follow what their neighbours in the run report.
 */
const fullAtom = atom({ plugin: 'argus-fold', key: 'full' } as const, false)

/** The transcript is read in chunks under the 4 MiB limit of one read. */
const CHUNK = 4 * 1024 * 1024 - 1024
/** Only the newest part of a long transcript is replayed; older rows stay as drawn. */
const REPLAY = 8 * CHUNK

let state: FoldState = initial()

async function write($: Engine, changes: Changes): Promise<void> {
  for (const [id, run] of changes.runs) await update($, memberOf(runAtom, { requestId: id }), () => run)
  for (const [key, run] of changes.rows) await update($, memberOf(rowAtom, { requestId: key }), () => run)
}

/** How many sibling transcripts are searched for a fork's source. */
const SIBLINGS = 20

/**
 * The file holding this conversation. `--fork-session` writes the new one only
 * at its first append, so until then the source is the sibling transcript that
 * holds the newest loaded row: a fork keeps its rows' ids.
 */
async function transcript($: Engine): Promise<string | undefined> {
  const { transcriptPath } = await $.session.info()
  if (!transcriptPath || (await $.fs.exists(transcriptPath))) return transcriptPath || undefined
  const loaded = await $.session.messages({ last: 1 })
  const uuid = Array.isArray(loaded) ? loaded.at(-1)?.uuid : undefined
  if (!uuid) return undefined
  const dir = transcriptPath.slice(0, transcriptPath.lastIndexOf('/'))
  const files: { path: string; size: number; mtimeMs: number }[] = []
  for (const entry of await $.fs.list(dir)) {
    if (!entry.name.endsWith('.jsonl')) continue
    const path = `${dir}/${entry.name}`
    const { size, mtimeMs } = await $.fs.stat(path)
    files.push({ path, size, mtimeMs })
  }
  for (const file of files.sort((a, b) => b.mtimeMs - a.mtimeMs).slice(0, SIBLINGS)) {
    const offset = Math.max(0, file.size - CHUNK)
    if ((await $.fs.read(file.path, { offset, length: file.size - offset })).includes(uuid)) return file.path
  }
  return undefined
}

/** Replays the transcript on disk, for a resumed, forked or reloaded session. */
async function rebuild($: Engine): Promise<void> {
  const started = await $.clock.now()
  const next = initial()
  let lines = 0
  const transcriptPath = await transcript($).catch(() => undefined)
  if (transcriptPath) {
    try {
      const { size } = await $.fs.stat(transcriptPath)
      let rest = ''
      // Starting mid-file, the first piece is half a row: it fails to parse and is skipped.
      for (let offset = Math.max(0, size - REPLAY); offset < size; offset += CHUNK) {
        const parts = (rest + (await $.fs.read(transcriptPath, { offset, length: Math.min(CHUNK, size - offset) }))).split('\n')
        rest = parts.pop() ?? ''
        for (const line of parts) lines += feed(next, line)
      }
      lines += feed(next, rest)
    } catch (error) {
      $.ui.log(`argus-fold: transcript not read: ${String(error)}`, { to: 'debug' })
    }
  }
  state = next
  await write($, { rows: [...next.rows], runs: [...next.runs] })
  $.ui.log(`argus-fold: rebuilt ${lines} events, ${next.rows.size} rows folded in ${next.runs.size} runs, ${(await $.clock.now()) - started}ms`, { to: 'debug' })
}

function feed(into: FoldState, line: string): number {
  let row: unknown
  try {
    row = JSON.parse(line)
  } catch {
    return 0
  }
  const event = fromTranscript(row)
  if (!event) return 0
  step(into, event)
  return 1
}

const isOpen = (open: Open, run: string) => open.runs[run] ?? open.all

/** The row as drawn, folded if it belongs to a run. `whole` is ctrl+o: never fold. */
async function folded($: Engine, e: RenderInput, rest: () => Promise<any>, key: string, whole: boolean | undefined) {
  const run = await read($, memberOf(rowAtom, { requestId: key }))
  if (!run) return rest()
  const full = await read($, fullAtom)
  // A drawing may not write state, so the report goes through a timer.
  if (whole !== undefined && whole !== full) $.clock.after(0, () => void update($, fullAtom, () => whole))
  if (whole ?? full) return rest()
  const open = isOpen(await read($, openAtom), run)
  const { Box, Button } = $.ui.resolve(e)
  if (run !== key) return open ? rest() : <Box />
  const counts = await read($, memberOf(runAtom, { requestId: run }))
  return (
    <Box flexDirection="column">
      <Box marginTop={1}>
        <Button key={`fold:${run}`} plain dimColor label={summary(counts, open)} onPress={() => update($, openAtom, o => ({ all: o.all, runs: { ...o.runs, [run]: !isOpen(o, run) } }))} />
      </Box>
      {open ? await rest() : null}
    </Box>
  )
}

export const register: Register = on => {
  on('session.start', async ($, e, next) => {
    await $.command.register({ name: 'argus-fold', description: 'Expand or collapse folded Argus noise', immediate: true })
    await rebuild($)
    return next(e)
  })

  // /clear and an in-session /resume start no new session.start. (Not
  // classic.SessionStart: the engine's security mod continues past it, and under
  // --plugin-dir that is reported to the model.)
  on('session.end', ($, e, next) => {
    if (e.reason === 'clear') state = initial()
    if (e.reason === 'resume') $.clock.after(500, () => void rebuild($))
    return next(e)
  })

  on('command.run', { command: 'argus-fold' }, async $ => {
    // Anything open collapses; with nothing open, everything expands.
    await update($, openAtom, o => ({ all: !(o.all || Object.values(o.runs).some(Boolean)), runs: {} }))
    return {}
  })

  on('session.append', { door: ['prompt', 'delivery', 'response', 'tool-result', 'command', 'compaction', 'notice'] }, async ($, e, next) => {
    if (e.agentId !== undefined) return next(e)
    const content = e.message.content as any[]
    const text = content.map(b => (b?.type === 'text' ? String(b.text) : '')).join('\n')
    let event: FoldEvent | undefined
    if (e.door === 'prompt' || e.door === 'delivery') {
      // Meta rows are reminders the person never typed.
      if (!(e.message.isMeta && !isArgusDelivery(e.origin as any, text))) {
        event = { type: 'prompt', id: e.uuid, origin: e.origin as any, text, midTurn: e.door === 'delivery' }
      }
    } else if (e.door === 'response') event = assistantEvent(e.uuid, content)
    else if (e.door === 'tool-result') event = resultEvent(content)
    else if (e.door === 'command') {
      if (text.includes('<command-name>') && !text.includes('argus-fold')) event = { type: 'person' }
    } else if (e.door === 'compaction') event = { type: 'person' }
    else if (e.message.name === 'turn_duration') event = { type: 'turnEnd', id: e.uuid }
    // Written before the row is kept, so its first drawing already knows.
    if (event) await write($, step(state, event))
    return next(e)
  }).catch(($, e, next) => next(e))

  on('ui.render', { component: 'UserMessage' }, async ($, e, next) => {
    // The stand-in drawn before the row has an id; the stored row replaces it.
    if (e.requestId === 'placeholder' && !e.props.isExpanded && isArgusDelivery(e.props.origin as any, e.props.text)) {
      const { Box } = $.ui.resolve(e)
      return <Box />
    }
    return folded($, e, () => next(e), e.requestId, e.props.isExpanded)
  })
  on('ui.render', { component: 'AssistantMessage' }, ($, e, next) => folded($, e, () => next(e), e.requestId, undefined))
  on('ui.render', { component: 'ToolUse' }, ($, e, next) => folded($, e, () => next(e), e.props.tool_use_id, e.props.isExpanded))
  on('ui.render', { component: 'ToolResult' }, ($, e, next) => folded($, e, () => next(e), e.props.tool_use_id, e.props.isExpanded))
  on('ui.render', { component: 'ToolProgress' }, ($, e, next) => folded($, e, () => next(e), e.props.tool_use_id, undefined))
  on('ui.render', { component: 'TurnDuration' }, ($, e, next) => folded($, e, () => next(e), e.requestId, e.props.isExpanded))

  // A group of reads is one line: folded only when every call in it is noise.
  on('ui.render', { component: 'ToolGroup' }, async ($, e, next) => {
    // The non-fullscreen ctrl+o transcript unfolds groups itself.
    if (e.props.isExpanded) return next(e)
    let run = ''
    for (const call of e.props.calls) {
      run = await read($, memberOf(rowAtom, { requestId: String((call as any).tool_use_id) }))
      if (!run) return next(e)
    }
    if (!run || isOpen(await read($, openAtom), run)) return next(e)
    const { Box } = $.ui.resolve(e)
    return <Box />
  })
}
