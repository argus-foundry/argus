import { expect, test, type CDPSession, type Locator, type Page } from '@playwright/test';
import { resetServer } from './_helpers';

const viewport = { width: 640, height: 780 };
const hinge = { orientation: 'vertical', offset: 280, maskLength: 24 } as const;
const horizontalSegments = '(horizontal-viewport-segments: 2)';
const left = { x: 0, width: 280 };
const right = { x: 304, width: 336 };

test.use({ serviceWorkers: 'block' });

async function setDisplayFeature(cdp: CDPSession, displayFeature?: {
  orientation: 'vertical' | 'horizontal'; offset: number; maskLength: number;
}) {
  // A headless target exposes segment geometry when the feature is supplied
  // with its device metrics. setDisplayFeaturesOverride alone stays continuous.
  await cdp.send('Emulation.setDeviceMetricsOverride', {
    ...viewport, deviceScaleFactor: 1, mobile: true,
    screenWidth: viewport.width, screenHeight: viewport.height, displayFeature,
  });
}

async function expectSpan(locator: Locator, span: { x: number; width: number }) {
  await expect.poll(async () => {
    const bounds = await locator.boundingBox();
    return bounds && { x: bounds.x, width: bounds.width };
  }).toEqual(span);
}

async function launch(page: Page, taskCount = 1, url = '/') {
  await page.addInitScript(() => localStorage.setItem('argus-token', 'test-token'));
  await page.goto(url);
  await expect(page.locator('.task-item')).toHaveCount(taskCount);
}

async function mockBoard(page: Page) {
  await page.route(url => url.pathname === '/decide', route => route.fulfill({
    contentType: 'text/html',
    headers: { 'Content-Security-Policy': "frame-ancestors 'self'" },
    body: '<p>Board fixture</p>',
  }));
}

test.beforeEach(async () => {
  await resetServer();
});

test('Tasks keeps the rail alongside the same terminal as the hinge appears and disappears', async ({ page, browserName }) => {
  test.skip(browserName !== 'chromium', 'Requires Chromium CDP display features');
  const cdp = await page.context().newCDPSession(page);
  await setDisplayFeature(cdp);
  await page.route(url => url.pathname === '/api/tasks', async route => {
    const response = await route.fetch();
    const body = await response.json();
    const [task] = body.tasks;
    for (let i = 0; i < 24; i++) {
      body.tasks.push({ id: `extra-${i}`, name: `Extra task ${i}`, project: task.project, status: 'pending' });
    }
    await route.fulfill({ response, json: body });
  });
  await launch(page, 25);
  await page.locator('.task-item').getByText('echo-bash').click();
  const detail = page.locator('#detail-view');
  const rail = page.locator('#tasks-view');
  await expectSpan(detail, { x: 0, width: viewport.width });
  await expect(rail).toBeHidden();
  await expect.poll(() => page.evaluate(() => (window as any).term?.cols)).toBeGreaterThan(30);
  const term = await page.evaluateHandle(() => (window as any).term);
  const initialCols = await term.evaluate(t => t.cols);

  await setDisplayFeature(cdp, hinge);
  await expect.poll(() => page.evaluate(query => matchMedia(query).matches, horizontalSegments)).toBe(true);
  await expectSpan(rail, left);
  await expectSpan(detail, right);
  await expectSpan(page.locator('#main-app'), { x: 0, width: viewport.width });
  await expectSpan(page.locator('#main-app > .tabs'), left);
  await expect.poll(() => detail.evaluate(el => el.getBoundingClientRect().height)).toBe(viewport.height);
  await expect.poll(() => rail.evaluate(el => el.getBoundingClientRect().bottom)).toBe(viewport.height);
  await expect(rail.getByRole('searchbox')).toBeVisible();
  await rail.locator('.task-item').last().scrollIntoViewIfNeeded();
  const scroll = await rail.evaluate(el => el.scrollTop);
  expect(scroll).toBeGreaterThan(0);
  expect(await page.evaluate(() => window.scrollY)).toBe(0);
  await page.evaluate(() => (window as any).renderTaskList());
  await expect.poll(() => rail.evaluate(el => el.scrollTop)).toBe(scroll);
  await expect.poll(() => term.evaluate(t => t.cols)).toBeLessThan(initialCols);
  await expect(page.locator('#detail-title')).toHaveText('echo-bash');

  await setDisplayFeature(cdp, { orientation: 'horizontal', offset: 400, maskLength: 18 });
  await expect.poll(() => page.evaluate(() => matchMedia('(vertical-viewport-segments: 2)').matches)).toBe(true);
  await expectSpan(detail, { x: 0, width: viewport.width });
  await expect(rail).toBeHidden();
  await expect.poll(() => term.evaluate(t => t === (window as any).term)).toBe(true);
  await expect.poll(() => term.evaluate(t => t.cols)).toBe(initialCols);
});

