import {expect} from '@playwright/test';
import {test, signalBoardChange} from './decide-stream-fixture';
import {readFileSync} from 'node:fs';
import {resolve} from 'node:path';

const shell = readFileSync(resolve(__dirname, '../../internal/api/static/decide.html'), 'utf8');
const origin = 'http://decide.test';

test('native relaunch renews the session and selects a board without reloading or losing notes', async ({page}) => {
  const exchanged: string[] = [];
  let documentLoads = 0;
  let liveEdit = false;
  await page.route('**/*', async route => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/decide') {
      documentLoads++;
      return route.fulfill({contentType: 'text/html', body: shell});
    }
    if (path.endsWith('/decision-session')) {
      const {ticket} = route.request().postDataJSON();
      expect(new URL(page.url()).hash).toBe('');
      exchanged.push(ticket);
      return route.fulfill({json: {session: `session-${ticket}`, initial_role_id: 1}});
    }
    expect(route.request().headers().authorization).toBe(`Bearer session-${exchanged.at(-1)}`);
    if (path.endsWith('/decision-navigation')) return route.fulfill({json: {roles: [
      {role_id: 1, orchestrator: 'First board', coordinator: 'coord', decisions: 1},
      {role_id: 2, orchestrator: 'Second board', coordinator: 'coord', fyis: 1},
    ]}});
    const first = path.includes('/1/');
    return route.fulfill({json: {items: [{
      id: first ? 11 : 22, role_id: first ? 1 : 2, kind: first ? 'decision' : 'fyi',
      updated_at: !first && liveEdit ? 'r2' : 'r1',
      subject: first ? 'First question' : liveEdit ? 'Updated second item' : 'Second item',
      body: 'Context',
    }]}});
  });

  await page.goto(`${origin}/decide?role=1#t=first`);
  const note = page.locator('#note-11');
  await note.fill('Keep this note');
  await page.evaluate(() => { document.documentElement.dataset.sameDocument = 'yes'; });
  const launch = (ticket: string, query: string) =>
    page.goto(`${page.url().split('#')[0]}#${new URLSearchParams({launch: query, t: ticket})}`);

  await launch('same', 'role=1');
  await expect.poll(() => exchanged).toEqual(['first', 'same']);
  await expect(note).toHaveValue('Keep this note');
  await expect(note).toBeFocused();

  await launch('switch', 'role=2&focus=22');
  await expect(page.locator('#decision-22')).toHaveClass(/focused/);
  await expect(page).toHaveURL(`${origin}/decide?role=2&focus=22`);
  await expect.poll(() => page.evaluate(() => (window as any).decideStreamAuthorization)).toBe('Bearer session-switch');
  liveEdit = true;
  await signalBoardChange(page);
  await expect(page.locator('#decision-22 h2')).toHaveText('Updated second item');
  await launch('return', 'role=1');
  await page.locator('#decision-11 .fold-subject').click();
  await expect(note).toHaveValue('Keep this note');
  await expect(page.locator('html')).toHaveAttribute('data-same-document', 'yes');
  expect(documentLoads).toBe(1);
  expect(exchanged).toEqual(['first', 'same', 'switch', 'return']);
});
