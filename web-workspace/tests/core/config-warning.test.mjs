import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import { readFile } from 'node:fs/promises';

const html = await readFile(new URL('../../../internal/api/static/index.html', import.meta.url), 'utf8');
const warningScript = ['renderConfigWarning', 'refreshConfigWarning']
  .map(name => html.match(new RegExp(`function ${name}\\([\\s\\S]*?\\n}`))?.[0])
  .map((source, index) => index === 1 && source ? 'async ' + source : source);

test('config refresh shows literal load errors in the header and task detail until repaired', async () => {
  assert.match(html, /<header>[\s\S]*?class="config-warning"[\s\S]*?<\/header>/);
  assert.match(html, /id="detail-view"[\s\S]*?class="config-warning"[\s\S]*?id="term-wrap"/);
  assert.ok(warningScript.every(Boolean));

  const warnings = Array.from({ length: 2 }, () => ({ hidden: true, textContent: '' }));
  const rejection = 'invalid <value> & "key"';
  let snapshot = { ConfigFileError: rejection };
  let unavailable = false;
  const context = {
    TOKEN: 'device-token',
    configWarningRequest: null,
    AbortController,
    api: async (path) => {
      assert.equal(path, '/api/config');
      if (unavailable) throw new Error('offline');
      return { ok: true, json: async () => snapshot };
    },
    console: { debug() {} },
    document: { querySelectorAll: () => warnings },
  };
  vm.runInNewContext(warningScript.join('\n'), context);

  await context.refreshConfigWarning();
  for (const warning of warnings) {
    assert.equal(warning.hidden, false);
    assert.ok(warning.textContent.includes(rejection));
    assert.match(warning.textContent, /config\.toml rejected.*running on defaults.*agent commit signing is blocked/i);
  }

  unavailable = true;
  snapshot = { ConfigFileError: '' };
  await context.refreshConfigWarning();
  assert.ok(warnings.every(warning => !warning.hidden && warning.textContent.includes(rejection)));

  unavailable = false;
  await context.refreshConfigWarning();
  assert.ok(warnings.every(warning => warning.hidden && warning.textContent === ''));
});