test('Projects opens an in-pane board and session even below the wide breakpoint', async ({ page, browserName }) => {
  test.skip(browserName !== 'chromium', 'Requires Chromium CDP display features');
  const cdp = await page.context().newCDPSession(page);
  await setDisplayFeature(cdp, hinge);
  await mockBoard(page);
  await launch(page);
  await page.locator('.tab[data-tab="hera"]').click();
  await page.locator('#pj-tree .pj-row.coord .pj-name', { hasText: 'demo-orch' }).click();
  await expect(page.frameLocator('#pj-pane iframe').getByText('Board fixture')).toBeVisible();
  await expectSpan(page.locator('.pj-rail'), left);
  await expectSpan(page.locator('#pj-pane'), right);
  await expectSpan(page.locator('#main-app'), { x: 0, width: viewport.width });

  await page.getByRole('button', { name: 'Join session' }).click();
  const detail = page.locator('#detail-view');
  await expectSpan(detail, right);
  await expect(page.locator('#pj-filter')).toBeVisible();

  // Leaving book posture restores the board header's fullscreen join layout.
  await setDisplayFeature(cdp);
  await expectSpan(detail, { x: 0, width: viewport.width });
  await expect(detail.locator('.detail-back')).toHaveText('‹ Projects');
  await setDisplayFeature(cdp, hinge);
  await expectSpan(detail, right);
  await expect(detail.locator('.detail-back')).toHaveText('‹ Board');

  await page.reload();
  await expectSpan(detail, right);
  await expect(detail.locator('#detail-title')).toHaveText('echo-bash');
  await detail.locator('.detail-back').click();
  await expect(page.frameLocator('#pj-pane iframe').getByText('Board fixture')).toBeVisible();
});

for (const tab of ['Tasks', 'Projects']) {
  test(`${tab} spans equal book segments exposed only through JavaScript`, async ({ page }) => {
    // iPhone Duo book geometry has two equal rectangles that meet at the fold.
    const book = { width: 951, height: 589 };
    const half = book.width / 2;
    await page.setViewportSize(book);
    await page.addInitScript(({ width, height }) => {
      Object.defineProperty(window, 'viewport', {
        value: { segments: [new DOMRect(0, 0, width / 2, height), new DOMRect(width / 2, 0, width / 2, height)] },
      });
    }, book);
    await mockBoard(page);
    await launch(page, 1, '/?segments-debug=1');
    expect(await page.evaluate(query => matchMedia(query).matches, horizontalSegments)).toBe(false);
    await expect(page.locator('#viewport-segments-debug')).toContainText('Layout: JavaScript rectangle split');

    if (tab === 'Tasks') {
      await page.locator('.task-item').getByText('echo-bash').click();
    } else {
      await page.locator('.tab[data-tab="hera"]').click();
      await page.locator('#pj-tree .pj-row.coord .pj-name', { hasText: 'demo-orch' }).click();
      await expect(page.frameLocator('#pj-pane iframe').getByText('Board fixture')).toBeVisible();
    }

    await expectSpan(page.locator('#main-app'), { x: 0, width: book.width });
    const [rail, pane] = tab === 'Tasks' ? ['#tasks-view', '#detail-view'] : ['.pj-rail', '#pj-pane'];
    await expectSpan(page.locator(pane), { x: half, width: half });
    await expectSpan(page.locator(rail), { x: 0, width: half });
    await expectSpan(page.locator('#main-app > header'), { x: 0, width: half });
    expect(await page.locator(pane).evaluate((el, { width, height }) =>
      el.contains(document.elementFromPoint(width * 0.75, height * 0.5)), book)).toBe(true);
  });
}

