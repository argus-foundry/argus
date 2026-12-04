import { expect, type Page } from '@playwright/test';
import { test, serveDecideShell } from './decide-stream-fixture';

const decision = {
  id: 11, kind: 'decision', updated_at: 'revision',
  subject: 'Choose a release strategy for the desktop workspace',
  body: 'The release is ready. We can ship it in stages or make it available to everyone at once.',
  structured: {
    options: [
      { id: 'staged', label: 'Roll out in stages', summary: 'Start with the internal team.', upside: 'Catch regressions early', downside: 'Takes another day' },
      { id: 'all', label: 'Release to everyone', summary: 'Publish the new version immediately.' },
    ],
    recommended: 'staged', reason: 'A short pilot will give us a chance to verify the upgrade path.',
  },
};
const fyi = { id: 21, kind: 'fyi', updated_at: 'revision', subject: 'The release notes are ready', body: 'The notes cover the changes in this release.' };
const action = { id: 31, kind: 'action', updated_at: 'revision', subject: 'Verify the upgrade path', body: 'Run the smoke suite.', command: 'make test' };
const todo = { id: 41, kind: 'todo', updated_at: 'revision', subject: 'Revisit the rollout checklist', body: 'Update the checklist after the pilot.' };

async function openBoard(page: Page, items = [decision, { ...decision, id: 12, subject: 'Set the pilot window' }, fyi, action, todo], owner: 'coordinator' | 'task' = 'coordinator') {
  const errors: string[] = [];
  page.on('pageerror', error => errors.push(error.message));
  page.on('console', message => { if (message.type() === 'error') errors.push(message.text()); });
  const count = (kind: string) => items.filter(item => item.kind === kind).length;
  await page.route('**/*', route => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/decide') return serveDecideShell(route);
    if (path.endsWith('/decision-session')) return route.fulfill({ json: { session: 'fixture', initial_role_id: 1 } });
    if (path.endsWith('/decision-navigation')) return route.fulfill({ json: { roles: [
      { role_id: 1, ...(owner === 'task' ? { owner_kind: 'task', task_name: 'Workspace release' } : { orchestrator: 'Workspace release', coordinator: 'Release coordinator' }), decisions: count('decision'), fyis: count('fyi'), actions: count('action'), todos: count('todo') },
      ...(owner === 'task' ? [] : [{ role_id: 2, parent_role_id: 1, orchestrator: 'Desktop QA', coordinator: 'QA coordinator', decisions: 0, fyis: 0 }]),
    ] } });
    if (path.endsWith('/decide-items')) return route.fulfill({ json: { items: path.includes('/roles/1/') ? items : [] } });
    throw new Error('Unexpected fixture request ' + path);
  });
  await page.goto('http://localhost/decide#t=fixture');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Workspace release');
  return errors;
}

const tab = (page: Page, name: string) => page.getByRole('tab', { name, exact: true });
const activeTab = (page: Page) => page.locator('[role="tab"][aria-selected="true"]');

