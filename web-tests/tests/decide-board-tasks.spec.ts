import { expect, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { signalBoardChange, test } from './decide-stream-fixture';

const shell = readFileSync(resolve(__dirname, '../../internal/api/static/decide.html'), 'utf8');
const origin = 'http://decide.test';
const pr = 'https://github.com/owner/repo/pull/14';
const observedAt = '2026-12-02T16:00:00Z';
const decision = {
  id: 11, kind: 'decision', subject: 'Choose rollout', body: 'Release options', updated_at: 'r1',
  structured: { options: [{ id: 'pilot', label: 'Pilot' }] },
};

const task = (id: number, subject: string, state: string, fields = {}) => ({
  id, kind: 'task', subject, body: 'Coordinator **context**', updated_at: observedAt,
  task: { state, effective_state: state, evidence: {}, ...fields },
});
const ready = task(19, 'Release without checks', 'ready_to_release', {
  allow_no_ci: true,
  evidence: { pr_url: pr, pr_state: 'open', ci_state: 'none', pr_available: true, fresh: true, no_ci_override_active: true },
});
const stale = task(18, 'Verify release head', 'ready_to_release', {
  effective_state: 'in_progress', state_detail: 'PR evidence is stale', allow_no_ci: true,
  work_link: { kind: 'plan_node', id: 3 },
  evidence: { pr_url: pr, pr_source: 'work_link', pr_state: 'open', ci_state: 'passing', pr_available: true, fresh: false,
    pr_head_sha: 'old-head', observed_at: observedAt, no_ci_override_detail: 'PR evidence is stale',
    work_availability: 'available', role_status: 'working', node_status: 'materialized' },
});
const blocked = task(12, 'Approve pilot', 'blocked', {
  blocker: { kind: 'aaron', detail: 'Approve the pilot account before rollout.' },
  work_link: { kind: 'role', id: 4 }, pr_url: pr,
  evidence: { work_availability: 'missing', pr_available: false },
});
const deferred = task(15, 'Later onboarding', 'deferred');
const done = { ...task(30, 'Old release', 'done'), resolved: true, resolution_choice: 'done', resolution_note: 'Released to production.' };
const dropped = { ...task(31, 'Transferred release', 'pending'), updated_at: '2026-12-02T16:30:00Z',
  resolved: true, resolution_choice: 'dropped', resolution_note: 'Parent owns story #12.' };

async function setup(page: Page, { focus = '', holdHistory = Promise.resolve(), solo = false } = {}) {
  const historyRoles: number[] = [];
  const submissions: unknown[] = [];
  const owner = solo ? { owner_kind: 'task', task_name: 'Solo rollout' } : { orchestrator: 'Pilot', coordinator: 'coord' };
  let tasks = [ready, stale, blocked, deferred];
  let finishedTasks = [dropped, done];
  await page.route('**/*', async route => {
    const url = new URL(route.request().url());
    if (url.pathname === '/decide') return route.fulfill({ contentType: 'text/html', body: shell });
    if (['/vendor/local-paths.js', '/vendor/local-paths.css'].includes(url.pathname)) {
      return route.fulfill({ path: resolve(__dirname, '../../internal/api/static', '.' + url.pathname) });
    }
    if (url.pathname.endsWith('/decision-session')) return route.fulfill({ json: { session: 'board-session', initial_role_id: 1 } });
    expect(route.request().headers().authorization).toBe('Bearer board-session');
    if (url.pathname.endsWith('/decision-navigation')) return route.fulfill({ json: { roles: [
      { role_id: 1, ...owner, decisions: 1, fyis: 0, tasks: tasks.length },
      { role_id: 2, orchestrator: 'Other board', coordinator: 'coord', decisions: 0, fyis: 1, tasks: 0 },
    ] } });
    if (url.pathname.endsWith('/decide-items')) {
      const role = Number(url.pathname.split('/')[4]);
      const history = url.searchParams.get('include_finished_tasks') === 'true';
      if (history) {
        historyRoles.push(role);
        if (role === 1) await holdHistory;
      }
      const items = role === 1 ? [decision, ...tasks, ...(history ? finishedTasks : [])] : [];
      return route.fulfill({ json: { ...(role === 1 ? owner : {}), items } });
    }
    if (url.pathname.endsWith('/answers')) {
      const { answers } = route.request().postDataJSON();
      submissions.push(...answers);
      return route.fulfill({ json: { results: answers.map((a: { item_id: number }) => ({ item_id: a.item_id, outcome: 'resolved' })) } });
    }
    throw new Error(`Unexpected request ${url.pathname}`);
  });
  await page.goto(`${origin}/decide?role=1${focus}#t=launch`);
  return {
    historyRoles, submissions,
    setTasks: (items: typeof tasks) => { tasks = items; },
    setFinished: (items: typeof finishedTasks) => { finishedTasks = items; },
  };
}

test('solo boards show only task items in the Tasks tab', async ({ page }) => {
  await setup(page, { solo: true });
  await expect(page.getByRole('heading', { name: 'Solo rollout', exact: true })).toBeVisible();
  const tasksTab = page.getByRole('tab', { name: 'Tasks, 4 open', exact: true });
  await tasksTab.click();
  await expect(page.locator('#main .task-list').getByRole('heading')).toHaveText(['Ready to release', 'In progress', 'Blocked', 'Deferred']);
  await expect(page.getByText('Choose rollout', { exact: true })).toBeHidden();
  await expect(page.getByText('Old release', { exact: false })).toBeHidden();
  await page.getByRole('button', { name: 'Show finished' }).click();
  await expect(page.getByText('Old release', { exact: false })).toBeVisible();
  await expect(tasksTab).toHaveAttribute('aria-selected', 'true');
});

test('task launch takes focus on a mixed board and preserves the queued human draft', async ({ page }) => {
  const { submissions, historyRoles } = await setup(page, { focus: '&focus=12' });
  const decisionTab = page.getByRole('tab', { name: /^Decisions,/ });
  const tasksTab = page.getByRole('tab', { name: 'Tasks, 4 open', exact: true });
  const card = page.locator('#decision-12');
  await expect(tasksTab).toHaveAttribute('aria-selected', 'true');
  await expect(card.locator('summary')).toBeFocused();
  const tasks = page.locator('#main .task-list');
  await expect(tasks.getByRole('heading')).toHaveText(['Ready to release', 'In progress', 'Blocked', 'Deferred']);
  await expect(card.locator('summary')).toContainText('Aaron · Approve the pilot account before rollout.');
  await expect(card.locator('summary')).toContainText('PR evidence unavailable');
  await expect(card.locator('.task-detail')).toContainText('Role #4 · missing');
  await expect(card.getByRole('link')).toHaveAttribute('href', pr);
  await expect(card.locator('button, textarea, [data-field]')).toHaveCount(0);
  await expect(page.locator('#annotation-panel')).toBeHidden();
  await expect(page.locator('#tally')).toContainText('0 queued');
  expect(historyRoles).toEqual([]);

  await decisionTab.click();
  await page.locator('.opt').filter({ hasText: 'Pilot' }).click();
  await expect(page.locator('body')).not.toHaveAttribute('data-answering', '');
  await page.locator('#decision-11.collapsed').click();
  await page.locator('#note-11').fill('Start with two stores.');
  await page.reload();
  await expect(tasksTab).toHaveAttribute('aria-selected', 'true');
  await expect(page.locator('#tally')).toContainText('1 queued');
  await page.getByRole('button', { name: 'Review queued' }).click();
  await expect(page.locator('#main .receipt')).toHaveCount(1);
  await expect(page.locator('#main .receipt')).toContainText('Start with two stores.');
  await page.getByRole('button', { name: 'Keep reviewing boards' }).click();
  await decisionTab.click();
  await page.locator('#decision-11.collapsed').click();
  await expect(page.locator('#note-11')).toHaveValue('Start with two stores.');
  await tasksTab.focus();
  await page.keyboard.press('Enter');
  await expect(tasksTab).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(page.getByRole('button', { name: 'Show finished' })).toBeFocused();
  await page.getByRole('button', { name: 'Submit', exact: true }).click();
  await expect.poll(() => submissions).toEqual([{ item_id: 11, expected_updated_at: 'r1', action: 'answer', choice: 'pilot', note: 'Start with two stores.' }]);
  await expect(page.locator('.submit-note')).toContainText('Answers sent to Argus');
});

test('evidence refresh and scoped finished history remain readable at phone width', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const { historyRoles, setTasks, setFinished } = await setup(page);
  await expect(page.getByRole('tab', { name: 'Decisions, 1 open' })).toHaveAttribute('aria-selected', 'true');
  await page.locator('.opt').filter({ hasText: 'Pilot' }).click();
  await expect(page.locator('body')).not.toHaveAttribute('data-answering', '');
  await page.getByRole('tab', { name: 'Todos, 0 open' }).click();
  await page.locator('#main h1').evaluate(heading => {
    // Deliver a horizontal gesture through the phone tab listeners.
    for (const [type, x] of [['touchstart', 290], ['touchend', 70]] as const) {
      const point = { clientX: x, clientY: 120 };
      const event = new Event(type, { bubbles: true });
      Object.defineProperties(event, { touches: { value: [point] }, changedTouches: { value: [point] } });
      heading.dispatchEvent(event);
    }
  });
  const tasksTab = page.getByRole('tab', { name: 'Tasks, 4 open', exact: true });
  await expect(tasksTab).toHaveAttribute('aria-selected', 'true');
  await expect(page.locator('#decision-19 summary')).toContainText('No CI override');
  await page.locator('#decision-19 summary').click();
  await expect(page.locator('#decision-19 .task-detail')).toContainText('No CI override');
  await page.locator('#decision-18 summary').click();
  const evidence = page.locator('#decision-18 .task-detail');
  await expect(evidence).toContainText('Authored Ready to release · Effective In progress');
  await expect(evidence).toContainText('No CI override inactive · PR evidence is stale');
  await expect(evidence).toContainText('Plan status · materialized');
  await expect(evidence).toContainText('Role status · working');
  await expect(evidence).toContainText(observedAt);

  const toggle = page.getByRole('button', { name: 'Show finished' });
  await expect(toggle).toHaveAttribute('aria-pressed', 'false');
  await expect(page.locator('#decision-30')).toHaveCount(0);
  expect(historyRoles).toEqual([]);
  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-pressed', 'true');
  await expect(toggle).toBeFocused();
  const history = page.locator('#task-history');
  await expect(history.locator('summary strong')).toHaveText(['Transferred release', 'Old release']);
  await expect(history.locator('summary .task-signals')).toHaveText(['Dropped', 'Done']);
  await page.locator('#decision-31 summary').click();
  await expect(page.locator('#decision-31 .task-detail')).toContainText('Parent owns story #12.');
  expect(historyRoles).toEqual([1]);
  await toggle.click();
  await expect(history).toHaveCount(0);
  await expect(page.locator('#tally')).toContainText('1 queued');
  await expect(tasksTab).toHaveAttribute('aria-selected', 'true');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);

  const refreshed = { ...stale, task: { ...stale.task, evidence: { ...stale.task.evidence, role_status: 'done' } } };
  setTasks([ready, refreshed, blocked, deferred]);
  await signalBoardChange(page);
  await expect(evidence).toBeVisible();
  await expect(evidence).toContainText('Role status · done');
  await expect(page.locator('#tally')).toContainText('1 queued');

  // The history request can see a completion before the open snapshot refresh is accepted.
  setTasks([ready, refreshed, blocked]);
  setFinished([{ ...deferred, updated_at: '2026-12-02T17:00:00Z', resolved: true, resolution_choice: 'done', resolution_note: '' }, dropped, done]);
  await toggle.click();
  await expect(history.locator('summary strong')).toHaveText(['Transferred release', 'Old release']);
  await expect(page.locator('#decision-15')).toHaveCount(1);
  await signalBoardChange(page);
  await expect(history.locator('summary strong')).toHaveText(['Later onboarding', 'Transferred release', 'Old release']);
  await expect(page.locator('#decision-15')).toHaveCount(1);
});

