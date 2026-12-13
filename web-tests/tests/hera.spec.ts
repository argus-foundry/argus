import { test, expect, Page } from '@playwright/test';
import { resetServer } from './_helpers';

test.beforeEach(async () => { await resetServer(); });

// The test-server seeds one "demo-orch" orchestrator with a coordinator role
// bound to the running echo-bash task (see cmd/argus-test-server/seedHera).
async function openProjects(page: Page) {
  await page.addInitScript(() => localStorage.setItem('argus-token', 'test-token'));
  await page.goto('/');
  await expect(page.locator('#main-app')).toBeVisible();
  await expect(page.locator('.task-item')).toHaveCount(1);
  await page.locator('.tab[data-tab="hera"]').click();
}

const project = (page: Page, name: string) => page.locator('#pj-tree .pj-row.coord', { hasText: name });

test.describe('Projects tab, phone width', () => {
  test.use({ viewport: { width: 393, height: 760 } });
  test.beforeEach(async ({ page }) => openProjects(page));

  test('lists the coordinator and joins its session', async ({ page }) => {
    await expect(project(page, 'demo-orch')).toBeVisible();
    await project(page, 'demo-orch').getByRole('button', { name: 'Join' }).click();
    await expect(page.locator('#detail-view')).toHaveClass(/open/);
    await expect(page.locator('#detail-view .detail-back')).toHaveText('‹ Projects');
    await expect(page.locator('#detail-board')).toBeVisible();
  });

  test('tapping a project leaves for its board and the tree survives the return', async ({ page }) => {
    await project(page, 'demo-orch').getByRole('button', { name: 'Show agents' }).click();
    await expect(page.locator('#pj-tree')).toContainText('No agents yet');
    await project(page, 'demo-orch').locator('.pj-name').click();
    await page.waitForURL(/\/decide/);
    await page.goto('/');
    await expect(page.locator('.tab[data-tab="hera"]')).toHaveClass(/active/);
    await expect(page.locator('#pj-tree')).toContainText('No agents yet');
  });

  test('the jump control stays hidden when nothing is waiting', async ({ page }) => {
    await expect(project(page, 'demo-orch')).toBeVisible();
    await expect(page.locator('#pj-jump')).toBeHidden();
  });

  test('+ Project starts a coordinator and joins it', async ({ page }) => {
    await page.getByRole('button', { name: '+ Project' }).click();
    await page.getByRole('button', { name: 'Start project' }).click();
    await expect(page.locator('#pj-err')).toHaveText('Describe the goal first.');
    await expect(page.locator('#pj-repo')).toHaveValue('test-proj');
    await page.locator('#pj-goal').fill('Tidy the release notes');
    await page.locator('#pj-name').fill('release-notes');
    await page.getByRole('button', { name: 'Start project' }).click();
    await expect(page.locator('#detail-view')).toHaveClass(/open/);
    await page.locator('#detail-view .detail-back').click();
    await expect(project(page, 'release-notes')).toBeVisible();
  });
});

test.describe('Projects tab, wide', () => {
  test.use({ viewport: { width: 951, height: 669 }, isMobile: false });

  // Stub /decide's headers so both pane states are covered whatever the pinned
  // Takk sends.
  const decide = (page: Page, ancestors: string) =>
    page.route(url => url.pathname === '/decide', route => route.fulfill({
      status: 200,
      contentType: 'text/html',
      headers: { 'Content-Security-Policy': `frame-ancestors ${ancestors}` },
      body: '<!doctype html><p>stub board</p><input aria-label="Board draft">',
    }));

  test('joins fullscreen from the board, returns to its draft, and joins in the pane from the rail', async ({ page }) => {
    await decide(page, "'self'");
    // The fixture seeds one task. Reuse it for a worker row to exercise the rail join.
    await page.route(/\/api\/hera$/, async route => {
      const response = await route.fetch();
      const roster = await response.json();
      const roles = roster.orchestrators[0].roles;
      roles.push({ ...roles[0], role_id: roles[0].role_id + 1, kind: 'worker', name: 'Demo worker' });
      await route.fulfill({ response, json: roster });
    });
    let links = 0;
    page.on('request', r => { if (r.url().endsWith('/board/decision-link')) links++; });
    await openProjects(page);
    await expect(page.locator('#pj-pane iframe')).toHaveAttribute('src', /\/decide#ticket=/);
    const draft = page.frameLocator('#pj-pane iframe').getByRole('textbox', { name: 'Board draft' });
    await draft.fill('Keep my place');
    await page.getByRole('button', { name: 'Join session' }).click();
    const detail = page.locator('#detail-view');
    const back = detail.locator('.detail-back');
    await expect(back).toHaveText('‹ Board');
    const viewport = page.viewportSize()!;
    expect(await detail.boundingBox()).toEqual({ x: 0, y: 0, ...viewport });
    await back.click();
    await expect(detail).toBeHidden();
    await expect(draft).toHaveValue('Keep my place');
    expect(links).toBe(1); // a decision ticket is single-use

    await project(page, 'demo-orch').getByRole('button', { name: 'Show agents' }).click();
    await page.locator('#pj-tree').getByText('Demo worker').click();
    await expect(detail).toBeVisible();
    const rail = await page.locator('.pj-rail').boundingBox();
    expect((await detail.boundingBox())!.x).toBeGreaterThanOrEqual(rail!.x + rail!.width - 1);
  });

  test('falls back to a link-out when framing is refused', async ({ page }) => {
    await decide(page, "'none'");
    await openProjects(page);
    await expect(page.getByRole('button', { name: 'Open board ↗' })).toBeVisible();
    await expect(page.locator('#pj-pane iframe')).toHaveCount(0);
  });
});
