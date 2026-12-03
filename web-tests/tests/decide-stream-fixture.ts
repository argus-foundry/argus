import { test as base, type Page, type Route } from '@playwright/test';
import { resolve } from 'node:path';

const staticDir = resolve(__dirname, '../../internal/api/static');
export const decideAssets = new Map([
  ['/vendor/local-paths.css', { path: resolve(staticDir, 'vendor/local-paths.css'), contentType: 'text/css' }],
  ['/vendor/local-paths.js', { path: resolve(staticDir, 'vendor/local-paths.js'), contentType: 'text/javascript' }],
]);
const assetRoutes = new WeakSet<Page>();

export async function serveDecideShell(route: Route) {
  const page = route.request().frame().page();
  if (!assetRoutes.has(page)) {
    const origin = new URL(route.request().url()).origin;
    // Register after the suite's catch-all JSON route so asset requests win.
    await page.route(url => url.origin === origin && decideAssets.has(url.pathname), asset => {
      return asset.fulfill(decideAssets.get(new URL(asset.request().url()).pathname)!);
    });
    assetRoutes.add(page);
  }
  return route.fulfill({ path: resolve(staticDir, 'decide.html'), contentType: 'text/html' });
}

// Most Decide suites mock JSON routes. Give them an idle stream with a way
// to signal changes; decide-live.spec.ts uses a real chunked HTTP response.
export const test = base.extend({
  page: async ({ page, context }, use) => {
    await context.addInitScript(() => {
      const fetch = window.fetch.bind(window);
      window.fetch = (input, init) => {
        if (typeof input !== 'string' || !input.endsWith('/decision-events')) return fetch(input, init);
        (window as any).decideStreamAuthorization = new Headers(init?.headers).get('Authorization');
        const stream = new ReadableStream({
          start(controller) {
            (window as any).signalBoardChange = () => controller.enqueue(
              new TextEncoder().encode('event: invalidate\ndata: {}\n\n'),
            );
            init?.signal?.addEventListener('abort', () => controller.close(), { once: true });
          },
        });
        return Promise.resolve(new Response(stream, { headers: { 'Content-Type': 'text/event-stream' } }));
      };
    });
    await use(page);
  },
});

export async function signalBoardChange(page: Page) {
  await page.waitForFunction(() => typeof (window as any).signalBoardChange === 'function');
  await page.evaluate(() => (window as any).signalBoardChange());
}