test('a late history result stays within its coordinator scope', async ({ page }) => {
  let releaseHistory!: () => void;
  const holdHistory = new Promise<void>(resolveHistory => { releaseHistory = resolveHistory; });
  const { historyRoles } = await setup(page, { focus: '&focus=12', holdHistory });
  await page.getByRole('button', { name: 'Show finished' }).click();
  await expect.poll(() => historyRoles).toEqual([1]);
  await page.keyboard.press('Control+ArrowDown');
  await expect(page.locator('#main h1')).toHaveText('Other board');
  await expect(page.locator('#task-history')).toHaveText('No finished tasks.');
  const late = page.waitForResponse(response => response.url().includes('/1/board/decide-items?include_finished_tasks=true'));
  releaseHistory();
  await late;
  await expect(page.locator('#task-history')).toHaveText('No finished tasks.');
  expect(historyRoles).toEqual([1, 2]);
});

test('a finished launch selects and expands the requested task', async ({ page }) => {
  const { historyRoles } = await setup(page, { focus: '&focus=31' });
  const summary = page.locator('#decision-31 summary');
  const toggle = page.getByRole('button', { name: 'Show finished' });
  await expect(page.getByRole('tab', { name: 'Tasks, 4 open' })).toHaveAttribute('aria-selected', 'true');
  await expect(toggle).toHaveAttribute('aria-pressed', 'true');
  await expect(summary).toBeFocused();
  await expect(page.getByText('Resolution note · Parent owns story #12.')).toBeVisible();
  expect(historyRoles).toEqual([1]);
  await toggle.click();
  await expect(summary).toHaveCount(0);
  await toggle.click();
  await expect(page.locator('#decision-31')).not.toHaveAttribute('open', '');
  await expect(summary).not.toHaveAttribute('aria-current', 'true');
});

test('a native relaunch focuses finished Tasks in the existing Decide tab', async ({ page }) => {
  await setup(page);
  await page.locator('#note-11').fill('Keep the rollout note.');
  await page.evaluate(() => { document.documentElement.dataset.sameDocument = 'yes'; });
  const launch = new URLSearchParams({ launch: 'role=1&focus=31', t: 'renew' });
  await page.goto(`${page.url()}#${launch}`);
  await expect(page.locator('#decision-31 summary')).toBeFocused();
  await expect(page.locator('html')).toHaveAttribute('data-same-document', 'yes');
  await page.getByRole('tab', { name: /^Decisions,/ }).click();
  await expect(page.locator('#note-11')).toHaveValue('Keep the rollout note.');
});
