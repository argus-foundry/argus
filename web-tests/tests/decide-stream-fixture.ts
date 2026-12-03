import { test as base, type Page } from '@playwright/test';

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