test('blocking action pill has visible, high-contrast text', async ({ page }) => {
  await openBoard(page, [{ ...action, blocking: true }]);
  await tab(page, 'Actions, 1 open').click();

  const pill = page.locator(`#decision-${action.id} .pill.blocking`);
  await expect(pill).toBeVisible();
  await expect(pill).toHaveText('Blocking');

  const { foreground, background } = await pill.evaluate(node => {
    const style = getComputedStyle(node);
    return { foreground: style.color, background: style.backgroundColor };
  });
  const luminances = [foreground, background].map(color => {
    expect(color).toMatch(/^rgba?\(/);
    const [red, green, blue, alpha = 1] = color.slice(color.indexOf('(') + 1, -1).split(',').map(Number);
    expect(alpha, `${color} must be opaque`).toBe(1);
    const [r, g, b] = [red, green, blue].map(channel => {
      const srgb = channel / 255;
      return srgb <= 0.04045 ? srgb / 12.92 : ((srgb + 0.055) / 1.055) ** 2.4;
    });
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  });
  const contrast = (Math.max(...luminances) + 0.05) / (Math.min(...luminances) + 0.05);
  expect(contrast).toBeGreaterThanOrEqual(4.5);
});

for (const { item, tabName, buttons } of [
  { item: fyi, tabName: 'FYIs', buttons: ['Comment', 'Dismiss', 'Comment and dismiss'] },
  { item: action, tabName: 'Actions', buttons: ['Done'] },
  { item: todo, tabName: 'Todos', buttons: ['Done', 'Dropped', 'Start it'] },
]) test(`${tabName} buttons show their shortcuts and toggle from the keyboard`, async ({ page }) => {
  await openBoard(page, [item]);
  await tab(page, `${tabName}, 1 open`).click();
  const card = page.locator(`#decision-${item.id}`);
  await expect(page.locator('#decide-position')).toHaveText(`${tabName.slice(0, -1)} 1 of 1`);
  await page.keyboard.press('j');
  for (const [index, name] of buttons.entries()) {
    const key = String(index + 1);
    const button = card.getByRole('button', { name, exact: true });
    await expect(button.locator('.kbd')).toBeVisible();
    await expect(button.locator('.kbd')).toHaveText(key);
    await expect(button).toHaveAttribute('aria-keyshortcuts', key);
    await page.keyboard.press(key);
    if (tabName === 'FYIs' && key !== '2') await expect(button).toHaveAttribute('aria-pressed', 'true');
    else await expect(card.locator('.fold-answer')).toHaveText(name);
    await expect(page.locator('body:not([data-answering])')).toBeAttached();
    await page.keyboard.press(key);
    await expect(button).toHaveAttribute('aria-pressed', 'false');
  }
});

test('FYI note typing queues Comment and Escape restores number shortcuts', async ({ page }) => {
  await openBoard(page, [fyi]);
  const card = page.locator('#decision-21');
  const note = card.getByRole('textbox', { name: 'General comment' });
  await expect(page.locator('#submit')).toBeDisabled();
  await note.press('2');
  await expect(note).toHaveValue('2');
  await expect(card.getByRole('button', { name: 'Comment', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(card.getByRole('button', { name: 'Dismiss', exact: true })).toHaveAttribute('aria-pressed', 'false');
  await expect(tab(page, 'FYIs, 1 open')).toBeVisible();
  await expect(page.locator('#submit')).toBeEnabled();
  await note.fill('');
  await expect(page.locator('#submit')).toBeDisabled();
  await note.fill('Please review section ');
  await note.press('3');
  await expect(note).toHaveValue('Please review section 3');
  await note.press('Escape');
  await expect(card).toBeFocused();
  await page.keyboard.press('3');
  await expect(card.locator('.fold-answer')).toHaveText('Comment and dismiss · with note');
  await expect(tab(page, 'FYIs, 0 open')).toBeVisible();
});

test('number keys fold a complete answer, movement refolds it and X restores counts', async ({ page }, info) => {
  const errors = await openBoard(page);
  const first = page.locator('#decision-11');
  const second = page.locator('#decision-12');
  expect(await page.locator('.tabs').evaluate(node => node.scrollWidth <= node.clientWidth)).toBe(true);
  await expect(first).toHaveClass(/kb-active/);
  const pill = first.getByText('Recommended', { exact: true });
  const label = first.getByText('Roll out in stages', { exact: true });
  expect((await pill.boundingBox())!.x).toBeGreaterThan((await label.boundingBox())!.x);
  await page.evaluate(() => window.scrollTo(0, 0));
  await page.screenshot({ path: info.outputPath('aurora-open.png'), animations: 'disabled' });
  await page.keyboard.press('1');
  await expect(first).toHaveClass(/collapsed/);
  await expect(first.locator('.fold-subject')).toHaveText(decision.subject);
  expect((await first.locator('.fold-subject').boundingBox())!.width).toBeGreaterThan(110);
  await expect(first.locator('.fold-answer')).toHaveText('Roll out in stages');
  await expect(second).toHaveClass(/kb-active/);
  await expect(page.locator('body')).not.toHaveAttribute('data-answering', '');
  await expect(tab(page, 'Decisions, 1 open')).toBeVisible();
  await expect(page.locator('.hero-stat')).toHaveText('4items left1queued');
  await expect(page.locator('#desktop-nav [data-role="1"]')).toHaveAttribute('aria-label', /1 decisions/);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.evaluate(() => window.scrollTo(0, 0));
  await page.screenshot({ path: info.outputPath('aurora-folded.png'), animations: 'disabled' });

  await first.focus();
  await page.keyboard.press('Enter');
  await expect(first.locator('input[value="staged"]')).toBeChecked();
  await page.keyboard.press('j');
  await expect(first).toHaveClass(/collapsed/);
  await first.click();
  await expect(first.locator('input[value="staged"]')).toBeChecked();
  await page.keyboard.press('x');
  await expect(first.locator('input[value="staged"]')).not.toBeChecked();
  await expect(tab(page, 'Decisions, 2 open')).toBeVisible();
  expect(errors).toEqual([]);
});

test('tab shortcuts wrap over populated kinds and skip zero open counts', async ({ page }) => {
  const errors = await openBoard(page, [decision, action, todo]);
  await page.keyboard.press('Meta+ArrowRight');
  await expect(activeTab(page)).toHaveAccessibleName('Actions, 1 open');
  await page.keyboard.press(']');
  await expect(activeTab(page)).toHaveAccessibleName('Todos, 1 open');
  await page.keyboard.press('Control+ArrowRight');
  await expect(activeTab(page)).toHaveAccessibleName('Decisions, 1 open');
  await page.keyboard.press('[');
  await expect(activeTab(page)).toHaveAccessibleName('Todos, 1 open');
  await page.getByRole('button', { name: 'Dropped', exact: true }).click();
  await expect(tab(page, 'Todos, 0 open')).toBeVisible();
  await expect(page.locator('#submit')).toBeEnabled();
  await page.keyboard.press('Meta+ArrowLeft');
  await expect(activeTab(page)).toHaveAccessibleName('Actions, 1 open');
  await page.keyboard.press('Control+ArrowRight');
  await expect(activeTab(page)).toHaveAccessibleName('Decisions, 1 open');
  expect(errors).toEqual([]);
});

for (const owner of ['coordinator', 'task'] as const) test(`start keeps the ${owner} todo open and retries a lost response after reload`, async ({ page }) => {
  const items = [{ ...todo, trigger_pending: true, trigger: 'after release' }];
  const requests: unknown[] = [];
  await openBoard(page, items, owner);
  if (owner === 'task') await expect(page.locator('#desktop-nav [data-role="1"]')).toHaveAttribute('aria-label', /Workspace release,/);
  const started = { ...items[0], started_at: '2026-12-02T00:00:00Z', updated_at: 'started-revision' };
  await page.route('**/fyi-actions', route => {
    const [action] = route.request().postDataJSON().actions;
    requests.push(action);
    if (requests.length === 1) {
      items[0] = started;
      return route.abort();
    }
    return route.fulfill({ json: { results: [{ item_id: todo.id, action_id: action.action_id, outcome: 'started', item: started }] } });
  });

  await tab(page, 'Todos, 1 open').click();
  const card = page.locator('#decision-41');
  if (owner === 'task') await expect(card.getByRole('button', { name: 'Start it', exact: true })).toHaveAttribute('data-tip', /task agent/);
  await card.getByRole('button', { name: 'Start it', exact: true }).click();
  await expect(card.locator('.fold-answer')).toHaveText('Start it');
  await expect(tab(page, 'Todos, 1 open')).toBeVisible();
  expect(requests).toEqual([]);

  await page.locator('#submit').click();
  await expect(page.locator('.submit-note')).toContainText('0 sent · 1 needs another look');
  await page.reload();
  await expect(activeTab(page)).toHaveAccessibleName('Todos, 1 open, needs another look');
  await expect(card.getByRole('button', { name: 'Start it', exact: true })).toBeDisabled();
  await page.locator('#submit').click();
  await expect(card.locator('.state')).toHaveText('Started');
  await expect(tab(page, 'Todos, 1 open')).toBeVisible();
  await expect(card.locator('.fyi-actions')).toHaveCount(0);
  expect(requests).toHaveLength(2);
  expect(requests[0]).toMatchObject({ action: 'start', expected_updated_at: todo.updated_at });
  expect(requests[1]).toEqual(requests[0]);
});

test('comment keeps counts open and complete closing responses reduce them', async ({ page }) => {
  await openBoard(page, [decision, fyi, action, todo]);
  await tab(page, 'FYIs, 1 open').click();
  const card = page.locator('#decision-21');
  await card.getByRole('button', { name: 'Comment and dismiss', exact: true }).click();
  await expect(tab(page, 'FYIs, 1 open')).toBeVisible();
  await card.locator('textarea').fill('Ready to go');
  await expect(tab(page, 'FYIs, 0 open')).toBeVisible();
  await card.locator('textarea').press('Escape');
  await expect(card).toHaveClass(/collapsed/);
  await card.getByRole('button', { name: 'Undo' }).click();
  await card.getByRole('button', { name: 'Dismiss', exact: true }).click();
  await expect(tab(page, 'FYIs, 0 open')).toBeVisible();
  await expect(page.locator('#submit')).toBeEnabled();
  await card.getByRole('button', { name: 'Undo' }).click();
  await card.locator('textarea').fill('Thanks');
  await expect(tab(page, 'FYIs, 1 open')).toBeVisible();
  await tab(page, 'Actions, 1 open').click();
  await page.getByRole('button', { name: 'Done', exact: true }).click();
  await expect(tab(page, 'Actions, 0 open')).toBeVisible();
  await expect(page.locator('#submit')).toBeEnabled();
  await tab(page, 'Decisions, 1 open').click();
  await page.keyboard.press('Shift+R');
  await expect(tab(page, 'Decisions, 0 open')).toBeVisible();
  await expect(page.locator('.hero-stat')).toHaveText('2items left3queued');
});

test('shortcut sheet and reduced motion work with a light system preference', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'light', reducedMotion: 'reduce' });
  await openBoard(page);
  await expect(page.locator('html')).toHaveCSS('color-scheme', 'dark');
  await expect(page.getByLabel('Theme')).toHaveCount(0);
  await page.keyboard.press('?');
  await expect(page.getByRole('dialog', { name: 'Keyboard shortcuts' })).toBeVisible();
  await page.keyboard.press('Escape');
  await page.keyboard.press('j');
  await expect(page.locator('.kb-active')).toHaveCSS('animation-name', 'none');
  expect(await page.locator('body').evaluate(node => getComputedStyle(node, '::after').animationName)).toBe('none');
});
