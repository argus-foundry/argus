// Projects tab: the coordinator tree, its board pane and "+ Project".
//
// The first half is pure (roster JSON in, rows out) and mirrors the TUI rail's
// layout rules in internal/tui/hera/rail.go; web-workspace/tests/projects.test.mjs
// covers it. The second half drives the DOM and uses the SPA's globals (api,
// showToast, openTaskById, esc, escAttr, closeDetail).

// ---- pure tree logic ----

const PJ_GROUPS = ['active', 'backlog', 'blocked', 'done'];
const PJ_WIDE_QUERY = '(min-width: 660px) and (min-height: 500px)';
const PJ_SPINNER = '⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏';

function pjIndex(data) {
  const orchs = (data && data.orchestrators) || [];
  const x = {
    orchs, freelance: (data && data.freelance) || [],
    orch: new Map(), role: new Map(), childOfRole: new Map(), spawned: new Map(), parent: new Map(),
    mirrored: new Set(),
  };
  for (const o of orchs) {
    x.orch.set(o.id, o);
    for (const r of o.roles || []) x.role.set(r.role_id, r);
  }
  for (const r of x.freelance) x.role.set(r.role_id, r);
  for (const o of orchs) {
    const parent = x.orch.get(o.bridge_parent_orch_id);
    const via = x.role.get(o.bridge_parent_role_id);
    if (!parent || !via) continue;
    x.parent.set(o.id, parent.id);
    // A coordinator-role bridge is a sub-team spawned by the parent's own
    // coordinator (its own row); a worker bridge makes that worker row the
    // sub-coordinator.
    if (via.kind === 'coordinator') {
      if (!x.spawned.has(parent.id)) x.spawned.set(parent.id, []);
      x.spawned.get(parent.id).push(o);
    } else {
      x.childOfRole.set(via.role_id, o);
      // The promoted worker and its team's coordinator share one task, so the
      // coordinator's needs-input is the bridging row's: count it once.
      const c = pjCoord(o);
      if (c && c.task_id && c.task_id === via.task_id) x.mirrored.add(c.role_id);
    }
  }
  return x;
}

const pjCoord = o => (o.roles || []).find(r => r.kind === 'coordinator') || null;
const pjAgents = o => (o.roles || []).filter(r => r.kind !== 'coordinator');

// pjWaiting counts roles waiting on the user in o's subtree. Hidden (archived)
// roles and archived sub-teams never count.
function pjWaiting(x, o, seen = new Set()) {
  if (seen.has(o.id)) return 0;
  seen.add(o.id);
  let n = 0;
  for (const r of o.roles || []) {
    if (r.archived) continue;
    if (r.shows_needs_input && !x.mirrored.has(r.role_id)) n++;
    const c = x.childOfRole.get(r.role_id);
    if (c && !c.archived) n += pjWaiting(x, c, seen);
  }
  for (const c of x.spawned.get(o.id) || []) {
    if (!c.archived) n += pjWaiting(x, c, seen);
  }
  return n;
}

// pjGlyph follows widget.RoleStatusIcon's precedence.
function pjGlyph(r, dim) {
  let g;
  if (!r) g = { cls: 'off', ch: '☾', label: 'no coordinator' };
  else if (r.shows_needs_input) g = { cls: 'needs', ch: '?', label: 'waiting on you' };
  else if (r.active) g = { cls: 'run', ch: PJ_SPINNER[0], label: 'working' };
  else if (r.planned) g = { cls: 'off', ch: '◇', label: r.cancelled ? 'cancelled' : 'planned' };
  else if (r.kind !== 'coordinator' && r.task_status === 'complete') g = { cls: 'accepted', ch: '✓', label: 'accepted' };
  else if (r.ready_to_close) g = { cls: 'ready', ch: '☑', label: 'ready to close' };
  else if (r.status === 'failed') g = { cls: 'fail', ch: '✕', label: 'failed' };
  else if (r.status === 'done') g = { cls: 'done', ch: '✓', label: 'done' };
  else if (r.status === 'idle') g = { cls: 'idle', ch: '☾', label: 'idle' };
  else if (r.live) g = { cls: 'idle', ch: '☾', label: 'live' };
  else g = { cls: 'off', ch: '☾', label: 'not running' };
  // Detached (bound, but its session is gone) greys the glyph, as in the TUI.
  const detached = r && r.live && r.session_running === false && r.task_status !== 'complete';
  if (dim || detached) g.cls = 'off';
  return g;
}

// pjContext is the context-pressure dot: live, visible workers and freelancers.
function pjContext(r) {
  const p = r.context && r.context.percent;
  if (r.kind === 'coordinator' || !r.live || r.archived || p == null || p < 40) return null;
  if (p >= 90) return { cls: 'critical', ch: '!', percent: p };
  return { cls: p >= 65 ? 'hot' : 'warm', ch: '•', percent: p };
}

const pjHasPR = r => ['awaiting-review', 'changes-requested', 'approved'].includes(r.pr_state);

