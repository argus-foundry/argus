// Decides whether a turn the person did not start deserves a "consider the
// board" hint. Pure: the inputs are the session transcript (JSONL), the time
// and the thresholds. It never touches `$`. Rows it does not recognise are
// ignored.
//
// Ported from Takk's plugin/hooks/hint.ts (argus-foundry/takk 574235a, v1.3.0).
// Keep it close to the original so a later Takk change can be re-applied; the
// local differences are marked ARGUS.

export type HintInput = {
  /** The transcript, or its tail, as written before the starting turn's own prompt row. */
  transcript: string
  /** Milliseconds since the epoch. */
  now: number
  /** The away trigger needs at least this many consecutive turns with no message from the person, counting the starting one. */
  turns: number
  /** …and their last message to be more than this many minutes old. */
  awayMinutes: number
  /** The product name the hint uses. */
  product: string
}

export type Hint = { trigger: 'unanswered' | 'away'; text: string; turns: number; awayMinutes: number }

/** What the transcript says happened since the person last spoke. */
export type History = {
  sawPerson: boolean
  /** When the person last spoke, else the first row read. */
  awaySince: number | undefined
  /** Finished or running turns the person did not start. */
  automatedTurns: number
  /** What the agent's last reply asked, when it asked something. */
  question: string | undefined
  posted: boolean
  hinted: boolean
}

/** `prompt.submit` origins that no person typed. `sdk` and `channel` may carry a person's words, so they are not here. */
const AUTOMATED = new Set(['task-notification', 'scheduled-trigger', 'plugin', 'peer', 'peer-send-message', 'projects-relay', 'coordinator', 'observer', 'observer-activity', 'auto-continuation', 'unclassified'])

export function isAutomatedOrigin(kind: string): boolean {
  return AUTOMATED.has(kind)
}

// ARGUS: Claude Code records text Argus types into the terminal as the person's
// (origin "human"), so it is recognised by what it says. The delivery marker
// counts only on a line of its own: a person may mention it in a sentence. The
// last pattern is the notifier's note beside possibly unsent composer text
// (internal/notify abandonedDraftAnnotation).
const NOTICE = [/^\s*(\[argus\]|\[hera from )/, /^\[argus-delivery:[^\]\n]+\]\s*$/m, /Argus notice: the user may have left unsent text in this composer\./]

export function isArgusNotice(text: string): boolean {
  return NOTICE.some(pattern => pattern.test(text))
}

/** Whether this submission was started by something other than the person. */
export function startsUnattended(kind: string, text: string): boolean {
  return isAutomatedOrigin(kind) || (kind === 'composer' && isArgusNotice(text))
}

const textOf = (content: unknown): string =>
  typeof content === 'string' ? content : Array.isArray(content) ? content.map(block => (block?.type === 'text' ? String(block.text ?? '') : '')).join('\n') : ''

