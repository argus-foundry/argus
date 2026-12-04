import { expect, type Locator, type Page } from '@playwright/test';
import { serveDecideShell, test } from './decide-stream-fixture';

const categories = [
  { kind: 'decision', label: 'Decisions', field: 'decisions' },
  { kind: 'fyi', label: 'FYIs', field: 'fyis' },
  { kind: 'action', label: 'Actions', field: 'actions' },
  { kind: 'todo', label: 'Todos', field: 'todos' },
  { kind: 'task', label: 'Tasks', field: 'tasks' },
] as const;

async function openBoard(page: Page, counts: number[], deferred = 0) {
  const role = { role_id: 1, orchestrator: 'Release board', coordinator: 'coord', deferred };
  const items = categories.flatMap(({ kind, field }, index) => {
    const count = counts[index];
    Object.assign(role, { [field]: count });
    return Array.from({ length: count }, (_, itemIndex) => ({
      id: index * 100 + itemIndex + 1,
      kind,
      subject: `Release ${kind} ${itemIndex + 1}`,
      updated_at: 'revision',
      ...(kind === 'decision' ? { structured: { options: [{ id: 'release', label: 'Release' }] } } : {}),
      ...(kind === 'task' ? { task: { state: 'pending', effective_state: 'pending' } } : {}),
    }));
  });
  await page.route('**/*', route => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/decide') return serveDecideShell(route);
    if (path.endsWith('/decision-session')) return route.fulfill({ json: { session: 'fixture', initial_role_id: 1 } });
    if (path.endsWith('/decision-navigation')) return route.fulfill({ json: { roles: [role] } });
    if (path.endsWith('/decide-items')) return route.fulfill({ json: { items: [
      ...items,
      ...Array.from({ length: deferred }, (_, index) => ({
        id: 501 + index, kind: 'decision', subject: `Deferred decision ${index + 1}`,
        updated_at: 'revision', deferred_at: '2026-12-03T00:00:00Z',
      })),
    ] } });
    throw new Error('Unexpected fixture request ' + path);
  });
  await page.goto('http://localhost/decide#t=fixture');
  const strip = page.getByRole('tablist', { name: 'Board items' });
  await expect(strip.getByRole('tab')).toHaveCount(categories.length);
  return strip;
}

function boardTab(strip: Locator, label: string, count: number) {
  return strip.getByRole('tab', { name: `${label}, ${count} open`, exact: true });
}

async function expectInside(child: Locator, parent: Locator) {
  const bounds = await parent.boundingBox();
  const box = await child.boundingBox();
  expect(bounds).not.toBeNull();
  expect(box).not.toBeNull();
  expect(box!.x).toBeGreaterThanOrEqual(bounds!.x);
  expect(box!.x + box!.width).toBeLessThanOrEqual(bounds!.x + bounds!.width);
  expect(box!.y).toBeGreaterThanOrEqual(bounds!.y);
  expect(box!.y + box!.height).toBeLessThanOrEqual(bounds!.y + bounds!.height);
}

