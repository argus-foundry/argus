import { expect, test, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { createServer, type ServerResponse } from 'node:http';
import { resolve } from 'node:path';

const shell = readFileSync(resolve(__dirname, '../../internal/api/static/decide.html'), 'utf8');

function decision(id: number, subject: string) {
  return {
    id, subject, kind: 'decision', updated_at: 'original',
    body: 'Read this context before choosing a response. '.repeat(25),
    structured: { options: [{ id: 'yes', label: 'Proceed' }, { id: 'wait', label: 'Wait' }] },
  };
}

async function openLiveBoard(page: Page) {
  const boards = new Map([
    [1, [decision(11, 'First decision'), decision(12, 'Second decision')]],
    [2, [decision(21, 'Other board decision')]],
    [3, []],
  ]);
  const clients = new Set<ServerResponse>();
  const invalidation = 'event: invalidate\ndata: {}\n\n';
  const submitted: any[] = [];
  let connected = true;
  const server = createServer(async (req, res) => {
    const path = new URL(req.url!, 'http://localhost').pathname;
    const json = (body: unknown) => res.writeHead(200, { 'Content-Type': 'application/json' }).end(JSON.stringify(body));
    if (path === '/decide') return res.writeHead(200, { 'Content-Type': 'text/html' }).end(shell);
    if (path.endsWith('/decision-session')) return json({ session: 'live-fixture', initial_role_id: 1 });
    if (req.headers.authorization !== 'Bearer live-fixture') return res.writeHead(401).end();
    if (path.endsWith('/decision-events')) {
      if (!connected) return res.writeHead(503).end();
      clients.add(res);
      res.on('close', () => clients.delete(res));
      res.writeHead(200, { 'Content-Type': 'text/event-stream' });
      return res.write(invalidation);
    }
    if (path.endsWith('/decision-navigation')) return json({ roles: [...boards].map(([role_id, items]) => ({
      role_id, orchestrator: ['Release', 'QA', 'Docs'][role_id - 1], coordinator: 'coord',
      decisions: items.filter(item => item.kind === 'decision').length,
      fyis: items.filter(item => item.kind === 'fyi').length,
    })) });
    const role = Number(path.split('/')[4]);
    if (path.endsWith('/decide-items')) return json({ items: boards.get(role) });
    if (path.endsWith('/answers')) {
      let body = '';
      for await (const chunk of req) body += chunk;
      const { answers } = JSON.parse(body);
      submitted.push(...answers);
      const ids = new Set(answers.map((answer: { item_id: number }) => answer.item_id));
      boards.set(role, boards.get(role)!.filter(item => !ids.has(item.id)));
      return json({ results: answers.map((answer: { item_id: number }) => ({ item_id: answer.item_id, outcome: 'resolved' })) });
    }
    res.writeHead(404).end();
  });
  await new Promise<void>(done => server.listen(0, '127.0.0.1', done));
  const address = server.address();
  if (!address || typeof address === 'string') throw new Error('Fixture server has no TCP port');
  try {
    await page.addInitScript(() => {
      Object.defineProperty(navigator, 'clipboard', { value: {
        writeText: async (text: string) => { (window as any).copiedText = text; },
      } });
    });
    await page.goto('http://127.0.0.1:' + address.port + '/decide#t=launch');
    await expect(page.locator('#decision-12')).toBeVisible();
    await expect.poll(() => clients.size).toBe(1);
  } catch (error) {
    server.close();
    server.closeAllConnections();
    throw error;
  }
  return {
    boards, submitted,
    signal() { for (const client of clients) client.write(invalidation); },
    disconnect() {
      connected = false;
      for (const client of clients) client.end();
    },
    reconnect() { connected = true; },
    close() {
      server.close();
      server.closeAllConnections();
    },
  };
}

async function openRail(page: Page) {
  if (page.viewportSize()!.width > 850) return page.locator('#desktop-nav');
  await page.locator('#drawer-trigger').click();
  return page.locator('#phone-nav');
}

test('live arrivals append and update counts while selection, scroll, focus and queued work survive', async ({ page }) => {
  const live = await openLiveBoard(page);
  try {
    await page.locator('#decision-11 input[value="yes"]').click();
    const note = page.locator('#note-12');
    await note.fill('Keep typing here');
    // The selected card and the textarea selection are independent of the tab.
    await note.evaluate((input: HTMLTextAreaElement) => input.setSelectionRange(5, 11));
    const scroll = await page.evaluate(() => window.scrollY);
    live.boards.get(1)!.push(decision(10, 'Arrives without jumping the active card'));
    live.boards.get(3)!.push(decision(31, 'First item for Docs'));
    live.boards.set(2, []);
    live.signal();

    await expect(page.locator('#main .decision[data-key]')).toHaveCount(3);
    expect(await page.locator('#main .decision[data-key]').evaluateAll(cards => cards.map(card => card.id)))
      .toEqual(['decision-11', 'decision-12', 'decision-10']);
    await expect(page.locator('#decision-12')).toHaveClass(/kb-active/);
    await expect(note).toBeFocused();
    await expect(note).toHaveValue('Keep typing here');
    expect(await note.evaluate((input: HTMLTextAreaElement) => [input.selectionStart, input.selectionEnd])).toEqual([5, 11]);
    expect(await page.evaluate(() => window.scrollY)).toBe(scroll);
    await expect(page.locator('#decision-11 .fold-answer')).toContainText('Proceed');
    await expect(page.locator('#tally')).toContainText('1 queued');
    await expect(page.getByRole('tab', { name: 'Decisions, 2 open' })).toHaveAttribute('aria-selected', 'true');
    await expect(page.locator('#updates')).toBeHidden();
    const rail = await openRail(page);
    await expect(rail.getByRole('button', { name: /Docs.*1 decisions/ })).toBeVisible();
    await expect(rail.locator('[data-role="2"]')).toHaveCount(0);
  } finally { live.close(); }
});

test('externally resolved card stays in place with copyable feedback until switching boards', async ({ page }) => {
  const live = await openLiveBoard(page);
  try {
    await page.locator('#decision-12 input[value="yes"]').click();
    await page.locator('#decision-12 .fold-subject').click();
    await page.locator('#note-12').fill('Notes I still need');
    live.boards.set(1, [live.boards.get(1)![0]]);
    live.signal();

    const card = page.locator('#decision-12');
    await expect(card).toContainText('Resolved elsewhere');
    await expect(card).toContainText('Notes I still need');
    await expect(card.getByRole('radio')).toHaveCount(0);
    await expect(page.locator('#tally')).toContainText('0 queued');
    await card.getByRole('button', { name: /Copy/ }).click();
    expect(await page.evaluate(() => (window as any).copiedText)).toContain('Notes I still need');
    await (await openRail(page)).getByRole('button', { name: /^QA/ }).click();
    await expect(card).toHaveCount(0);
    await (await openRail(page)).getByRole('button', { name: /^Release/ }).click();
    await expect(card).toHaveCount(0);
    await page.locator('.unsent-recovery summary').click();
    await expect(page.locator('.unsent-recovery')).toContainText('Notes I still need');
  } finally { live.close(); }
});

test('live authored edits update untouched cards and guard written and queued work', async ({ page }) => {
  const live = await openLiveBoard(page);
  try {
    live.boards.get(1)!.push(decision(13, 'Untouched decision'));
    live.signal();
    await expect(page.locator('#decision-13')).toBeVisible();
    await page.locator('#decision-11 input[value="yes"]').click();
    const note = page.locator('#note-12');
    await note.fill('Preserve this draft');
    live.boards.set(1, live.boards.get(1)!.map((item, n) => ({
      ...item, updated_at: 'edited', subject: 'Updated ' + item.subject, body: 'New situation ' + item.id,
      structured: { options: [{ id: 'yes', label: 'Proceed with update ' + n }] },
    })));
    live.signal();

    for (const id of [11, 12, 13]) await expect(page.locator('#decision-' + id)).toContainText('New situation ' + id);
    await expect(page.locator('#decision-13')).not.toContainText('Changed since you answered');
    await expect(page.locator('#decision-11 input[value="yes"]')).toBeChecked();
    await expect(page.locator('#decision-11')).toContainText('Changed since you answered');
    await expect(page.locator('#decision-12')).toContainText('Changed since you answered');
    await expect(note).toBeFocused();
    await expect(note).toHaveValue('Preserve this draft');
    await expect(page.locator('#tally')).toContainText('1 queued');
    await expect(page.locator('#submit')).toBeDisabled();
    await page.locator('#decision-11').getByRole('button', { name: 'Reconfirm response' }).click();
    await expect(page.locator('#submit')).toBeEnabled();
    await page.locator('#submit').click();
    await expect.poll(() => live.submitted.length).toBe(1);
    expect(live.submitted[0]).toMatchObject({ choice: 'yes', expected_updated_at: 'edited' });
    await expect(note).toHaveValue('Preserve this draft');
  } finally { live.close(); }
});

test('a dropped stream offers reload and reconnect catches up without discarding drafts', async ({ page }) => {
  const live = await openLiveBoard(page);
  try {
    const note = page.locator('#note-12');
    await note.fill('Keep while offline');
    live.disconnect();
    await expect(page.locator('#updates')).toContainText('Live updates paused');
    await expect(page.locator('#updates').getByRole('button', { name: 'Reload' })).toBeVisible();
    live.boards.get(1)!.push(decision(13, 'Arrived offline'));
    live.reconnect();
    await expect(page.locator('#decision-13')).toBeVisible();
    await expect(page.locator('#updates')).toBeHidden();
    await expect(note).toBeFocused();
    await expect(note).toHaveValue('Keep while offline');
  } finally { live.close(); }
});

test('live arrivals preserve an implicit FYI comment and the active card shortcuts', async ({ page }) => {
  const live = await openLiveBoard(page);
  try {
    live.boards.get(1)!.push({ ...decision(41, 'First FYI'), kind: 'fyi' });
    live.signal();
    await page.getByRole('tab', { name: 'FYIs, 1 open' }).click();
    const card = page.locator('#decision-41');
    const note = card.getByRole('textbox');
    await note.fill('Keep my FYI comment');
    await expect(card.getByRole('button', { name: 'Comment', exact: true })).toHaveAttribute('aria-pressed', 'true');
    live.boards.get(1)!.push({ ...decision(40, 'Incoming FYI'), kind: 'fyi' });
    live.signal();

    await expect(page.locator('#decision-40')).toBeVisible();
    await expect(card).toHaveClass(/kb-active/);
    await expect(note).toBeFocused();
    await expect(note).toHaveValue('Keep my FYI comment');
    await expect(page.locator('#tally')).toContainText('1 queued');
    await note.press('Escape');
    await page.keyboard.press('3');
    await expect(card.locator('.fold-answer')).toHaveText('Comment and dismiss · with note');
    await expect(page.getByRole('tab', { name: 'FYIs, 1 open' })).toHaveAttribute('aria-selected', 'true');
  } finally { live.close(); }
});