// pjRows flattens the roster into the rail's rows for one view state:
// {query, group, free, arch, open:Set<orchId>, hidden:Set<orchId>}.
function pjRows(data, state) {
  const x = pjIndex(data);
  const q = (state.query || '').trim().toLowerCase();
  const hit = s => !q || String(s || '').toLowerCase().includes(q);
  const placed = new Set();
  const floated = new Set();
  let rows = [];

  const memo = new Map();
  const visible = o => {
    if (memo.has(o.id)) return memo.get(o.id);
    memo.set(o.id, false); // cycle guard
    const v = hit(o.name) || pjAgents(o).some(r => roleVisible(r)) || (x.spawned.get(o.id) || []).some(visible);
    memo.set(o.id, v);
    return v;
  };
  const roleVisible = r => {
    const c = x.childOfRole.get(r.role_id);
    return hit(r.name) || (!!c && visible(c));
  };
  const isOpen = id => !!q || state.open.has(id);
  const waitingRole = r => {
    const c = x.childOfRole.get(r.role_id);
    return r.shows_needs_input || (!!c && !c.archived && pjWaiting(x, c) > 0);
  };

  const addOrch = (o, depth, dim, reveal) => {
    if (placed.has(o.id) || (!reveal && !visible(o))) return false;
    placed.add(o.id);
    const open = !reveal && isOpen(o.id);
    const d = dim || o.archived;
    rows.push({ type: 'orch', key: 'o:' + o.id, orch: o, role: pjCoord(o), depth, dim: d, open });
    if (open) addAgents(o, depth + 1, d, false);
    else if (reveal || pjWaiting(x, o) > 0) addAgents(o, depth + 1, d, true);
    return true;
  };

  const addRole = (owner, r, depth, dim, reveal, crumb) => {
    let c = x.childOfRole.get(r.role_id) || null;
    if (c && placed.has(c.id)) c = null;
    if (c) placed.add(c.id);
    const open = !!c && !reveal && isOpen(c.id);
    const d = dim || r.archived;
    rows.push({ type: 'role', key: 'r:' + r.role_id, role: r, owner, child: c, depth, dim: d, open, crumb });
    if (!c) return;
    if (open) addAgents(c, depth + 1, d || c.archived, false);
    else if (reveal || (!c.archived && pjWaiting(x, c) > 0)) addAgents(c, depth + 1, d, true);
  };

  // reveal = a collapsed ancestor: only the chain down to each waiting agent.
  const addAgents = (o, depth, dim, reveal) => {
    const hidden = [];
    let shown = 0;
    for (const r of pjAgents(o)) {
      if (floated.has(r.role_id)) continue;
      if (r.archived) { if (!reveal) hidden.push(r); continue; }
      if (reveal ? !waitingRole(r) : !roleVisible(r)) continue;
      addRole(o, r, depth, dim, reveal);
      shown++;
    }
    for (const c of x.spawned.get(o.id) || []) {
      if (reveal && (c.archived || pjWaiting(x, c) === 0)) continue;
      if (addOrch(c, depth, dim, reveal)) shown++;
    }
    if (reveal) return;
    const vis = hidden.filter(roleVisible);
    if (vis.length) {
      const open = !!q || state.hidden.has(o.id);
      rows.push({ type: 'fold', orchId: o.id, count: hidden.length, depth, dim, open });
      if (open) for (const r of vis) addRole(o, r, depth + 1, true, false);
    }
    if (!shown && !hidden.length && !q && !pjAgents(o).length) {
      rows.push({ type: 'empty', depth, text: 'No agents yet. The coordinator spawns them.' });
    }
  };

  // Pinned: pinned orchestrators, then pinned agents floated out of their tree.
  const lineage = o => {
    const names = [];
    const seen = new Set();
    for (let id = o.id; id != null && !seen.has(id); id = x.parent.get(id)) {
      seen.add(id);
      names.unshift(x.orch.get(id).name);
    }
    return names.join(' › ') + ' ›';
  };
  const pins = [];
  for (const o of x.orchs) {
    if (o.pinned && !o.archived) continue;
    for (const r of pjAgents(o)) {
      if (r.pinned && roleVisible(r)) { pins.push([o, r]); floated.add(r.role_id); }
    }
  }
  const pinnedOrchs = x.orchs.filter(o => o.pinned && !o.archived && visible(o));
  if (pinnedOrchs.length || pins.length) {
    rows.push({ type: 'section', key: 'pinned', label: 'Pinned', open: true, fixed: true });
    for (const o of pinnedOrchs) addOrch(o, 0, false, false);
    for (const [o, r] of pins) addRole(o, r, 0, false, false, lineage(o));
  }

  const isRoot = o => !x.parent.has(o.id);
  const groups = [];
  for (const g of PJ_GROUPS) {
    const saved = rows;
    rows = [];
    let count = 0;
    let waiting = 0;
    for (const o of x.orchs) {
      if (o.archived || o.pinned || !isRoot(o) || (o.kanban_status || 'active') !== g) continue;
      if (addOrch(o, 0, false, false)) { count++; waiting += pjWaiting(x, o); }
    }
    const members = rows;
    rows = saved;
    if (count) groups.push({ g, count, waiting, members });
  }
  // As in the TUI, a group is always open: the chosen one, else the first.
  const focus = groups.some(e => e.g === state.group) ? state.group : groups.length && groups[0].g;
  for (const { g, count, waiting, members } of groups) {
    const open = !!q || focus === g;
    rows.push({ type: 'section', key: 'g:' + g, label: g + ' (' + count + ')', open, waiting: open ? 0 : waiting });
    if (open) rows.push(...members);
  }

  const free = x.freelance.filter(r => hit(r.name));
  if (free.length) {
    const open = !!q || state.free;
    rows.push({ type: 'section', key: 'free', label: 'Freelance (' + x.freelance.length + ')', open });
    if (open) for (const r of free) rows.push({ type: 'role', key: 'r:' + r.role_id, role: r, owner: null, child: null, depth: 0, dim: r.archived });
  }

  const archived = x.orchs.filter(o => o.archived && !placed.has(o.id) && visible(o));
  if (archived.length) {
    const open = !!q || state.arch;
    rows.push({ type: 'section', key: 'arch', label: 'Archive (' + archived.length + ')', open });
    if (open) for (const o of archived) addOrch(o, 0, true, false);
  }
  return rows;
}

// pjTargets lists everything waiting on the user, in tree order, with the folds
// that must open to show it.
function pjTargets(data) {
  const x = pjIndex(data);
  const out = [];
  const seen = new Set();
  const walk = (root, o, path) => {
    if (seen.has(o.id) || o.archived) return;
    seen.add(o.id);
    const here = [...path, o.id];
    for (const r of o.roles || []) {
      if (r.archived) continue;
      const c = x.childOfRole.get(r.role_id);
      if (r.shows_needs_input && !x.mirrored.has(r.role_id)) {
        const own = r.kind === 'coordinator';
        out.push({ key: own ? 'o:' + o.id : 'r:' + r.role_id, open: own ? path : here, root });
      }
      if (c) walk(root, c, here);
    }
    for (const c of x.spawned.get(o.id) || []) walk(root, c, here);
  };
  for (const o of x.orchs) if (!x.parent.has(o.id)) walk(o, o, []);
  for (const r of x.freelance) {
    if (!r.archived && r.shows_needs_input) out.push({ key: 'r:' + r.role_id, open: [], root: null });
  }
  return out;
}

