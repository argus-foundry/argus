import { expect, test, type FrameLocator, type Page } from '@playwright/test';
import { resetServer } from './_helpers';

const tab = (page: Page, name: string) => page.locator(`.tab[data-tab="${name}"]`);
const detail = (page: Page) => page.locator('#detail-view');
const task = (page: Page) => page.locator('.task-item').getByText('echo-bash', { exact: true });
const project = (page: Page) => page.locator('#pj-tree .pj-row.coord').filter({ hasText: 'demo-orch' });

async function backFromDecide(view: Page | FrameLocator) {
  const back = view.getByRole('link', { name: 'Back to Argus', includeHidden: true });
  await expect(back).toBeAttached();
  const menu = view.getByRole('button', { name: 'Menu', exact: true });
  if (await menu.isVisible()) await menu.click();
  await back.click();
}

test.beforeEach(async ({ page }) => {
  await resetServer();
  await page.addInitScript(() => {
    localStorage.setItem('argus-token', 'test-token');
    // These tests override snapshots at the window-level fetch.
    navigator.serviceWorker.register = async () => { throw new Error('disabled for test'); };
  });
});

test('returns from the standalone Decide page to the last Argus tab', async ({ page }) => {
  await page.goto('/');
  await tab(page, 'settings').click();
  await page.getByRole('button', { name: /Decide/ }).click();
  await backFromDecide(page);
  await expect(tab(page, 'settings')).toHaveClass(/active/);
  await expect(page.locator('#settings-view')).toBeVisible();
});

test('reopens the Tasks detail and remembers when it is closed', async ({ page }) => {
  await page.goto('/');
  await task(page).click();
  await expect(detail(page)).toBeVisible();
  await page.reload();
  await expect(detail(page)).toBeVisible();
  await expect(page.locator('#detail-title')).toHaveText('echo-bash');
  await detail(page).locator('.detail-back').click();
  await page.reload();
  await expect(task(page)).toBeVisible();
  await expect(detail(page)).toBeHidden();
});

for (const state of ['complete', 'archived', 'missing']) {
  test(`keeps Tasks open when the saved task is ${state}`, async ({ page }) => {
    await page.goto('/');
    await task(page).click();
    await expect(detail(page)).toBeVisible();
    await page.route('**/api/tasks', async route => {
      const response = await route.fetch();
      const data = await response.json();
      if (state === 'missing') data.tasks = [];
      else if (state === 'complete') data.tasks[0].status = 'complete';
      else data.tasks[0].archived = true;
      await route.fulfill({ contentType: 'application/json', body: JSON.stringify(data) });
    });
    const snapshot = page.waitForResponse(r => new URL(r.url()).pathname === '/api/tasks');
    await page.reload();
    await snapshot;
    await expect.poll(() => page.evaluate(() => JSON.parse(localStorage.getItem('argus-last-view') || '{}').taskId ?? null)).toBeNull();
    await expect(tab(page, 'tasks')).toHaveClass(/active/);
    await expect(page.locator('#tasks-view')).toBeVisible();
    await expect(detail(page)).toBeHidden();
  });
}

test.describe('Projects selections', () => {
  test.use({ viewport: { width: 393, height: 760 } });

  test('reopens a joined coordinator session, including after return from its board', async ({ page }) => {
    await page.goto('/');
    await tab(page, 'hera').click();
    await project(page).getByRole('button', { name: 'Join', exact: true }).click();
    await expect(detail(page)).toBeVisible();
    await page.reload();
    await expect(tab(page, 'hera')).toHaveClass(/active/);
    await expect(detail(page).locator('.detail-back')).toHaveText('‹ Projects');
    await expect(detail(page)).toBeVisible();
    await page.locator('#detail-board').click();
    await backFromDecide(page);
    await expect(tab(page, 'hera')).toHaveClass(/active/);
    await expect(detail(page)).toBeVisible();
  });

  test('reopens a specific worker and drops it when the role is gone', async ({ page }) => {
    let showWorker = true;
    await page.route('**/api/hera', async route => {
      const response = await route.fetch();
      const data = await response.json();
      const orch = data.orchestrators.find(o => o.name === 'demo-orch');
      if (showWorker) orch.roles.push({ ...orch.roles[0], role_id: 9001, name: 'review worker', kind: 'worker' });
      await route.fulfill({ contentType: 'application/json', body: JSON.stringify(data) });
    });
    await page.goto('/');
    await tab(page, 'hera').click();
    await project(page).getByRole('button', { name: 'Show agents' }).click();
    const worker = page.locator('#pj-tree .pj-row').filter({ hasText: 'review worker' });
    await worker.click();
    await expect(detail(page)).toBeVisible();
    await page.reload();
    await expect(detail(page)).toBeVisible();
    await expect(worker).toHaveClass(/\bsel\b/);

    showWorker = false;
    await page.reload();
    await expect(project(page)).toBeVisible();
    await expect(detail(page)).toBeHidden();
  });
});

