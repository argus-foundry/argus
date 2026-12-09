import {captureFocus} from '../shared/focus-recovery.js';
import { node, button, errorMessage } from '../shared/dom.js';
import { field, select, actions, values, settingsSignal } from './settings-fields.js';
import { generalPayload } from './settings-policy.js';
import { log } from '../core/api.js';

export class GeneralSettings {
  constructor(api, host, status, changed, baseline, busy) {
    Object.assign(this, { api, host, status, changed, baseline, busy });
    this.abort = new AbortController(); this.load();
  }
  async load() {
    const restore=captureFocus(this.host,()=>document.querySelector('.settings-back'),{signal:this.abort.signal});
    this.host.replaceChildren(node('p', 'settings-note', 'Loading General settings…'));
    try {
      const signal = settingsSignal(this.abort.signal);
      const [settings, backends, projects, launch] = await Promise.all([
        this.api.json('/api/settings', { signal }), this.api.json('/api/backends', { signal }), this.api.json('/api/projects/full', { signal }),
        this.api.json('/api/launch-routing/policies', { signal }).catch(error => {
          if (!signal.aborted) log('launch-routing', 'settings unavailable', {status: error.status || 0});
          return {};
        }),
      ]);
      if (this.abort.signal.aborted) return;
      this.initial = this.baseline(settings); this.settings = settings; this.render(backends.backends || [], projects.projects || [], launch.policies || []);
      log('settings-general', 'loaded');
    } catch (error) {
      if (this.abort.signal.aborted) return;
      this.host.replaceChildren(errorMessage(`General settings unavailable. ${error.message}`), button('Retry General', () => this.load()));
      log('settings-general', 'load failed', { status: error.status || 'error' });
    } finally { restore(); }
  }
  render(backends, projects, policies = []) {
    const s = this.settings, form = node('form', 'settings-form'), fields = node('fieldset', 'settings-fields');
    form.append(fields);
    fields.append(node('legend', '', 'General'));
    select(fields, 'Default agent', 'backend', [['', 'Default'], ...backends.map(backend => [backend.name, backend.name])], s.defaults?.backend || '', 'Agent used for new tasks by default.');
    select(fields, 'Default share project', 'shareProject', [['', 'None'], ...projects.map(project => [project.name, project.name])], s.defaults?.share_project || '', 'Repository used by the share helper.');
    field(fields, 'Knowledge base enabled', 'kbEnabled', s.kb?.enabled, 'checkbox', 'Make the knowledge base available to agents.');
    field(fields, 'Vault path', 'vaultPath', s.kb?.metis_vault_path || '', 'text', 'Changing the vault path requires a daemon restart.');
    field(fields, 'HTTP API enabled', 'apiEnabled', s.api?.enabled, 'checkbox', 'Changing this requires a daemon restart.');
    fields.append(node('p', 'settings-note', `HTTP port ${s.api?.http_port ?? 'Unavailable'} · Read-only`));
    this.restart = node('p', 'settings-note'); this.restart.id = 'settings-restart';
    actions(fields, 'Save General'); form.append(this.restart);
    form.addEventListener('submit', event => { event.preventDefault(); this.save(form, fields); });
    this.host.replaceChildren(form);
    if (policies.length) {
      const section = node('section', 'settings-form');
      section.append(node('h2', '', 'Launch policies (TOML)'));
      for (const policy of policies) {
        section.append(node('p', 'settings-note', `${policy.backend}: ${policy.message}`));
        for (const window of policy.windows || []) section.append(node('p', 'settings-note', window));
      }
      this.host.append(section);
    }
  }
  async save(form, fields) {
    const restore=captureFocus(this.host,()=>document.querySelector('.settings-back'),{signal:this.abort.signal});
    const body = generalPayload(values(form)); fields.disabled = true; this.busy(true); this.status('Saving General…');
    try {
      const result = await this.api.json('/api/settings', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body), signal: settingsSignal(this.abort.signal) });
      if (this.abort.signal.aborted) return;
      const restart = result.kb?.metis_vault_path !== this.initial.kb?.metis_vault_path || result.api?.enabled !== this.initial.api?.enabled;
      this.restart.textContent = restart ? 'Daemon restart required for the vault path or API change. The daemon has not been restarted.' : '';
      this.status('Saved General settings.'); this.changed(); log('settings-general', 'saved');
    } catch (error) {
      if (!this.abort.signal.aborted) this.status(`Save was not confirmed. Your edits are kept. Refresh before retrying. ${error.message}`, true);
      log('settings-general', 'save failed', { status: error.status || 'error' });
    } finally { fields.disabled = false; this.busy(false); restore(); }
  }
  destroy() { this.abort.abort(); }
}
