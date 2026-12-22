// Pure classifier: which transcript rows are Argus noise, and which run folds
// them. No `$` here. Fed the same events live (session.append) and on resume
// (the transcript JSONL).
//
// Fail open everywhere: a row is folded only after a delivery has been
// positively identified, and anything unrecognised is left visible.
import type { Run } from '../types'

export type Origin = { kind?: string; name?: string }
export type Tool = { id: string; name: string; input?: unknown }
export type FoldEvent =
  | { type: 'prompt'; id: string; origin: Origin; text: string; midTurn: boolean }
  | { type: 'assistant'; id: string; hasText: boolean; tools: Tool[] }
  | { type: 'toolResult'; results: { id: string; isError: boolean }[] }
  | { type: 'turnEnd'; id: string }
  | { type: 'person' }

export type FoldState = {
  noise: boolean
  run: string | null
  seenPrompt: boolean
  runs: Map<string, Run>
  rows: Map<string, string>
  /** board posts awaiting their result, and tools that ask the person */
  needs: Map<string, string>
  asks: Set<string>
}

export type Changes = { rows: [string, string][]; runs: [string, Run][] }

export const initial = (): FoldState => ({ noise: false, run: null, seenPrompt: false, runs: new Map(), rows: new Map(), needs: new Map(), asks: new Set() })

const PERSON = new Set(['composer', 'human', 'bridge', 'slack-ping'])
const TYPED = /^\s*(\[argus\]|\[hera from |\[argus-delivery:[^\]\n]+\])/
const MARKER = /^\[argus-delivery:[^\]\n]+\]\s*$/m
/** internal/notify abandonedDraftAnnotation: the text may hold the person's own unsent words. */
const DRAFT = /the user may have left unsent text in this composer/

/** The frame the live hook sees around a message typed while a turn runs. The transcript stores it bare. */
const MIDTURN = /^\s*<system-reminder>\s*The user sent a new message while you were working:\n/

/** Whether this prompt row is something Argus delivered. */
export function isArgusDelivery(origin: Origin, framed: string): boolean {
  if (DRAFT.test(framed)) return false
  const text = framed.replace(MIDTURN, '')
  // Bridge deliveries are submitted by a plugin; the stored row carries the engine's frame first.
  if (origin.kind === 'plugin') return MARKER.test(text)
  // Text Argus types through the PTY is recorded as the person's; only a LEADING marker counts.
  if (origin.kind === 'composer' || origin.kind === 'human') return TYPED.test(text)
  return false
}

export function needsPerson(tool: Tool): boolean {
  if (!/(^|_)hera_board_post$/.test(tool.name)) return false
  const input = (tool.input ?? {}) as { kind?: unknown; blocking?: unknown }
  return input.kind === 'decision' || (input.kind === 'action' && input.blocking === true)
}

const ASKS = new Set(['AskUserQuestion', 'ExitPlanMode'])