// pjFramable reports whether the Decide response permits same-origin framing.
function pjFramable(headers) {
  if (headers.get('X-Frame-Options')) return false;
  const csp = headers.get('Content-Security-Policy') || '';
  const m = /(?:^|;)\s*frame-ancestors\s+([^;]*)/i.exec(csp);
  if (!m) return true;
  return m[1].trim().split(/\s+/).some(v => v === "'self'" || v === '*');
}

// ---- DOM controller ----

const PJ_STORE = 'argus-projects';
const pj = {
  data: null, index: null, query: '', group: 'active', free: true, arch: false,
  open: new Set(), hidden: new Set(), sel: null, board: null, scroll: 0,
  jump: -1, frame: null, paneKey: '', html: '', restoreScroll: null, spin: 0, timer: null,
  autoBoard: true, pendingView: null,
};

function pjLoadState() {
  try {
    const s = JSON.parse(localStorage.getItem(PJ_STORE) || '{}');
    if (PJ_GROUPS.includes(s.group) || s.group === null) pj.group = s.group;
    pj.open = new Set(s.open || []);
    pj.hidden = new Set(s.hidden || []);
    if (typeof s.free === 'boolean') pj.free = s.free;
    pj.arch = !!s.arch;
    pj.board = s.board ?? null;
    pj.restoreScroll = s.scroll || 0;
    return !!s.away;
  } catch (e) { return false; }
}

function pjSaveState() {
  try {
    const body = document.getElementById('pj-tree');
    localStorage.setItem(PJ_STORE, JSON.stringify({
      group: pj.group, open: [...pj.open], hidden: [...pj.hidden], free: pj.free, arch: pj.arch,
      board: pj.board, scroll: pj.restoreScroll ?? body?.scrollTop ?? 0,
    }));
  } catch (e) { /* private mode or quota: the tree just starts folded */ }
}

const pjLayoutQuery = window.matchMedia(PJ_WIDE_QUERY);
const viewportSplitMedia = '(horizontal-viewport-segments: 2)';
const viewportSplitQuery = window.matchMedia(viewportSplitMedia);
const viewportReducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)');
let viewportSplit = false;
let viewportPanes = [];
let viewportPaneBounds = new Map();
let viewportPaneAnimations = [];
const pjIsWide = () => pjLayoutQuery.matches || viewportSplit;
const pjActive = () => document.querySelector('.tab.active')?.dataset.tab === 'hera';

function measureViewportPanes() {
  const bounds = new Map();
  for (const pane of viewportPanes) {
    const rect = pane.getBoundingClientRect();
    if (rect.width && rect.height) bounds.set(pane, rect);
  }
  return bounds;
}

function animateViewportPanes() {
  const before = viewportPaneBounds;
  const after = measureViewportPanes();
  viewportPaneBounds = after;
  if (!before.size || viewportReducedMotion.matches || document.hidden) return;

  const animations = [];
  for (const [pane, rect] of after) {
    const previous = before.get(pane);
    let frames;
    if (!previous) {
      frames = [{ opacity: 0, translate: rect.left > 0 ? '12px' : '-12px' }, { opacity: 1, translate: '0px' }];
    } else if (previous.left !== rect.left || previous.width !== rect.width) {
      // Keep the actual layout at its final size while the compositor eases the pane.
      frames = [
        { translate: `${previous.left - rect.left}px`, scale: `${previous.width / rect.width} 1`, transformOrigin: 'left center' },
        { translate: '0px', scale: '1 1', transformOrigin: 'left center' },
      ];
    }
    if (frames) animations.push(pane.animate(frames, { id: 'viewport-split', duration: 240, easing: 'cubic-bezier(0.2, 0, 0, 1)' }));
  }
  if (!animations.length) return;
  viewportPaneAnimations = animations;
  Promise.allSettled(animations.map(animation => animation.finished)).then(() => {
    if (viewportPaneAnimations !== animations) return;
    viewportPaneAnimations = [];
    viewportPaneBounds = measureViewportPanes();
    pjMeasure();
    fit();
  });
}

function readSideBySideSegments() {
  const segments = window.viewport?.segments;
  if (segments?.length !== 2) return null;
  const [left, right] = [...segments].sort((a, b) => a.left - b.left);
  if (left.width <= 0 || right.width <= 0 || left.right > right.left ||
      left.top >= right.bottom || right.top >= left.bottom) return null;
  return [left, right];
}

function syncViewportSplit() {
  const root = document.documentElement;
  const marker = document.getElementById('viewport-split-marker');
  const cssSplit = marker ? marker.offsetWidth > 0 : viewportSplitQuery.matches;
  // A browser can expose segment rectangles independently of the CSS query.
  const [left, right] = (cssSplit ? null : readSideBySideSegments()) ?? [];
  const split = cssSplit || Boolean(right);
  const changed = split !== viewportSplit;
  viewportSplit = split;
  for (const [name, value] of Object.entries({
    '--left-segment-width': left?.width,
    '--left-segment-height': left?.height,
    '--right-segment-left': right?.left,
    '--right-segment-top': right?.top,
    '--right-segment-width': right?.width,
    '--right-segment-height': right?.height,
  })) {
    const size = value === undefined ? '' : `${value}px`;
    if (root.style.getPropertyValue(name) !== size) root.style.setProperty(name, size);
  }
  const styles = document.getElementById('viewport-split-styles');
  const media = right ? 'all' : viewportSplitMedia;
  if (!styles) {
    // An older service worker can refresh HTML and vendor JS separately.
    root.classList.toggle('viewport-split', split);
  } else if (styles.media !== media) {
    styles.media = media;
    document.dispatchEvent(new Event('viewportsplitmediachange'));
  }
  if (!changed || !pj.ready) return;
  for (const animation of viewportPaneAnimations) animation.cancel();
  viewportPaneAnimations = [];
  console.debug('[viewport-segments] side-by-side:', split);
  projectsLayout();
  pjRender();
  if (pjActive() && currentTask) projectsDecorateDetail(currentTask.id);
  animateViewportPanes();
}