const PERSON = new Set(['human', 'bridge', 'slack-ping'])
/** Rows with no origin that only a person at the keyboard writes: local commands, `!` input and Esc. */
const KEYBOARD = /^\s*(<command-name>|<command-message>|<bash-input>|\[Request interrupted by user)/
const BOARD_WRITE = /(^|_)board_(post|update)$/
const HINTED = /Consider using the \S+ board if it makes sense/

type Block = { type?: string; text?: string; id?: string; name?: string; input?: any; tool_use_id?: string; is_error?: boolean }

export function readHistory(transcript: string): History {
  let firstAt: number | undefined
  let lastPersonAt: number | undefined
  let sawPerson = false
  let automatedTurns = 0
  let isStarting = false
  let asked: string | undefined
  let finalText = ''
  let hinted = false
  const questions = new Set<string>()
  const writes = new Set<string>()

  const personSpoke = (at: number | undefined) => {
    sawPerson = true
    lastPersonAt = at ?? lastPersonAt
    automatedTurns = 0
    isStarting = false
    asked = undefined
    finalText = ''
    hinted = false
    writes.clear()
  }

  for (const line of transcript.split('\n')) {
    let row: any
    try {
      row = JSON.parse(line)
    } catch {
      continue
    }
    if (row === null || typeof row !== 'object' || row.isSidechain) continue
    const parsed = Date.parse(row.timestamp)
    const at = Number.isNaN(parsed) ? undefined : parsed
    firstAt ??= at

    if (row.type === 'attachment') {
      const a = row.attachment
      // ARGUS: a notice typed during a running turn is not the person.
      if (a?.type === 'queued_command' && PERSON.has(a.origin?.kind) && !isArgusNotice(textOf(a.prompt))) personSpoke(at)
      if (a?.type === 'hook_additional_context' && HINTED.test(String(a.content))) hinted = true
      continue
    }
    const content = row.message?.content
    const blocks: Block[] = Array.isArray(content) ? content : typeof content === 'string' ? [{ type: 'text', text: content }] : []

    if (row.type === 'assistant') {
      if (row.isApiErrorMessage) continue
      for (const block of blocks) {
        if (block.type !== 'text' && block.type !== 'tool_use') continue
        if (isStarting) {
          isStarting = false
          automatedTurns += 1
          asked = undefined
        }
        if (block.type === 'text') {
          finalText = block.text ?? ''
          continue
        }
        finalText = ''
        if (block.name === 'AskUserQuestion') {
          questions.add(block.id ?? '')
          asked = String(block.input?.questions?.[0]?.question ?? '')
        }
        if (BOARD_WRITE.test(block.name ?? '')) writes.add(block.id ?? '')
      }
      continue
    }
    if (row.type !== 'user') continue

    const results = blocks.filter(block => block.type === 'tool_result')
    if (results.length > 0) {
      for (const result of results) {
        const id = result.tool_use_id ?? ''
        if (result.is_error) writes.delete(id)
        const answered = questions.has(id) && !result.is_error && row.toolUseResult?.afkTimeoutMs === undefined
        if (answered || row.toolDenialKind === 'user-rejected') personSpoke(at)
      }
      continue
    }
    if (row.isCompactSummary || row.turnCompanion) continue
    const kind: string | undefined = row.origin?.kind
    // ARGUS: a typed notice starts an automated turn.
    if (kind !== undefined && PERSON.has(kind) && !isArgusNotice(textOf(content))) {
      personSpoke(at)
    } else if (kind === undefined && !row.isMeta && !row.promptSource && KEYBOARD.test(blocks[0]?.text ?? '')) {
      personSpoke(at)
    } else if (kind !== undefined || row.promptSource === 'system' || row.promptSource === 'sdk') {
      isStarting = true
    }
  }

  return {
    sawPerson,
    awaySince: lastPersonAt ?? firstAt,
    automatedTurns,
    question: asked ?? trailingQuestion(finalText),
    posted: writes.size > 0,
    hinted,
  }
}

/** The closing sentence of a reply that ends with a question mark. */
function trailingQuestion(text: string): string | undefined {
  const trimmed = text.replace(/[\s*_`"'”’)\]]+$/, '')
  if (!/[?？]$/.test(trimmed)) return undefined
  return (trimmed.split(/\n|(?<=[.!?])\s+/).pop() ?? '').replace(/^[\s>#*_`-]+/, '')
}

function quote(question: string): string {
  const plain = question.replace(/[<>"]/g, '').replace(/\s+/g, ' ').trim()
  return plain.length > 100 ? `${plain.slice(0, 99)}…` : plain
}

/** Call only when the starting turn was not started by the person. */
export function decideHint({ transcript, now, turns, awayMinutes, product }: HintInput): Hint | undefined {
  const history = readHistory(transcript)
  if (history.posted) return undefined
  const turn = history.automatedTurns + 1
  const minutes = history.awaySince === undefined ? 0 : (now - history.awaySince) / 60_000
  const hint = (trigger: Hint['trigger'], reason: string): Hint => ({
    trigger,
    turns: turn,
    awayMinutes: Math.floor(minutes),
    text: `Consider using the ${product.charAt(0).toUpperCase()}${product.slice(1)} board if it makes sense to do so. ${reason}`,
  })
  if (history.question !== undefined) return hint('unanswered', `Your question "${quote(history.question)}" got no reply.`)
  if (!history.hinted && turn >= turns && minutes > awayMinutes) return hint('away', `No message from the user in ${turn} turns (${Math.floor(minutes)} minutes).`)
  return undefined
}
