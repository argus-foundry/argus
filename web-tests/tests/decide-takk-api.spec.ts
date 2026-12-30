import { createHash } from 'node:crypto';
import { expect, test } from '@playwright/test';

const port = Number(process.env.ARGUS_DECIDE_TEST_PORT || 17749);
const origin = `http://127.0.0.1:${port}`;
const control = `http://127.0.0.1:${port + 10}`;
const headers = { Authorization: 'Bearer test-token' };

test('opens a task file using only the Decide viewer cookie', async ({ page, request }) => {
  const fixture = await request.post(control + '/test/takk-decision?file=1');
  await expect(fixture).toBeOK();
  const { role_id, item_id } = await fixture.json();
  const link = await request.post(origin + '/api/hera/roles/' + role_id + '/board/decision-link', {
    headers,
    data: { focus_item_id: item_id },
  });
  await expect(link).toBeOK();
  await page.goto(origin + (await link.json()).url);
  const card = page.locator('#decision-' + item_id);
  await card.getByRole('link', { name: '~/test-proj/viewer-report.md', exact: true }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.locator('article')).toContainText('Report from the test task');
  await expect(dialog.getByRole('columnheader')).toHaveText(['Check', 'Result', 'Notes']);
  await expect(dialog.locator('article pre code')).toHaveText('code block line');
  await page.screenshot({ path: test.info().outputPath('decide-markdown.png') });
  const cookies = await page.context().cookies(origin + '/api/local-files/raw');
  expect(cookies.map(cookie => cookie.name)).toContain('argus_decide_file_viewer');
  expect(cookies.map(cookie => cookie.name)).not.toContain('board_review');
  expect(await page.evaluate(() => localStorage.getItem('argus-token'))).toBeNull();
  await dialog.getByRole('button', { name: 'Close', exact: true }).click();
  await card.getByRole('link', { name: '~/test-proj/viewer-page.html', exact: true }).click();
  await expect(dialog.locator('iframe')).toHaveAttribute('sandbox', '');
  await expect(dialog.frameLocator('iframe').getByRole('heading', { name: 'Report in HTML' })).toBeVisible();
  await dialog.getByRole('button', { name: 'Close', exact: true }).click();
  await card.getByRole('link', { name: '~/test-proj/viewer-shot.png', exact: true }).click();
  await dialog.getByRole('button', { name: 'Zoom in' }).click();
  await expect(dialog.getByRole('button', { name: 'Zoom out' })).toBeVisible();
  const image = dialog.getByRole('img', { name: 'viewer-shot.png' });
  const pane = dialog.locator('.local-file-image-pane');
  expect((await image.boundingBox())!.width).toBeGreaterThan((await pane.boundingBox())!.width - 20);
  await page.screenshot({ path: test.info().outputPath('decide-zoom.png') });
  await dialog.getByRole('button', { name: 'Close', exact: true }).click();
  // A file in a configured write folder, under a hidden directory.
  await card.getByRole('link', { name: '~/.sketch/staging/foo/report.html', exact: true }).click();
  await expect(dialog.frameLocator('iframe').getByRole('heading', { name: 'Staged sketch report' })).toBeVisible();
  await dialog.getByRole('button', { name: 'Close', exact: true }).click();
  // An absolute path in backticks is a link inside its code span.
  await card.locator('code').getByRole('link', { name: /^\/.*\/viewer-note\.txt$/ }).click();
  await expect(dialog).toContainText('short note');
  const close = dialog.getByRole('button', { name: 'Close', exact: true });
  const before = (await close.boundingBox())!.y;
  await dialog.getByRole('button', { name: 'File details' }).click();
  await expect(dialog.getByRole('button', { name: 'Copy path', exact: true })).toBeVisible();
  expect((await close.boundingBox())!.y).toBeLessThan(before - 1);
  await page.screenshot({ path: test.info().outputPath('decide-close-menu.png') });
  // One press, with the menu still open.
  if (test.info().project.use.hasTouch) await close.tap();
  else await close.click();
  await expect(dialog).toBeHidden();
});

