import { expect, test } from '@playwright/test';

const port = Number(process.env.ARGUS_DECIDE_TEST_PORT || 17749);
const origin = `http://127.0.0.1:${port}`;
const control = `http://127.0.0.1:${port + 10}`;
const headers = { Authorization: 'Bearer test-token' };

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