test.describe('wide Projects board', () => {
  test.use({ viewport: { width: 951, height: 669 }, isMobile: false });

  test('returns from the embedded Decide page to the selected board', async ({ page }) => {
    await page.route('**/api/hera', async route => {
      const response = await route.fetch();
      const data = await response.json();
      const orch = data.orchestrators.find(o => o.name === 'demo-orch');
      // Give the wide pane a different default so the selected board has to
      // be restored by identity.
      data.orchestrators.unshift({ ...orch, id: 9002, name: 'another project', roles: [] });
      await route.fulfill({ contentType: 'application/json', body: JSON.stringify(data) });
    });
    await page.goto('/');
    await tab(page, 'hera').click();
    await project(page).locator('.pj-name').click();
    const board = page.frameLocator('#pj-pane iframe');
    await backFromDecide(board);
    await expect(tab(page, 'hera')).toHaveClass(/active/);
    await expect(page.locator('#pj-pane .pj-name')).toHaveText('demo-orch');
    await expect(board.getByRole('heading', { name: 'demo-orch', exact: true })).toBeVisible();
  });
});

test('opens an explicit task or share link ahead of the saved view', async ({ page, request }) => {
  await page.goto('/');
  await tab(page, 'settings').click();
  const response = await request.get('/api/tasks', { headers: { Authorization: 'Bearer test-token' } });
  const { tasks } = await response.json();
  await page.goto(`/?task=${tasks[0].id}`);
  await expect(tab(page, 'tasks')).toHaveClass(/active/);
  await expect(detail(page)).toBeVisible();

  await page.goto('/share?text=shared%20context');
  await expect(tab(page, 'create')).toHaveClass(/active/);
  await expect(page.locator('#create-prompt')).toHaveValue('shared context');
  await expect(detail(page)).toBeHidden();
  await page.reload();
  await expect(tab(page, 'create')).toHaveClass(/active/);
});

test('can navigate when browser storage rejects the last-view key', async ({ page }) => {
  await page.addInitScript(() => {
    const { getItem, setItem } = Storage.prototype;
    Storage.prototype.getItem = function(key) {
      if (key === 'argus-last-view') throw new Error('storage unavailable');
      return getItem.call(this, key);
    };
    Storage.prototype.setItem = function(key, value) {
      if (key === 'argus-last-view') throw new Error('storage unavailable');
      setItem.call(this, key, value);
    };
  });
  await page.goto('/');
  await tab(page, 'settings').click();
  await expect(page.locator('#settings-view')).toBeVisible();
  await tab(page, 'tasks').click();
  await task(page).click();
  await expect(detail(page)).toBeVisible();
});

test('restores the saved tab after a cold offline launch recovers', async ({ page }) => {
  await page.goto('/');
  await tab(page, 'settings').click();
  let offline = true;
  await page.route('**/api/status', route => offline ? route.abort('failed') : route.continue());
  await page.reload();
  const retry = page.getByRole('button', { name: 'Retry', exact: true });
  await expect(retry).toBeVisible();
  offline = false;
  await retry.click();
  await expect(tab(page, 'settings')).toHaveClass(/active/);
  await expect(page.locator('#settings-view')).toBeVisible();
});