test('renders Markdown in a decision body', async ({ page, request }) => {
  const fixture = await request.post(control + '/test/takk-decision?markdown=1');
  await expect(fixture).toBeOK();
  const { role_id, item_id } = await fixture.json();
  const link = await request.post(origin + '/api/hera/roles/' + role_id + '/board/decision-link', {
    headers,
    data: { focus_item_id: item_id },
  });
  await expect(link).toBeOK();
  await page.goto(origin + (await link.json()).url);
  const card = page.locator('#decision-' + item_id);
  await expect(card.locator('.md em')).toHaveText(['italic', 'underscored']);
  await expect(card.getByRole('columnheader')).toHaveText(['Check', 'Result', 'Notes']);
  await expect(card.locator('.md-alert-warning')).toContainText('Do not deploy yet.');
  await expect(card.locator('.md ul ul ol li')).toHaveText('innermost');
  const evidence = card.getByText('Hidden evidence line.');
  await expect(evidence).toBeHidden();
  await card.locator('.md summary').click();
  await expect(evidence).toBeVisible();
  // The table scrolls inside itself; the page does not.
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  await page.screenshot({ path: test.info().outputPath('decide-full-markdown.png'), fullPage: true });
  await card.locator('code').getByRole('link', { name: /^\/.*\/viewer-note\.txt$/ }).click();
  await expect(page.getByRole('dialog')).toContainText('short note');
});

test('answers a decision through the Argus proxy and reopens it in history', async ({ page, request }) => {
  const fixture = await request.post(control + '/test/takk-decision');
  expect(fixture.ok(), await fixture.text()).toBe(true);
  const { role_id, item_id } = await fixture.json();

  const launch = async () => {
    const response = await request.post(`${origin}/api/hera/roles/${role_id}/board/decision-link`, {
      headers,
      data: { focus_item_id: item_id },
    });
    expect(response.ok(), await response.text()).toBe(true);
    const data = await response.json();
    expect(data.url).toMatch(/^\/decide#ticket=/);
    return origin + data.url;
  };

  await page.addInitScript(() => localStorage.setItem('argus-token', 'test-token'));
  await page.goto(origin);
  const [navigation] = await Promise.all([
    page.waitForResponse(response => response.url() === origin + '/decide'),
    page.locator('#decide-entry-button').click(),
  ]);
  expect(navigation.headers()['cache-control']).toBe('no-store');
  const card = page.locator('#decision-' + item_id);
  await expect(card).toContainText('Approve the release');
  await expect(card.getByRole('link', { name: 'release notes', exact: true })).toHaveAttribute('href', 'https://example.com/releases');
  // Takk folds the header tools into a menu at 720px and below.
  const menu = page.locator('#header-menu-btn');
  const folded = page.viewportSize()!.width <= 720;
  if (folded) await menu.click();
  await expect(page.getByRole('link', { name: 'Back to Argus' })).toHaveAttribute('href', origin + '/');
  if (folded) await menu.click();
  await expect(page).not.toHaveURL(/ticket=/);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
    await page.evaluate(() => window.innerWidth),
  );

  await card.getByText('Ship', { exact: true }).click();
  const submission = page.waitForResponse(response =>
    response.request().method() === 'POST' && /\/api\/v1\/boards\/\d+\/responses$/.test(response.url()),
  );
  await page.locator('#submit').click();
  const answer = await submission;
  expect(answer.ok(), await answer.text()).toBe(true);
  const persisted = await page.request.get(`${origin}/api/v1/items/${item_id}`);
  await expect(persisted).toBeOK();
  expect(await persisted.json()).toMatchObject({ terminal: true, choice: 'ship' });

  const history = page.waitForResponse(response =>
    response.ok() && response.url().includes('include_closed=true'),
  );
  await page.goto(await launch());
  await history;
  await expect(page.locator('#board-history').locator(card)).toContainText('Approve the release');
});