// projectsInit runs once, when the app first connects.
function projectsInit() {
  if (pj.ready) return;
  syncViewportSplit();
  pj.ready = true;
  // A pre-upgrade board visit may have written the old one-shot return flag.
  pj.returning = pjLoadState();
  if (pj.returning) pjSaveState();
  const view = document.getElementById('hera-view');
  view.addEventListener('click', pjClick);
  view.addEventListener('keydown', e => {
    if (e.key === 'Escape') closeHeraSheet();
    if ((e.key === 'Enter' || e.key === ' ') && e.target.classList.contains('pj-row')) {
      e.preventDefault();
      e.target.click();
    }
  });
  document.getElementById('pj-filter').addEventListener('input', e => { pj.query = e.target.value; pjRender(); });
  document.getElementById('pj-tree').addEventListener('scroll', pjSaveState, { passive: true });
  pjLayoutQuery.addEventListener('change', () => { projectsLayout(); pjRender(); });
  viewportSplitQuery.addEventListener('change', syncViewportSplit);
  navigator.devicePosture?.addEventListener('change', syncViewportSplit);
  window.addEventListener('resize', syncViewportSplit);
  window.addEventListener('orientationchange', syncViewportSplit);
  window.addEventListener('pageshow', syncViewportSplit);
  window.visualViewport?.addEventListener('resize', syncViewportSplit);
  document.addEventListener('visibilitychange', () => { if (!document.hidden) syncViewportSplit(); });
  viewportPanes = document.querySelectorAll('#main-app > header, #main-app > .tabs, #tasks-view, .pj-rail, #pj-pane, #detail-view, #files-view, #artifacts-view');
  // Read the split before remembering pane bounds. Native CSS can reflow the
  // panes before JavaScript receives a media query or posture event.
  const observer = new ResizeObserver(() => {
    syncViewportSplit();
    if (!viewportPaneAnimations.length) viewportPaneBounds = measureViewportPanes();
  });
  const marker = document.getElementById('viewport-split-marker');
  if (marker) observer.observe(marker);
  for (const pane of viewportPanes) observer.observe(pane);
  viewportReducedMotion.addEventListener('change', () => {
    if (viewportReducedMotion.matches) {
      for (const animation of viewportPaneAnimations) animation.cancel();
    }
  });
  window.addEventListener('resize', pjMeasure);
}

// projectsLayout is called on every tab switch.
function projectsLayout() {
  const on = pjActive();
  document.body.classList.toggle('pj-tab', on);
  document.body.classList.toggle('pj-wide', on && pjIsWide());
  if (on && !pj.timer && !window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
    pj.timer = setInterval(() => {
      pj.spin = (pj.spin + 1) % PJ_SPINNER.length;
      for (const el of document.querySelectorAll('#hera-view .pj-ico.run')) el.textContent = PJ_SPINNER[pj.spin];
    }, 120);
  } else if (!on && pj.timer) {
    clearInterval(pj.timer);
    pj.timer = null;
  }
  if (on) pjMeasure();
}

function pjMeasure() {
  if (!pjActive() || viewportPaneAnimations.length) return;
  const view = document.getElementById('hera-view');
  document.documentElement.style.setProperty('--pj-top', view.getBoundingClientRect().top + window.scrollY + 'px');
  const pane = document.getElementById('pj-pane');
  if (pjIsWide() && pane) {
    const r = pane.getBoundingClientRect();
    document.documentElement.style.setProperty('--pj-pane-left', r.left + 'px');
    document.documentElement.style.setProperty('--pj-pane-top', r.top + 'px');
  }
}

async function loadHera() {
  projectsInit(); // also covers a boot that started offline
  const statusEl = document.getElementById('hera-status');
  try {
    const r = await api('/api/hera');
    if (!r.ok) throw new Error('HTTP ' + r.status);
    pj.data = await r.json();
    // Drive the same connection tracking refresh() does: the 5s tick calls
    // loadHera() instead while this tab is foregrounded.
    onConnectSuccess();
    document.getElementById('conn-dot').className = 'status-dot ok';
  } catch (e) {
    document.getElementById('conn-dot').className = 'status-dot err';
    onConnectFailure();
    heraStatusLine('Failed to load projects: ' + e.message, true);
    return;
  }
  if (statusEl.dataset.load === '1') heraStatusLine('', false);
  pj.index = pjIndex(pj.data);
  const view = pjActive() ? pj.pendingView : null;
  const task = view ? pjRestoreView(view) : null;
  projectsLayout();
  pjRender();
  if (task) openDetail(task.id);
  else if (view) saveLastView();
}

function pjSelectedRole(taskId) {
  if (!pj.sel || !pj.index) return;
  const [kind, id] = pj.sel.split(':');
  const orch = kind === 'o' ? pj.index.orch.get(Number(id)) : null;
  const role = orch ? pjCoord(orch) : pj.index.role.get(Number(id));
  if (role && (!taskId || role.task_id === taskId)) return role.role_id;
}

function pjRestoreView(view) {
  pj.pendingView = null;
  const task = restorableTask(view.taskId);
  const role = pj.index.role.get(view.roleId);
  const roleOrch = role && pj.index.orch.get(role.orch_id);
  const validRole = role?.live && !role.archived && !roleOrch?.archived &&
    restorableTask(role.task_id) && (!view.taskId || role.task_id === task?.id);
  const selectedTask = view.roleId != null && !validRole ? null : task;
  pj.sel = validRole ? (role.kind === 'coordinator' ? 'o:' + role.orch_id : 'r:' + role.role_id) : null;
  if (pjIsWide() && Object.hasOwn(view, 'boardId')) {
    const orch = pj.index.orch.get(view.boardId);
    const coord = orch && pjCoord(orch);
    const validBoard = coord?.live && !orch.archived && !coord.archived && restorableTask(coord.task_id);
    pj.board = validBoard && (!view.taskId || selectedTask) && (view.roleId == null || validRole) ? orch.id : null;
    pj.autoBoard = false;
  }
  console.debug('[last-view] Projects selection', selectedTask ? 'session' : pj.sel ? 'role' : pj.board ? 'board' : 'none');
  return selectedTask;
}

