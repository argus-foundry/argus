// The hooks end to end in the test kit. Invented fixtures only.
import { expect, test } from 'claude-code/testing'

const row = (uuid: string, door: string, type: string, origin: object, content: object[]) => ({ uuid, door, origin, message: { type, role: type, content } }) as any
const person = (uuid: string) => row(uuid, 'prompt', 'user', { kind: 'composer' }, [{ type: 'text', text: 'what is up with the foo?' }])
const delivery = (uuid: string) => row(uuid, 'prompt', 'user', { kind: 'composer' }, [{ type: 'text', text: '[hera from w] done' }])
const reply = (uuid: string, text: string) => row(uuid, 'response', 'assistant', { kind: 'model', model: 'm' }, [{ type: 'text', text }])
const at = (component: string, requestId: string, props: object) => ({ plugin: 'argus-fold', surface: 'terminal', component, requestId, props }) as any

test('a noise run draws as one line, a press expands it, ctrl+o keeps every row', async ($, on) => {
  on('ui.render', ($, e) => {
    const { Text } = $.ui.resolve(e)
    return <Text>engine row {e.requestId}</Text>
  })
  for (const r of [person('p0'), reply('a0', 'hi'), delivery('n1'), reply('a1', 'noted')]) await $.session.append(r)

  const head = await $.ui.mount(at('UserMessage', 'n1', { text: '[hera from w] done', origin: { kind: 'composer' }, isExpanded: false }))
  const answer = await $.ui.mount(at('AssistantMessage', 'a1', { text: 'noted', isFirstOfReply: true }))
  expect((await head.find({ type: 'Button' }))?.text).toContain('Argus managed 1 thing')
  expect(await head.find({ type: 'Text', text: /engine row/ })).toBeUndefined()
  expect(await answer.find({ type: 'Text' })).toBeUndefined()

  await head.press({ key: 'fold:n1' })
  expect(await head.find({ type: 'Text', text: /engine row n1/ })).toBeDefined()
  expect(await answer.find({ type: 'Text', text: /engine row a1/ })).toBeDefined()

  await head.unmount()
  const transcript = await $.ui.mount(at('UserMessage', 'n1', { text: '[hera from w] done', origin: { kind: 'composer' }, isExpanded: true }))
  expect(await transcript.find({ type: 'Button' })).toBeUndefined()
  const visible = await $.ui.mount(at('AssistantMessage', 'a0', { text: 'hi', isFirstOfReply: true }))
  expect(await visible.find({ type: 'Text', text: /engine row a0/ })).toBeDefined()
})