for (const width of [360, 390]) {
  test.describe(`${width}px touch viewport`, () => {
    test.use({ viewport: { width, height: 844 }, hasTouch: true, isMobile: true });

    test('shows and hides deferred items from an empty queue', async ({ page }, info) => {
      test.skip(!info.project.use.hasTouch, 'Run in the touch browser project');
      await openBoard(page, [0, 0, 0, 0, 0], 2);
      const more = page.getByRole('button', { name: 'More queue actions' });
      const sheet = page.getByRole('dialog', { name: 'Queue actions' });
      const first = page.getByRole('heading', { name: 'Deferred decision 1' });
      const second = page.getByRole('heading', { name: 'Deferred decision 2' });
      await expect(page.getByText('Nothing queued', { exact: true })).toBeVisible();
      await expect(page.getByText(/⋯ menu/)).toBeVisible();
      await expect(page.locator('.toolbar').getByRole('button', { name: /Show deferred/ })).toBeHidden();
      await expect(first).toBeHidden();
      await more.tap();
      const show = sheet.getByRole('button', { name: 'Show deferred (2)', exact: true });
      await expect(show).toBeFocused();
      if (process.env.ARGUS_DECIDE_TAB_SCREENSHOTS && width === 390) {
        await page.screenshot({ path: info.outputPath('deferred-sheet-390.png'), animations: 'disabled' });
      }
      await show.tap();
      await expect(sheet).toBeHidden();
      await expect(more).toBeFocused();
      await expect(first).toBeVisible();
      await expect(second).toBeVisible();
      await more.tap();
      await sheet.getByRole('button', { name: 'Hide deferred', exact: true }).tap();
      await expect(sheet).toBeHidden();
      await expect(more).toBeFocused();
      await expect(first).toBeHidden();
      await expect(second).toBeHidden();
    });

    for (const { scenario, counts } of [
      { scenario: 'zero', counts: [0, 0, 0, 0, 0] },
      { scenario: 'mixed', counts: [0, 0, 3, 0, 0] },
      { scenario: 'two-digit', counts: [12, 12, 12, 12, 12] },
    ]) {
      test(`keeps ${scenario} counts inside the strip`, async ({ page }, info) => {
        test.skip(!info.project.use.hasTouch, 'Run in the touch browser project');
        const strip = await openBoard(page, counts);
        await expectInside(strip, page.locator('body'));
        expect(await strip.evaluate(node => node.scrollWidth === node.clientWidth)).toBe(true);
        for (const [selectedIndex, { label: selectedLabel }] of categories.entries()) {
          const selected = boardTab(strip, selectedLabel, counts[selectedIndex]);
          await selected.tap();
          await expect(selected).toHaveAttribute('aria-selected', 'true');
          await expect(strip.locator('[aria-selected="true"]')).toHaveCount(1);
          expect(await strip.evaluate(node => node.scrollWidth === node.clientWidth && node.scrollLeft === 0)).toBe(true);
          for (const [index, { label }] of categories.entries()) {
            const count = counts[index];
            const tab = boardTab(strip, label, count);
            await expectInside(tab, strip);
            expect((await tab.boundingBox())!.y).toBe((await selected.boundingBox())!.y);
            await expectInside(tab.getByText(label, { exact: true }), tab);
            const badge = tab.locator('.count-badge');
            if (count === 0) {
              await expect(badge).toBeHidden();
            } else {
              await expect(badge).toHaveText(String(count));
              await expectInside(badge, tab);
              if (index === selectedIndex) await expect(badge).toHaveCSS('background-image', /^linear-gradient/);
            }
          }
          if (process.env.ARGUS_DECIDE_TAB_SCREENSHOTS && selectedLabel === 'Actions') {
            await strip.screenshot({ path: info.outputPath(`tabs-${width}-${scenario}.png`), animations: 'disabled' });
          }
        }
      });
    }
  });
}

test('desktop keeps its original tab spacing, badges, and keyboard navigation', async ({ page }, info) => {
  test.skip(!!info.project.use.hasTouch, 'Run in the desktop browser project');
  const counts = [0, 0, 3, 0, 0];
  const strip = await openBoard(page, counts);
  await expect(page.locator('.toolbar').getByRole('button', { name: 'Show deferred (0)', exact: true })).toBeVisible();
  await expect(strip).toHaveCSS('flex-wrap', 'wrap');
  await expect(strip).toHaveCSS('padding', '4px');
  await expect(strip).toHaveCSS('gap', '2px');
  for (const [index, { label }] of categories.entries()) {
    const tab = boardTab(strip, label, counts[index]);
    await expect(tab).toHaveCSS('padding', '0px 12px');
    await expect(tab).toHaveCSS('gap', '8px');
    await expect(tab).toHaveCSS('font-size', '13px');
    await expect(tab.locator('.count-badge')).toBeVisible();
  }
  await boardTab(strip, 'Decisions', 0).focus();
  await page.keyboard.press(']');
  await expect(boardTab(strip, 'Actions', 3)).toHaveAttribute('aria-selected', 'true');
  if (process.env.ARGUS_DECIDE_TAB_SCREENSHOTS) {
    await strip.screenshot({ path: info.outputPath('tabs-desktop.png'), animations: 'disabled' });
  }
});