test('picks up a decision posted while the browser session is open', async ({ page, request }) => {
  const first = await request.post(control + '/test/takk-decision');
  await expect(first).toBeOK();
  const { role_id, item_id } = await first.json();
  const link = await request.post(origin + '/api/hera/roles/' + role_id + '/board/decision-link', { headers });
  await expect(link).toBeOK();
  await page.goto(origin + (await link.json()).url);
  await expect(page.locator('#decision-' + item_id)).toBeVisible();

  const later = await request.post(control + '/test/takk-decision');
  await expect(later).toBeOK();
  await expect(page.locator('#decision-' + (await later.json()).item_id)).toBeVisible();
});

test('pastes a screenshot into the Projects board frame and reads the receipt image', async ({ page, request }) => {
  test.skip(page.viewportSize()!.width < 1000, 'Projects frames Decide on wide layouts');
  const fixture = await request.post(control + '/test/takk-decision?file=1');
  await expect(fixture).toBeOK();
  const { item_id } = await fixture.json();

  await page.goto(origin);
  await page.getByRole('textbox', { name: 'API Token' }).fill('test-token');
  await page.getByRole('button', { name: 'Connect' }).click();
  await page.locator('[data-tab="hera"]').click();
  await page.locator('#pj-tree [data-a="board"]').filter({ hasText: 'demo-orch' }).click();
  const frame = page.frameLocator('#pj-pane iframe');
  const card = frame.locator('#decision-' + item_id);
  await card.getByRole('link', { name: '~/test-proj/viewer-report.md', exact: true }).click();
  const viewer = frame.getByRole('dialog', { name: 'viewer-report.md' });
  await expect(viewer.locator('article')).toContainText('Report from the test task');
  await viewer.getByRole('button', { name: 'Close', exact: true }).click();
  await card.getByText('Ship', { exact: true }).click();
  await expect(card).toHaveClass(/\bcollapsed\b/);
  await expect(frame.locator('body')).not.toHaveAttribute('data-answering', '');
  await card.getByText('Approve the release', { exact: true }).click();

  const upload = page.waitForResponse(response =>
    response.request().method() === 'PUT' && response.url().includes(`/items/${item_id}/reply-attachments/`),
  );
  const screenshotWidth = 1200;
  const screenshot = await card.locator('textarea').evaluate(async (textarea, width) => {
    const open = indexedDB.open.bind(indexedDB);
    indexedDB.open = (name, version) => {
      if (name === 'decide-reply-images') {
        document.documentElement.dataset.testDraftStorageRefused = 'true';
        throw new DOMException('Draft storage unavailable', 'SecurityError');
      }
      return open(name, version);
    };
    const canvas = document.createElement('canvas');
    canvas.width = canvas.height = width;
    const context = canvas.getContext('2d', { alpha: false })!;
    const pixels = context.createImageData(width, width);
    for (let offset = 0; offset < pixels.data.length; offset += 65536) {
      crypto.getRandomValues(pixels.data.subarray(offset, offset + 65536));
    }
    for (let offset = 3; offset < pixels.data.length; offset += 4) {
      pixels.data[offset] = 255;
    }
    context.putImageData(pixels, 0, 0);
    const image = await new Promise<Blob>((resolve, reject) => {
      canvas.toBlob(blob => blob ? resolve(blob) : reject(new Error('Could not encode screenshot')), 'image/png');
    });
    const clipboardData = new DataTransfer();
    clipboardData.items.add(new File([image], 'screenshot.png', { type: 'image/png' }));
    textarea.dispatchEvent(new ClipboardEvent('paste', { clipboardData, bubbles: true, cancelable: true }));
    const hash = await crypto.subtle.digest('SHA-256', await image.arrayBuffer());
    return { size: image.size, hash: Array.from(new Uint8Array(hash)) };
  }, screenshotWidth);
  expect(screenshot.size).toBeGreaterThan(2.5 * 1024 * 1024);
  expect((await upload).status()).toBe(204);
  await expect(frame.locator('html')).toHaveAttribute('data-test-draft-storage-refused', 'true');
  const preview = card.locator('.reply-images img');
  await expect.poll(() => preview.evaluate(img => (img as HTMLImageElement).naturalWidth)).toBe(screenshotWidth);

  const submit = page.waitForResponse(response =>
    response.request().method() === 'POST' && /\/api\/v1\/boards\/\d+\/responses$/.test(response.url()),
  );
  await frame.locator('#submit').click();
  const response = await submit;
  expect(response.ok(), await response.text()).toBe(true);
  const { results: [{ receipt }] } = await response.json();
  expect(receipt.attachments).toEqual([expect.objectContaining({ media_type: 'image/png', size: screenshot.size })]);
  const receiptImage = response.url().replace(/\/responses$/, '') +
    `/receipts/${receipt.principal_id}/${receipt.action_id}/attachments/${receipt.attachments[0].id}`;
  expect((await request.get(receiptImage, { headers })).status()).toBe(401);
  const image = await page.request.get(receiptImage);
  await expect(image).toBeOK();
  expect(image.headers()['content-type']).toBe('image/png');
  expect(createHash('sha256').update(await image.body()).digest()).toEqual(Buffer.from(screenshot.hash));
});