function pjRender() {
  if (!pj.data) return;
  const tree = document.getElementById('pj-tree');
  const rows = pjRows(pj.data, pj);
  const wide = pjIsWide();
  if (wide && pj.autoBoard) {
    const chosen = pj.board != null && pj.index.orch.get(pj.board);
    if (!chosen) {
      const first = rows.find(r => r.type === 'orch');
      pj.board = first ? first.orch.id : null;
      if (pj.board != null && pjActive()) saveLastView();
    }
  }
  let html = rows.map(pjRowHTML).join('');
  if (!rows.length) {
    html = '<div class="pj-empty pj-blank">' + (pj.query.trim()
      ? 'No projects match. Clear the filter or start one with + Project.'
      : 'No projects yet. Start one with + Project.') + '</div>';
  }
  // Rewriting identical markup every poll would drop focus and flicker.
  if (html !== pj.html) {
    pj.html = html;
    tree.innerHTML = html;
  }
  if (pj.restoreScroll != null && tree.clientHeight) {
    tree.scrollTop = pj.restoreScroll;
    pj.restoreScroll = null;
  }
  const waiting = pjTargets(pj.data).length;
  const jump = document.getElementById('pj-jump');
  jump.hidden = !waiting;
  jump.textContent = '? ' + waiting;
  jump.setAttribute('aria-label', 'Jump to next of ' + waiting + ' waiting on you');
  pjRenderPane();
  pjMeasure();
}

const pjIcon = g => '<span class="pj-ico ' + g.cls + '" title="' + g.label + '" aria-label="' + g.label + '">' +
  g.ch + '</span>'; // a fixed frame: the timer animates it in place

function pjEnvelope(coord) {
  if (!coord) return '';
  if (coord.board_unavailable) return '<span class="pj-env off" title="Board unavailable">✉ ?</span>';
  if (!coord.board_level) return '';
  return '<span class="pj-env ' + escAttr(coord.board_level) + '" title="Unread board items">✉ ' + Number(coord.board_unread) + '</span>';
}

const pjIndent = depth => depth ? ' style="--pj-depth:' + Number(depth) + '"' : '';
const pjChevron = (open, id) => '<button type="button" class="pj-chev" data-a="toggle" data-o="' + Number(id) +
  '" aria-expanded="' + !!open + '" aria-label="Show agents">' + (open ? '▾' : '▸') + '</button>';

function pjSubline(o, lead) {
  const parts = [lead, o.agent_count + ' agent' + (o.agent_count === 1 ? '' : 's'),
    o.total_cost_usd ? '$' + o.total_cost_usd.toFixed(2) : ''].filter(Boolean);
  return '<small>' + esc(parts.join(' · ')) + '<span class="pj-out"> ↗</span></small>';
}

function pjRowHTML(row) {
  if (row.type === 'section') {
    const badge = row.waiting ? ' <span class="pj-env needs">? ' + row.waiting + '</span>' : '';
    if (row.fixed) return '<div class="pj-sec">' + esc(row.label) + '</div>';
    return '<button type="button" class="pj-sec" data-a="section" data-k="' + escAttr(row.key) + '" aria-expanded="' + row.open + '">' +
      (row.open ? '▾ ' : '▸ ') + esc(row.label) + badge + '</button>';
  }
  if (row.type === 'fold') {
    return '<button type="button" class="pj-fold" data-a="hidden" data-o="' + Number(row.orchId) + '"' + pjIndent(row.depth) + '>' +
      (row.open ? '▾' : '▸') + ' Archive (' + Number(row.count) + ')</button>';
  }
  if (row.type === 'empty') return '<div class="pj-empty"' + pjIndent(row.depth) + '>' + esc(row.text) + '</div>';

  const wide = pjIsWide();
  const dim = row.dim ? ' dim' : '';
  if (row.type === 'orch') {
    const o = row.orch;
    const sel = pj.sel === row.key || (wide && pj.board === o.id) ? ' sel' : '';
    const repo = row.role ? row.role.argus_project : '';
    return '<div class="pj-row coord' + sel + dim + '" tabindex="0" data-a="board" data-o="' + Number(o.id) + '" data-key="' + row.key + '"' + pjIndent(row.depth) + '>' +
      pjChevron(row.open, o.id) + pjIcon(pjGlyph(row.role, row.dim)) +
      '<span class="pj-name"><span>' + esc(o.name) + '</span>' + pjSubline(o, repo) + '</span>' +
      pjEnvelope(row.role) +
      (row.role && row.role.task_id ? '<button type="button" class="pj-join" data-a="join" data-r="' + Number(row.role.role_id) + '">Join</button>' : '') +
      '<button type="button" class="pj-more" data-a="orchmenu" data-o="' + Number(o.id) + '" aria-label="Project actions">⋯</button></div>';
  }

  const r = row.role;
  const c = row.child;
  const childCoord = c ? pjCoord(c) : null;
  const sel = pj.sel === row.key || (c && wide && pj.board === c.id) ? ' sel' : '';
  const ctx = pjContext(r);
  const act = c ? 'data-a="board" data-o="' + Number(c.id) + '"' : 'data-a="join" data-r="' + Number(r.role_id) + '"';
  return (row.crumb ? '<div class="pj-crumb">' + esc(row.crumb) + '</div>' : '') +
    '<div class="pj-row' + (c ? ' coord' : '') + sel + dim + '" tabindex="0" ' + act + ' data-key="' + row.key + '"' + pjIndent(row.depth) + '>' +
    (c ? pjChevron(row.open, c.id) : '') + pjIcon(pjGlyph(r, row.dim)) +
    '<span class="pj-name"><span>' + esc(r.name) + '</span>' + (c ? pjSubline(c, 'sub-coordinator') : '') + '</span>' +
    pjEnvelope(childCoord) +
    (pjHasPR(r) ? '<span class="pj-pr" title="PR ' + escAttr(r.pr_state) + '">PR</span>' : '') +
    (c ? '<button type="button" class="pj-join" data-a="join" data-r="' + Number(r.role_id) + '">Join</button>'
      : '<span class="pj-ctx ' + (ctx ? ctx.cls + '" title="context ' + Number(ctx.percent) + '%">' + ctx.ch : '">') + '</span>') +
    '<button type="button" class="pj-more" data-a="rolemenu" data-r="' + Number(r.role_id) + '" aria-label="Agent actions">⋯</button></div>';
}