test('native CSS follows the fold without JavaScript segment notifications', async ({ page, browserName }) => {
  test.skip(browserName !== 'chromium', 'Requires Chromium CDP display features');
  const cdp = await page.context().newCDPSession(page);
  await setDisplayFeature(cdp);
  await page.addInitScript(query => {
    const nativeMatchMedia = window.matchMedia.bind(window);
    window.matchMedia = media => nativeMatchMedia(media === query ? 'not all' : media);
    Object.defineProperty(window, 'viewport', { value: undefined });
    for (const event of ['resize', 'orientationchange']) {
      window.addEventListener(event, e => e.stopImmediatePropagation(), true);
    }
    window.visualViewport?.addEventListener('resize', e => e.stopImmediatePropagation(), true);
  }, horizontalSegments);
  await mockBoard(page);
  await launch(page);
  await page.locator('.task-item').getByText('echo-bash').click();
  const detail = page.locator('#detail-view');
  await expectSpan(detail, { x: 0, width: viewport.width });

  await setDisplayFeature(cdp, hinge);
  await expectSpan(page.locator('#main-app'), { x: 0, width: viewport.width });
  await expectSpan(page.locator('#tasks-view'), left);
  await expectSpan(detail, right);
  await page.locator('.tab[data-tab="hera"]').click();
  await page.locator('#pj-tree .pj-row.coord .pj-name', { hasText: 'demo-orch' }).click();
  await expect(page.frameLocator('#pj-pane iframe').getByText('Board fixture')).toBeVisible();
  await expectSpan(page.locator('.pj-rail'), left);
  await expectSpan(page.locator('#pj-pane'), right);

  await setDisplayFeature(cdp);
  await expect(page.locator('#pj-pane')).toBeHidden();
  await expectSpan(page.locator('.pj-rail'), { x: 0, width: viewport.width });
});

test('viewport diagnostics update live and remember the opt-in', async ({ page, browserName }) => {
  test.skip(browserName !== 'chromium', 'Requires Chromium CDP display features');
  const cdp = await page.context().newCDPSession(page);
  await setDisplayFeature(cdp);
  await launch(page);
  const diagnostics = page.locator('#viewport-segments-debug');
  await expect(diagnostics).toHaveCount(0);
  await page.goto('/?segments-debug=1');
  await expect(diagnostics).toContainText('Layout: continuous');
  await expect(diagnostics).toContainText('Window: 640 × 780');
  await expect(diagnostics).toContainText('CSS horizontal: false | vertical: false');
  await expect(diagnostics).toContainText('JS segments:');

  await setDisplayFeature(cdp, hinge);
  await expect(diagnostics).toContainText('Layout: native CSS split');
  await expect(diagnostics).toContainText('CSS horizontal: true | vertical: false');
  await expect(diagnostics).toContainText('1 0: width=336px height=780px left=304px');
  await expect(diagnostics).toContainText(/\d{2}:\d{2}:\d{2}\.\d{3} CSS marker sync/);
  await expect(diagnostics).toContainText('horizontal matchMedia change');
  await expect(diagnostics).toContainText('transitionend');
  await page.evaluate(() => {
    window.dispatchEvent(new Event('resize'));
    window.dispatchEvent(new Event('orientationchange'));
    window.visualViewport?.dispatchEvent(new Event('resize'));
  });
  await expect(diagnostics).toContainText('window resize');
  await expect(diagnostics).toContainText('orientationchange');
  await expect(diagnostics).toContainText('visualViewport resize');
  await page.goto('/');
  await expect(diagnostics).toContainText('Layout: native CSS split');

  await setDisplayFeature(cdp, { orientation: 'horizontal', offset: 400, maskLength: 18 });
  await expect(diagnostics).toContainText('CSS horizontal: false | vertical: true');
  await expect(diagnostics).toContainText('vertical matchMedia change');
  await expect(diagnostics).toContainText('Layout: continuous');
  await page.goto('/?segments-debug=0');
  await expect(diagnostics).toHaveCount(0);
  await page.goto('/');
  await expect(diagnostics).toHaveCount(0);
});