for (const kind of ['action', 'todo']) test(`sends back an item of kind ${kind} through the Argus proxy and tells the agent it is not done`, async ({ page, request }) => {
  const fixture = await request.post(control + `/test/takk-decision?${kind}=1`);
  await expect(fixture).toBeOK();
  const { role_id, item_id } = await fixture.json();
  const link = await request.post(origin + '/api/hera/roles/' + role_id + '/board/decision-link', {
    headers,
    data: { focus_item_id: item_id },
  });
  await expect(link).toBeOK();
  await page.goto(origin + (await link.json()).url);
  await page.locator(`[data-tab="${kind}"]`).click();
  const card = page.locator('#decision-' + item_id);
  const sendBack = card.locator('[data-response="send_back"]');

  // Without a reason nothing can be sent.
  await sendBack.click();
  await expect(card.getByRole('alert')).toContainText('Add a reason to send this back');
  await expect(page.locator('#submit')).toBeDisabled();

  const reason = `Cannot do this ${kind}: I have no access to that host.`;
  await page.locator('#note-' + item_id).fill(reason);
  const submission = page.waitForResponse(response =>
    response.request().method() === 'POST' && /\/api\/v1\/boards\/\d+\/responses$/.test(response.url()),
  );
  await page.locator('#submit').click();
  const answer = await submission;
  expect(answer.ok(), await answer.text()).toBe(true);
  await expect(card.locator('.sent-back')).toContainText(kind === 'todo' ? 'Sent back — not started, not done' : 'Sent back — not done');
  await expect(card.locator('.sent-back')).toContainText(reason);
  await expect(card.locator('[data-act="defer"]')).toHaveCount(0);
  const persisted = await page.request.get(`${origin}/api/v1/items/${item_id}`);
  await expect(persisted).toBeOK();
  expect(await persisted.json()).toMatchObject({ terminal: false });
  const shots = process.env.ARGUS_SCREENSHOT_DIR;
  if (shots) await page.screenshot({ path: `${shots}/decide-sent-back-${kind}-${test.info().project.name}.png` });

  await expect.poll(async () => {
    const response = await request.get(`${control}/test/takk-notices?role_id=${role_id}`);
    const messages: { tldr?: string; body?: string; Tldr?: string; Body?: string }[] = (await response.json()) ?? [];
    return messages.map(m => `${m.tldr ?? m.Tldr}\n${m.body ?? m.Body}`).join('\n');
  }).toMatch(new RegExp(`SENT BACK ${kind} #${item_id}: ${kind === 'todo' ? 'not started, ' : ''}NOT done[\\s\\S]*Reason: ${reason}`));
});