function pjClick(e) {
  const sheet = document.getElementById('hera-sheet');
  if (sheet.contains(e.target)) return;
  const el = e.target.closest('[data-a]');
  if (!el) return;
  const a = el.dataset.a;
  const o = Number(el.dataset.o);
  const r = Number(el.dataset.r);
  const flip = set => (set.has(o) ? set.delete(o) : set.add(o));
  if (a === 'toggle') flip(pj.open);
  else if (a === 'hidden') flip(pj.hidden);
  else if (a === 'section') {
    const k = el.dataset.k;
    if (k === 'free') pj.free = !pj.free;
    else if (k === 'arch') pj.arch = !pj.arch;
    else pj.group = k.slice(2);
  } else if (a === 'board') return pjSelectBoard(o);
  else if (a === 'join' || a === 'join-fullscreen') return pjJoin(r, a === 'join-fullscreen');
  else if (a === 'orchmenu') return openHeraMenu('orch', o);
  else if (a === 'rolemenu') return openHeraMenu('role', r);
  else if (a === 'openboard') return pjOpenBoard(r);
  else if (a === 'jump') return pjJump();
  else if (a === 'new') return openNewProject();
  else return;
  pjSaveState();
  pjRender();
}

// Wide: show the board beside the tree. Narrow: leave for Decide.
function pjSelectBoard(orchId) {
  const o = pj.index.orch.get(orchId);
  const coord = o && pjCoord(o);
  if (!pjIsWide()) {
    if (!coord) return showToast('This project has no coordinator board.');
    return pjOpenBoard(coord.role_id);
  }
  if (isDetailViewOpen()) closeDetail();
  pj.board = orchId;
  pj.sel = null;
  pjSaveState();
  saveLastView();
  pjRender();
}

async function pjDecisionURL(roleId) {
  const r = await api('/api/hera/roles/' + Number(roleId) + '/board/decision-link', { method: 'POST', body: '{}', cache: 'no-store' });
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(data.error || 'HTTP ' + r.status);
  const url = new URL(data.url || '', location.origin);
  if (url.origin !== location.origin || url.pathname !== '/decide' || !url.hash.startsWith('#ticket=')) {
    throw new Error('unexpected board link');
  }
  return url;
}

let pjLeaving = false;
async function pjOpenBoard(roleId) {
  if (pjLeaving) return;
  pjLeaving = true;
  try {
    const url = await pjDecisionURL(roleId);
    pjSaveState();
    saveLastView();
    location.assign(url);
  } catch (e) {
    showToast('Could not open the board: ' + e.message);
  } finally {
    pjLeaving = false;
  }
}

async function pjCanFrame() {
  if (pj.frame == null) {
    try {
      const r = await fetch('/decide', { method: 'HEAD', cache: 'no-store' });
      pj.frame = r.ok && pjFramable(r.headers);
    } catch (e) {
      return false; // transient: ask again next render
    }
  }
  return pj.frame;
}

// The pane is rebuilt only when its subject changes: a decision ticket is
// single-use and a reload would lose the user's place in the board.
async function pjRenderPane() {
  const pane = document.getElementById('pj-pane');
  if (!pjIsWide()) { pj.paneKey = ''; pane.innerHTML = ''; return; }
  const o = pj.board != null ? pj.index.orch.get(pj.board) : null;
  const coord = o ? pjCoord(o) : null;
  const key = o ? [o.id, o.name, coord ? coord.role_id : 0, coord && coord.task_id ? 1 : 0].join(':') : 'none';
  if (key === pj.paneKey) return;
  pj.paneKey = key;
  if (!o) { pane.innerHTML = '<div class="pj-linkout"><span>Select a project to see its board.</span></div>'; return; }
  pane.innerHTML = '<div class="pj-phead"><span class="pj-name">' + esc(o.name) + '</span>' +
    (coord && coord.task_id ? '<button type="button" class="pj-join" data-a="join-fullscreen" data-r="' + Number(coord.role_id) + '">Join session</button>' : '') +
    '</div><div class="pj-board"></div>';
  const body = pane.querySelector('.pj-board');
  if (!coord) { body.innerHTML = '<div class="pj-linkout"><span>This project has no coordinator board.</span></div>'; return; }
  const linkOut = why => {
    body.innerHTML = '<div class="pj-linkout"><b>' + esc(o.name) + ' board</b><span>' + esc(why) + '</span>' +
      '<button type="button" class="primary" data-a="openboard" data-r="' + Number(coord.role_id) + '">Open board ↗</button></div>';
  };
  linkOut('Open it in Takk Decide.');
  if (!await pjCanFrame() || pj.paneKey !== key) return;
  try {
    const url = await pjDecisionURL(coord.role_id);
    if (pj.paneKey !== key) return;
    const frame = document.createElement('iframe');
    frame.title = o.name + ' board';
    frame.src = url.href;
    body.replaceChildren(frame);
  } catch (e) {
    if (pj.paneKey === key) linkOut(e.message);
  }
}

async function pjJoin(roleId, fullscreen = false) {
  const r = pj.index.role.get(roleId);
  if (!r) return;
  closeHeraSheet();
  if (r.planned) return showToast('Planned: it starts when the work it waits on is done.');
  if (!r.task_id) return showToast('This role has no session.');
  pj.sel = r.kind === 'coordinator' ? 'o:' + r.orch_id : 'r:' + r.role_id;
  if (pjIsWide() && r.kind === 'coordinator') pj.board = r.orch_id;
  pjSaveState();
  pjRender();
  if (isDetailViewOpen()) closeDetail();
  await openTaskById(r.task_id, fullscreen);
}