for (const reducedMotion of ['no-preference', 'reduce'] as const) {
  test(`CSS viewport motion works without posture notifications with ${reducedMotion}`, async ({ page, browserName }) => {
    test.skip(browserName !== 'chromium', 'Requires Chromium CDP display features');
    await page.emulateMedia({ reducedMotion });
    const cdp = await page.context().newCDPSession(page);
    await setDisplayFeature(cdp, hinge);
    await page.addInitScript(query => {
      const nativeMatchMedia = window.matchMedia.bind(window);
      window.matchMedia = media => nativeMatchMedia(media === query ? 'not all' : media);
      Object.defineProperty(window, 'viewport', { value: undefined });
      for (const event of ['resize', 'orientationchange']) {
        window.addEventListener(event, e => e.stopImmediatePropagation(), true);
      }
      window.visualViewport?.addEventListener('resize', e => e.stopImmediatePropagation(), true);
      const observe = ResizeObserver.prototype.observe;
      ResizeObserver.prototype.observe = function (target, options) {
        if (target.id !== 'viewport-split-marker') observe.call(this, target, options);
      };
      (window as any).paneTransitions = [];
      document.addEventListener('transitionstart', event => {
        const pane = event.target as Element;
        if (pane.id !== 'detail-view' || !['left', 'width'].includes(event.propertyName)) return;
        (window as any).paneTransitions.push(event.propertyName);
        for (const animation of pane.getAnimations()) {
          if (animation instanceof CSSTransition && ['left', 'width'].includes(animation.transitionProperty)) animation.pause();
        }
      });
    }, horizontalSegments);
    const animationCount = () => page.evaluate(() => (window as any).paneTransitions.length);
    await launch(page);
    await page.locator('.task-item').getByText('echo-bash').click();
    const detail = page.locator('#detail-view');
    await expectSpan(detail, right);
    await expect.poll(() => page.evaluate(() => {
      const cols = (window as any).term?.cols;
      return cols > 0 && cols < 55;
    })).toBe(true);
    const term = await page.evaluateHandle(() => (window as any).term);
    const foldedCols = await term.evaluate(t => t.cols);
    expect(await animationCount()).toBe(0);

    async function finishPaneMotion(previousCols: number) {
      await expect.poll(() => detail.evaluate(el => el.getAnimations().filter(a => a instanceof CSSTransition && a.playState === 'paused').length)).toBe(2);
      const intermediate = await detail.evaluate(el => {
        const animations = el.getAnimations().filter(a => a instanceof CSSTransition);
        const duration = Number(animations[0].effect!.getTiming().duration);
        for (const animation of animations) animation.currentTime = duration / 2;
        const { x, width } = el.getBoundingClientRect();
        (window as any).fit();
        return { x, width, duration };
      });
      expect(intermediate.duration).toBeGreaterThanOrEqual(200);
      expect(intermediate.duration).toBeLessThanOrEqual(300);
      expect(intermediate.x).toBeGreaterThan(0);
      expect(intermediate.x).toBeLessThan(right.x);
      expect(intermediate.width).toBeGreaterThan(right.width);
      expect(intermediate.width).toBeLessThan(viewport.width);
      expect(await term.evaluate(t => t.cols)).toBe(previousCols);
      await detail.evaluate(el => {
        for (const animation of el.getAnimations().filter(a => a instanceof CSSTransition)) animation.finish();
      });
    }

    await setDisplayFeature(cdp);
    if (reducedMotion === 'no-preference') await finishPaneMotion(foldedCols);
    await expectSpan(detail, { x: 0, width: viewport.width });
    await expect.poll(() => term.evaluate(t => t.cols)).toBeGreaterThan(foldedCols);
    const flatCols = await term.evaluate(t => t.cols);

    const previousCount = await animationCount();
    await setDisplayFeature(cdp, hinge);
    if (reducedMotion === 'no-preference') {
      expect(previousCount).toBeGreaterThan(0);
      await finishPaneMotion(flatCols);
      expect(await animationCount()).toBeGreaterThan(previousCount);
    } else {
      expect(await animationCount()).toBe(0);
    }
    await expectSpan(detail, right);
    await expect.poll(() => term.evaluate(t => t.cols)).toBe(foldedCols);
    expect(await term.evaluate(t => t === (window as any).term)).toBe(true);
  });
}