test('counts only decisions, FYIs and actions as items left', async ({ page, request }) => {
  const fixture = await request.post(control + '/test/takk-decision?items_left=1');
  expect(fixture.ok(), await fixture.text()).toBe(true);
  const { role_id, decision } = await fixture.json();
  const link = await request.post(origin + '/api/hera/roles/' + role_id + '/board/decision-link', {
    headers,
    data: { focus_item_id: decision },
  });
  await expect(link).toBeOK();
  await page.goto(origin + (await link.json()).url);
  await expect(page.locator('#decision-' + decision)).toBeVisible();
  // The todo and the task are on the board, and neither is waiting on the
  // person. Nor is the action whose trigger is pending, which stays in its tab.
  await expect(page.locator('[data-tab="todo"] .count-badge')).toHaveText('1');
  await expect(page.locator('[data-tab="action"] .count-badge')).toHaveText('2');
  await expect(page.locator('.hero-stat')).toHaveAttribute('aria-label', '3 items left, 0 queued');
  const shots = process.env.ARGUS_SCREENSHOT_DIR;
  if (shots) await page.screenshot({ path: `${shots}/decide-items-left-${test.info().project.name}.png` });
});

test('Argus marks a blocker until it is dealt with, read or not', async ({ page, request }) => {
  const fixture = await request.post(control + '/test/takk-decision?action=1');
  await expect(fixture).toBeOK();
  const { role_id, item_id } = await fixture.json();
  const board = `${origin}/api/hera/roles/${role_id}/board`;
  const itemsOn = async (url: string) => (await (await request.get(url, { headers })).json()).items as
    { id: number; updated_at: string; blocker?: boolean }[];
  const put = async (url: string, data: object) => expect(await request.put(url, { headers, data })).toBeOK();
  const counts = async () => await (await request.get(origin + '/api/hera/board/decision-counts', { headers })).json();

  await page.addInitScript(() => localStorage.setItem('argus-token', 'test-token'));
  const shot = async (state: string) => {
    await page.screenshot({ path: test.info().outputPath(`blockers-${state}.png`) });
  };
  const open = async () => {
    await page.goto(origin + '/');
    await expect(page.locator('#decide-count')).toHaveText(/^\d+$/);
    await page.locator('.tab[data-tab="hera"]').click();
    return page.locator('#pj-tree .pj-row.coord', { hasText: 'demo-orch' });
  };
  const badge = page.locator('#decide-blocking');

  let row = await open();
  await expect(badge).toHaveAccessibleName(/^\d+ blocking$/);
  await expect(row.locator('.pj-blk')).toHaveAccessibleName(/^\d+ blocking$/);
  // The button holds both numbers without spilling over the next tab.
  const spill = await page.locator('#decide-entry-button').evaluate(el => el.scrollWidth - el.clientWidth);
  expect(spill).toBeLessThanOrEqual(0);
  await shot('unread');

  for (const item of await itemsOn(board)) {
    const current = (await itemsOn(board)).find(i => i.id === item.id)!;
    await put(`${board}/${item.id}/read-state`, { read: true, expected_updated_at: current.updated_at });
  }
  row = await open();
  await expect(badge).toBeVisible();
  await expect(row.locator('.pj-blk')).toBeVisible();
  await expect(row.locator('.pj-env')).toHaveCount(0);
  expect((await itemsOn(board)).find(i => i.id === item_id)!.blocker).toBe(true);
  await shot('read');

  // Defer every blocker on every board: nothing extra is left anywhere.
  for (const owner of (await counts()).roles.filter((r: { blocking?: number }) => r.blocking)) {
    const url = `${origin}/api/hera/roles/${owner.role_id}/board`;
    for (const item of (await itemsOn(url)).filter(i => i.blocker)) {
      await put(`${url}/${item.id}/defer`, { deferred: true, expected_updated_at: item.updated_at });
    }
  }
  row = await open();
  await expect(row).toBeVisible();
  await expect(badge).toBeHidden();
  await expect(row.locator('.pj-blk')).toHaveCount(0);
  await shot('none');
});