// projectsDecorateDetail labels the session overlay for where it was opened from.
function projectsDecorateDetail(taskId) {
  const back = document.querySelector('#detail-view .detail-back');
  const board = document.getElementById('detail-board');
  const fromProjects = pjActive();
  back.textContent = fromProjects ? (pjIsWide() ? '‹ Board' : '‹ Projects') : '← Back';
  let coord = null;
  if (fromProjects && !pjIsWide() && pj.index) {
    for (const r of pj.index.role.values()) {
      if (r.kind === 'coordinator' && r.task_id === taskId) { coord = r; break; }
    }
  }
  board.hidden = !coord;
  board.onclick = coord ? () => pjOpenBoard(coord.role_id) : null;
}

function pjJump() {
  const targets = pjTargets(pj.data);
  if (!targets.length) return;
  const t = targets[++pj.jump % targets.length];
  pj.query = '';
  document.getElementById('pj-filter').value = '';
  if (t.root) {
    if (t.root.archived) pj.arch = true;
    else if (!t.root.pinned) pj.group = t.root.kanban_status || 'active';
    if (pjIsWide()) pj.board = t.root.id;
  } else {
    pj.free = true;
  }
  for (const id of t.open) pj.open.add(id);
  pj.sel = t.key;
  if (isDetailViewOpen()) closeDetail();
  pjSaveState();
  saveLastView();
  pjRender();
  document.querySelector('#pj-tree [data-key="' + t.key + '"]')?.scrollIntoView({ block: 'center' });
}

// ---- sheets and mutations ----

function closeHeraSheet() {
  document.getElementById('hera-sheet').classList.remove('open');
}

function heraStatusLine(msg, isErr) {
  const el = document.getElementById('hera-status');
  el.classList.toggle('error', !!isErr);
  el.dataset.load = msg.startsWith('Failed to load') ? '1' : '';
  el.textContent = msg;
}

async function heraAction(path, body, opts = {}) {
  closeHeraSheet();
  try {
    const r = await api(path, { method: opts.method || 'POST', body: body ? JSON.stringify(body) : undefined });
    if (!r.ok) {
      let msg = 'HTTP ' + r.status;
      try { const j = await r.json(); if (j && j.error) msg = j.error; } catch (_) {}
      if (r.status === 403) msg = 'Requires the master token';
      throw new Error(msg);
    }
    heraStatusLine('', false);
    await loadHera();
    if (opts.done) showToast(opts.done);
    return true;
  } catch (e) {
    heraStatusLine('Project action failed: ' + e.message, true);
    return false;
  }
}

function pjOpenSheet(title) {
  const sheet = document.querySelector('#hera-sheet .sheet');
  sheet.innerHTML = '';
  const h = document.createElement('div');
  h.className = 'sheet-title';
  h.textContent = title;
  sheet.appendChild(h);
  document.getElementById('hera-sheet').classList.add('open');
  return sheet;
}

function openHeraMenu(kind, id) {
  const isOrch = kind === 'orch';
  const obj = pj.index && (isOrch ? pj.index.orch : pj.index.role).get(id);
  if (!obj) return;
  const base = '/api/hera/' + (isOrch ? 'orchestrators' : 'roles') + '/' + id;
  const sheet = pjOpenSheet(obj.name);
  const add = (label, fn, danger) => {
    const b = document.createElement('button');
    b.type = 'button';
    b.textContent = label;
    if (danger) b.className = 'danger';
    b.addEventListener('click', fn);
    sheet.appendChild(b);
  };
  if (isOrch && obj.bridge_parent_orch_id == null) {
    const seg = document.createElement('div');
    seg.className = 'pj-seg';
    for (const g of PJ_GROUPS) {
      const b = document.createElement('button');
      b.type = 'button';
      b.textContent = g;
      if ((obj.kanban_status || 'active') === g) b.className = 'on';
      b.addEventListener('click', () => {
        pj.group = g;
        pjSaveState();
        heraAction(base + '/kanban', { status: g }, { done: 'Moved to ' + g });
      });
      seg.appendChild(b);
    }
    sheet.appendChild(seg);
  }
  if (!isOrch && obj.task_id) add('Join session', () => pjJoin(id));
  add(obj.pinned ? 'Unpin' : (isOrch ? 'Pin' : 'Pin to top'), () =>
    heraAction(base + (obj.pinned ? '/unpin' : '/pin'), null, { done: obj.pinned ? 'Unpinned' : 'Pinned' }));
  add('Rename…', () => {
    const name = prompt('Rename ' + (isOrch ? 'project' : 'role'), obj.name);
    if (name && name.trim() && name.trim() !== obj.name) heraAction(base + '/rename', { name: name.trim() }, { done: 'Renamed to ' + name.trim() });
    else closeHeraSheet();
  });
  if (!isOrch) {
    add('Set status…', () => {
      const st = prompt('Role status (idle, working, blocked, done)', obj.status || 'idle');
      if (st && st.trim()) heraAction(base + '/status', { status: st.trim().toLowerCase() }, { done: 'Status set to ' + st.trim().toLowerCase() });
      else closeHeraSheet();
    });
  }
  if (isOrch || obj.kind === 'worker') {
    add(obj.archived ? 'Unhide' : (isOrch ? 'Archive' : 'Hide (stops its session)'), () => {
      if (!obj.archived && !confirm((isOrch ? 'Archive "' : 'Hide "') + obj.name + '"?' +
          (isOrch ? '' : ' Its live session will be stopped; the worktree is kept.'))) { closeHeraSheet(); return; }
      heraAction(base + (obj.archived ? '/unarchive' : '/archive'), null,
        { done: obj.archived ? 'Restored "' + obj.name + '"' : (isOrch ? 'Archived "' : 'Hidden "') + obj.name + '"' });
    });
  }
  add(isOrch ? 'Nuke project…' : 'Nuke agent…', () => heraNuke(kind, id), true);
}