export function step(state: FoldState, event: FoldEvent): Changes {
  const changes: Changes = { rows: [], runs: [] }
  const touchRun = (id: string, patch: (run: Run) => void) => {
    const run = { ...(state.runs.get(id) ?? { count: 0, needs: 0 }) }
    patch(run)
    state.runs.set(id, run)
    changes.runs.push([id, run])
  }
  const fold = (key: string) => {
    state.run ??= key
    state.rows.set(key, state.run)
    changes.rows.push([key, state.run])
  }
  const show = () => {
    state.run = null
  }
  const speak = () => {
    state.noise = false
    show()
  }

  switch (event.type) {
    case 'person':
      state.seenPrompt = true
      speak()
      break
    case 'prompt': {
      const isFirst = !state.seenPrompt
      state.seenPrompt = true
      // The opening prompt carries the coordinator's orientation and often the person's goal.
      if (!isFirst && isArgusDelivery(event.origin, event.text)) {
        // Mid-turn, a delivery does not change what the running turn is answering.
        if (!event.midTurn) state.noise = true
        fold(event.id)
        touchRun(state.run!, run => void run.count++)
        break
      }
      // A background notice landing inside a turn does not change whose turn it is.
      if (event.midTurn && !PERSON.has(event.origin.kind ?? '') && /^\s*<(system-reminder|task-notification)>/.test(event.text)) break
      speak()
      break
    }
    case 'assistant': {
      if (!state.noise) {
        if (event.hasText || event.tools.length > 0) show()
        break
      }
      if (event.hasText) fold(event.id)
      for (const tool of event.tools) {
        // A question to the person is never folded.
        if (ASKS.has(tool.name)) {
          state.asks.add(tool.id)
          show()
          continue
        }
        fold(tool.id)
        if (needsPerson(tool)) state.needs.set(tool.id, state.run!)
      }
      break
    }
    case 'toolResult':
      for (const result of event.results) {
        if (state.asks.delete(result.id)) speak()
        const run = state.needs.get(result.id)
        if (run !== undefined) {
          state.needs.delete(result.id)
          if (!result.isError) touchRun(run, r => void r.needs++)
        }
      }
      break
    case 'turnEnd':
      if (state.noise) fold(event.id)
      else show()
      break
  }
  return changes
}

export function summary(run: Run, isOpen: boolean): string {
  const things = run.count === 1 ? '1 thing' : `${run.count} things`
  const needs = run.needs > 0 ? ` · ${run.needs} ${run.needs === 1 ? 'needs' : 'need'} you` : ''
  return `${isOpen ? '▾' : '▸'} Argus managed ${things}${needs} (click or /argus-fold)`
}

const textOf = (content: unknown): string =>
  typeof content === 'string' ? content : Array.isArray(content) ? content.map((b: any) => (b?.type === 'text' ? String(b.text ?? '') : '')).filter(Boolean).join('\n') : ''

export function assistantEvent(id: string, content: any[]): FoldEvent {
  return {
    type: 'assistant',
    id,
    hasText: content.some(b => b?.type === 'text' && String(b.text ?? '').trim() !== ''),
    tools: content.filter(b => b?.type === 'tool_use').map(b => ({ id: String(b.id), name: String(b.name), input: b.input })),
  }
}

export function resultEvent(content: any[]): FoldEvent | undefined {
  const results = content.filter(b => b?.type === 'tool_result').map(b => ({ id: String(b.tool_use_id), isError: b.is_error === true }))
  return results.length > 0 ? { type: 'toolResult', results } : undefined
}

/** One transcript JSONL row, as the events the live hook would have seen. */
export function fromTranscript(row: any): FoldEvent | undefined {
  if (row === null || typeof row !== 'object' || row.isSidechain) return undefined
  const id = String(row.uuid ?? '')
  if (row.type === 'attachment') {
    const a = row.attachment
    if (a?.type !== 'queued_command' || a.commandMode === 'task-notification') return undefined
    return { type: 'prompt', id, origin: a.origin ?? {}, text: textOf(a.prompt), midTurn: true }
  }
  if (row.type === 'system') {
    if (row.subtype === 'turn_duration') return { type: 'turnEnd', id }
    if (row.subtype === 'compact_boundary') return { type: 'person' }
    if (row.subtype === 'local_command') return String(row.content ?? '').includes('<command-name>') && !String(row.content).includes('argus-fold') ? { type: 'person' } : undefined
    return undefined
  }
  const content = row.message?.content
  if (row.type === 'assistant') return Array.isArray(content) ? assistantEvent(id, content) : undefined
  if (row.type !== 'user') return undefined
  const result = Array.isArray(content) ? resultEvent(content) : undefined
  if (result) return result
  if (row.isCompactSummary) return { type: 'person' }
  if (row.isMeta && !row.origin) return undefined
  return { type: 'prompt', id, origin: row.origin ?? {}, text: textOf(content), midTurn: false }
}
