import { expect, test, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { createServer, type ServerResponse } from 'node:http';
import { resolve } from 'node:path';
import { decideAssets } from './decide-stream-fixture';

const shell = readFileSync(resolve(__dirname, '../../internal/api/static/decide-sqlite.html'), 'utf8');

function decision(id: number, subject: string) {
  return {
    id, subject, kind: 'decision', updated_at: 'original',
    body: 'Read this context before choosing a response. '.repeat(25),
    structured: { options: [{ id: 'yes', label: 'Proceed' }, { id: 'wait', label: 'Wait' }] },
  };
}

async function openLiveBoard(page: Page, items = [decision(11, 'First decision'), decision(12, 'Second decision')]) {
  const boards = new Map([
    [1, items],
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
    const asset = decideAssets.get(path);
    if (asset) return res.writeHead(200, { 'Content-Type': asset.contentType }).end(readFileSync(asset.path));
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

test.describe('phone touch', () => {
  test.use({ viewport: { width: 390, height: 844 } });
  test.skip(({ isMobile, hasTouch }) => !isMobile || !hasTouch);

  test('options at the bottom of the board accept taps and hand off to the next card', async ({ page }) => {
    const live = await openLiveBoard(page);
    try {
      const first = page.locator('#decision-11');
      const second = page.locator('#decision-12');
      const unlocked = page.locator('body:not([data-answering])');
      const queue = page.locator('#queue');

      for (const card of [first, second]) {
        await expect(queue).toBeInViewport({ ratio: 1 });
        const option = card.locator('.opt-label').getByText('Proceed', { exact: true });
        await option.evaluate(label => label.scrollIntoView({ block: 'end', behavior: 'instant' }));
        // Send the tap at this scroll position. Playwright normally retries
        // around sticky elements, which would hide an intercepted finger tap.
        await option.tap({ force: true });
        await expect(card.locator('.fold-answer')).toHaveText('Proceed');
        if (card === first) {
          await expect(second).toBeFocused();
          await expect(second.locator('.next-tag')).toHaveText('Next question · 2 of 2');
        }
        await expect(unlocked).toBeAttached();
      }
      await expect(page.locator('#tally')).toContainText('2 queued');
      await expect(queue).toBeInViewport({ ratio: 1 });
      if (process.env.DECIDE_SCREENSHOTS) {
        await page.screenshot({ path: resolve(process.env.DECIDE_SCREENSHOTS, test.info().project.name + '-two-answers.png'), animations: 'disabled' });
      }
    } finally { live.close(); }
  });

  test('the waiting card, both arrows, and progress dots accept taps', async ({ page }) => {
    const live = await openLiveBoard(page);
    try {
      const first = page.locator('#decision-11');
      const second = page.locator('#decision-12');
      const heading = second.getByRole('heading');
      await expect(second).toHaveClass(/waiting/);
      await heading.evaluate(title => title.scrollIntoView({ block: 'end', behavior: 'instant' }));
      await heading.tap({ force: true });
      await expect(second).toBeFocused();

      await page.getByRole('button', { name: 'Previous item', exact: true }).tap();
      await expect(first).toBeFocused();
      await page.getByRole('button', { name: 'Next item', exact: true }).tap();
      await expect(second).toBeFocused();
      await page.getByRole('button', { name: 'Question 1 of 2, open', exact: true }).tap();
      await expect(first).toBeFocused();
      await page.getByRole('button', { name: 'Question 2 of 2, open', exact: true }).tap();
      await expect(second).toBeFocused();
    } finally { live.close(); }
  });
});

test('an answer hands focus off and K, the arrows and dots navigate to receipts', async ({ page }, testInfo) => {
  const phone = testInfo.project.use.isMobile;
  if (phone) await page.setViewportSize({ width: 390, height: 844 });
  const firstItem = {
    ...decision(11, 'Choose a release strategy for the desktop workspace'),
    body: 'The release is ready. We can ship it in stages or make it available to everyone at once.',
    structured: {
      options: [
        { id: 'yes', label: 'Roll out in stages', summary: 'Start with the internal team.', upside: 'Catch regressions early', downside: 'Takes another day' },
        { id: 'wait', label: 'Release to everyone', summary: 'Publish the new version immediately.' },
      ],
      recommended: 'yes', reason: 'A short pilot gives us a chance to verify the upgrade path.',
    },
  };
  const live = await openLiveBoard(page, [firstItem, {
    ...firstItem, id: 12, subject: 'How long should the pilot run?',
    body: 'The pilot starts with the internal team. We need enough time for people to try the upgrade and report issues.',
    structured: {
      options: [
        { id: 'yes', label: 'Three business days', summary: 'Collect feedback through Wednesday.', upside: 'Time to try the upgrade', downside: 'Public release moves to Thursday' },
        { id: 'wait', label: 'One business day', summary: 'Check in with the testers tomorrow.' },
      ],
      recommended: 'yes', reason: 'The extra time gives testers two opportunities to try the update.',
    },
  }]);
  try {
    const first = page.locator('#decision-11');
    const next = page.locator('#decision-12');
    const progress = page.locator('#decide-position');
    const unlocked = page.locator('body:not([data-answering])');
    await expect(progress).toHaveText('Question 1 of 2');
    await expect(next).toHaveClass(/waiting/);
    // Playwright can observe focus after the transition has already finished.
    const phoneLayout = phone ? await page.evaluateHandle(() => {
      const read = () => ({
        toolbarTop: document.querySelector('#main .toolbar')!.getBoundingClientRect().top,
        progressBottom: document.querySelector('#decide-progress')!.getBoundingClientRect().bottom,
        scroll: document.querySelector('#board-scroll')!.scrollTop,
        answering: document.body.hasAttribute('data-answering'),
      });
      return {
        during: new Promise<ReturnType<typeof read>>(resolve => {
          const abort = new AbortController();
          document.addEventListener('focusin', event => {
            if (!(event.target instanceof HTMLElement) || event.target.id !== 'decision-12') return;
            abort.abort();
            queueMicrotask(() => resolve(read()));
          }, { signal: abort.signal });
        }),
        read,
      };
    }) : null;
    if (phone) await first.getByText('Roll out in stages', { exact: true }).tap();
    else await first.getByRole('radio', { name: 'Roll out in stages' }).click();
    await expect(next).toBeFocused();
    await expect(next.locator('.next-tag')).toHaveText('Next question · 2 of 2');
    await expect(progress).toHaveText('Question 2 of 2');
    if (phoneLayout) {
      const during = await phoneLayout.evaluate(layout => layout.during);
      expect(during.answering).toBe(true);
      expect(during.scroll).toBeGreaterThan(0);
      expect(during.toolbarTop).toBeGreaterThanOrEqual(during.progressBottom);
    }
    if (process.env.DECIDE_SCREENSHOTS) {
      const prefix = resolve(process.env.DECIDE_SCREENSHOTS, testInfo.project.name);
      await next.evaluate(card => {
        for (const animation of card.getAnimations({ subtree: true })) {
          if (animation.id !== 'decide-arrival') continue;
          animation.currentTime = 260;
          animation.pause();
        }
      });
      await page.screenshot({ path: prefix + '-mid-transition.png' });
      await next.evaluate(card => {
        for (const animation of card.getAnimations({ subtree: true })) {
          if (animation.id === 'decide-arrival') animation.play();
        }
      });
      await expect(unlocked).toBeAttached();
      if (testInfo.project.name === 'desktop') await page.evaluate(() => window.scrollTo(0, 0));
      await page.screenshot({ path: prefix + '-handoff.png', animations: 'disabled' });
    }

    await expect(unlocked).toBeAttached();
    if (phoneLayout) {
      const settled = await phoneLayout.evaluate(layout => layout.read());
      expect(settled.scroll).toBeGreaterThan(0);
      expect(settled.toolbarTop).toBeGreaterThanOrEqual(settled.progressBottom);
    }
    await page.keyboard.press('k');
    await expect(first).toBeFocused();
    await expect(first.locator('.fold-answer')).toHaveText('Roll out in stages');
    await expect(first.locator('.next-tag')).toHaveText('Previous question · 1 of 2');
    await page.getByRole('button', { name: 'Next item', exact: true }).click();
    await expect(next).toBeFocused();
    await page.getByRole('button', { name: 'Question 1 of 2, done', exact: true }).click();
    await expect(first).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(first.getByRole('radio', { name: 'Roll out in stages' })).toBeChecked();
    await next.getByRole('heading').click();
    await expect(next).toBeFocused();
    await expect(next.locator('.next-tag')).toHaveText('Next question · 2 of 2');
  } finally { live.close(); }
});

test('reduced motion keeps the cue and starts no transform animations', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  const live = await openLiveBoard(page);
  try {
    const next = page.locator('#decision-12');
    await expect(next).toHaveCSS('transform', 'none');
    await page.evaluate(() => {
      const original = Element.prototype.animate;
      const animations: Keyframe[][] = [];
      (window as any).decideAnimations = animations;
      Element.prototype.animate = function (frames, options) {
        if (Array.isArray(frames)) animations.push(frames);
        return original.call(this, frames, options);
      };
    });
    await page.keyboard.press('1');
    await expect(next).toBeFocused();
    await expect(next.locator('.next-tag')).toHaveText('Next question · 2 of 2');
    const frames = await page.evaluate(() => (window as any).decideAnimations.flat());
    expect(frames.length).toBeGreaterThan(0);
    expect(frames.every((frame: object) => Object.keys(frame).every(key => key === 'opacity'))).toBe(true);
  } finally { live.close(); }
});

test('the transition absorbs a double click and keeps focus across a live revision', async ({ page }) => {
  const live = await openLiveBoard(page);
  try {
    const first = page.locator('#decision-11');
    const next = page.locator('#decision-12');
    // The fold replaces the card nodes before moving focus to the incoming one.
    await page.evaluate(() => {
      const tryAnswer = (event: FocusEvent) => {
        const card = event.target as HTMLElement;
        if (card.id !== 'decision-12' || !document.body.hasAttribute('data-answering')) return;
        document.removeEventListener('focusin', tryAnswer);
        (window as any).secondAnswerAttempted = true;
        card.querySelector<HTMLInputElement>('input[value="yes"]')!.click();
      };
      document.addEventListener('focusin', tryAnswer);
    });
    await first.getByRole('radio', { name: 'Proceed' }).dblclick();
    await expect(page.locator('body')).toHaveAttribute('data-answering', '');
    const item = live.boards.get(1)![1];
    live.boards.get(1)![1] = { ...item, updated_at: 'live', subject: 'Second decision updated live' };
    live.signal();
    await expect(next.getByRole('heading')).toHaveText('Second decision updated live');
    expect(await page.evaluate(() => (window as any).secondAnswerAttempted)).toBe(true);
    await expect(next).toBeFocused();
    await expect(next.locator('.next-tag')).toHaveText('Next question · 2 of 2');
    await expect(page.locator('.decision.collapsed')).toHaveCount(1);
    await expect(next.getByRole('radio', { name: 'Proceed' })).not.toBeChecked();
    await expect(page.locator('#tally')).toContainText('1 queued');
  } finally { live.close(); }
});

test('live arrivals append and update counts while selection, scroll, focus and queued work survive', async ({ page }) => {
  const live = await openLiveBoard(page);
  try {
    await page.locator('#decision-11 input[value="yes"]').click();
    await expect(page.locator('body')).not.toHaveAttribute('data-answering', '');
    const note = page.locator('#note-12');
    await note.fill('Keep typing here');
    // The selected card and the textarea selection are independent of the tab.
    await note.evaluate((input: HTMLTextAreaElement) => input.setSelectionRange(5, 11));
    const scroll = await page.locator('#board-scroll').evaluate(node => node.scrollTop || window.scrollY);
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
    expect(await page.locator('#board-scroll').evaluate(node => node.scrollTop || window.scrollY)).toBe(scroll);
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
    await expect(page.locator('body')).not.toHaveAttribute('data-answering', '');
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
    await expect(page.locator('body')).not.toHaveAttribute('data-answering', '');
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