async function heraNuke(kind, id) {
  const isOrch = kind === 'orch';
  const obj = pj.index && (isOrch ? pj.index.orch : pj.index.role).get(id);
  if (!obj) return;
  closeHeraSheet();
  let msg;
  if (isOrch) {
    try {
      const r = await api('/api/hera/orchestrators/' + id + '/nuke-preview');
      if (!r.ok) throw new Error('HTTP ' + r.status);
      const p = (await r.json()).preview || {};
      msg = 'Nuke "' + obj.name + '" and its whole team?\n\nRemoves ' + p.orchestrators + ' orchestrator(s) and ' + p.agents +
        ' agent(s), stops their sessions and reclaims ' + p.worktrees + ' worktree(s) + branch(es). ' +
        p.preserved + ' task(s) bound in another project are preserved. Rows are retained in the DB.';
    } catch (e) {
      heraStatusLine('Project action failed: ' + e.message, true);
      return;
    }
  } else {
    msg = 'Nuke "' + obj.name + '"? Its session is stopped and its worktree reclaimed unless the task is bound elsewhere.';
  }
  if (!confirm(msg)) return;
  await heraAction('/api/hera/' + (isOrch ? 'orchestrators' : 'roles') + '/' + id + '/nuke', null,
    { done: 'Nuked "' + obj.name + '" — cleanup running in background' });
}

// ---- + Project ----

function pjFill(select, options) {
  select.replaceChildren(...options.map(([value, label]) => new Option(label, value)));
}

async function pjGet(path) {
  const r = await api(path);
  if (!r.ok) throw new Error('HTTP ' + r.status);
  return r.json();
}

async function openNewProject() {
  const sheet = pjOpenSheet('New project');
  sheet.insertAdjacentHTML('beforeend',
    '<form id="pj-new" novalidate>' +
    '<p class="pj-hint">Starts a coordinator that plans the work and spawns its own agents.</p>' +
    '<label for="pj-repo">Repository</label><select id="pj-repo"></select>' +
    '<label for="pj-goal">Goal</label><textarea id="pj-goal" placeholder="What should this project get done?"></textarea>' +
    '<label for="pj-name">Name (optional)</label><input id="pj-name" placeholder="Derived from the goal" autocomplete="off" autocapitalize="none">' +
    '<details><summary>Advanced</summary>' +
    '<label for="pj-backend">Agent (coordinators run on Claude)</label><select id="pj-backend"></select>' +
    '<label for="pj-account">Account</label><select id="pj-account"></select>' +
    '<label for="pj-model">Model</label><select id="pj-model"></select>' +
    '<label for="pj-branch">Base branch</label><input id="pj-branch" placeholder="Project default" autocomplete="off" autocapitalize="none">' +
    '</details>' +
    '<div class="pj-err" id="pj-err" role="alert"></div>' +
    '<div class="pj-formbtns"><button type="button" id="pj-cancel">Cancel</button><button type="submit" class="primary">Start project</button></div>' +
    '</form>');
  const el = id => document.getElementById(id);
  const err = el('pj-err');
  let backends = [];
  pjFill(el('pj-backend'), [['', 'Default']]);
  pjFill(el('pj-account'), [['', 'Auto (usage routing)']]);
  const models = () => {
    const b = backends.find(b => b.name === el('pj-backend').value);
    pjFill(el('pj-model'), [['', 'Backend default'], ...((b && b.models) || []).map(m => [m, m])]);
  };
  const accounts = async () => {
    const repo = el('pj-repo').value;
    try {
      const list = await pjGet('/api/accounts?project=' + encodeURIComponent(repo));
      if (el('pj-repo')?.value !== repo) return;
      pjFill(el('pj-account'), [['', 'Auto (usage routing)'],
        ...(list || []).filter(a => a.name !== 'default' && a.supports?.claude).map(a => [a.name, a.name])]);
    } catch (e) { /* Auto remains */ }
  };
  models();
  el('pj-cancel').onclick = closeHeraSheet;
  el('pj-backend').onchange = models;
  el('pj-repo').onchange = accounts;
  el('pj-new').onsubmit = pjSubmitNew;
  try {
    const [p, b] = await Promise.all([pjGet('/api/projects'), pjGet('/api/backends')]);
    if (!el('pj-repo')) return;
    pjFill(el('pj-repo'), (p.projects || []).map(n => [n, n]));
    backends = b.backends || [];
    pjFill(el('pj-backend'), [['', 'Default'], ...backends.filter(b => b.kind === 'claude').map(b => [b.name, b.label || b.name])]);
    models();
    await accounts();
  } catch (e) {
    err.textContent = 'Could not load the choices: ' + e.message;
  }
}

async function pjSubmitNew(e) {
  e.preventDefault();
  const el = id => document.getElementById(id);
  const err = el('pj-err');
  const submit = e.target.querySelector('[type="submit"]');
  const req = {
    project: el('pj-repo').value, prompt: el('pj-goal').value.trim(), name: el('pj-name').value.trim(),
    backend: el('pj-backend').value, account: el('pj-account').value, model: el('pj-model').value,
    branch: el('pj-branch').value.trim(),
  };
  if (!req.project) { err.textContent = 'Pick a repository.'; return; }
  if (!req.prompt) { err.textContent = 'Describe the goal first.'; return; }
  err.textContent = '';
  submit.disabled = true;
  submit.textContent = 'Starting…';
  try {
    // Worktree setup and agent start run before the response.
    const r = await api('/api/hera/orchestrators', { method: 'POST', body: JSON.stringify(req), timeoutMs: TASK_CREATE_TIMEOUT_MS });
    const data = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(data.error || 'HTTP ' + r.status);
    closeHeraSheet();
    pj.query = '';
    el('pj-filter').value = '';
    pj.group = 'active';
    pj.sel = 'o:' + data.orchestrator_id;
    pj.board = data.orchestrator_id;
    pjSaveState();
    await loadHera();
    await pjJoin(data.role_id);
  } catch (e2) {
    err.textContent = 'Could not start the project: ' + e2.message;
    submit.disabled = false;
    submit.textContent = 'Start project';
  }
}
