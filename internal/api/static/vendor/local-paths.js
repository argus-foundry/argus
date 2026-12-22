globalThis.BoardLocalPaths = globalThis.LocalPaths = (() => {
  const tokens = /\x60[^\x60]+\x60|\b[a-zA-Z][a-zA-Z0-9+.-]*:\/\/[^\s<>"'\x60]+|"(?:~\/|\/(?!\/))[^"\r\n\x60<>]+"|'(?:~\/|\/(?!\/))[^'\r\n\x60<>]+'|(?:~\/|\/(?!\/))[^\s<>"'\x60*]+/g;
  const brackets = {')': '(', ']': '[', '}': '{'};
  let notice, noticeTimer;
  let baseURL = '', renderMarkdown;
  const viewers = new WeakMap();

  function configure(options = {}) {
    const path = options.baseURL || '';
    baseURL = /^\/(?!\/)[^\\?#\s]*$/.test(path) ? path : '';
    renderMarkdown = options.renderMarkdown;
  }

  function endpoint(doc, route, path) {
    if (!baseURL) return null;
    const base = new URL(baseURL, doc.location.origin);
    if (base.origin !== doc.location.origin) return null;
    // Use an absolute URL even on host pages that set a <base> element.
    return base.origin + base.pathname.replace(/\/+$/, '') + '/' + route + '?path=' + encodeURIComponent(path);
  }

  function trimPath(path) {
    const excess = Object.fromEntries(Object.entries(brackets).map(([close, open]) => [
      close, path.split(close).length - path.split(open).length,
    ]));
    let end = path.length;
    while (end) {
      const last = path[end - 1];
      if (/[.,!?:;]/.test(last)) end--;
      else if (excess[last] > 0) {
        excess[last]--;
        end--;
      } else break;
    }
    return path.slice(0, end);
  }

  function announce(doc, text) {
    if (!notice) {
      notice = doc.createElement('div');
      notice.className = 'local-path-notice';
      notice.setAttribute('role', 'status');
      doc.body.append(notice);
    }
    notice.textContent = text;
    notice.hidden = false;
    doc.defaultView.clearTimeout(noticeTimer);
    noticeTimer = doc.defaultView.setTimeout(() => { notice.hidden = true; }, 3200);
  }

  function manualCopy(doc, value) {
    const dialog = doc.createElement('dialog');
    dialog.className = 'local-path-copy';
    dialog.setAttribute('aria-label', 'Copy location');
    const label = doc.createElement('label');
    label.textContent = 'Copy this path.';
    const field = doc.createElement('textarea');
    field.readOnly = true;
    field.value = value;
    label.append(field);
    const close = doc.createElement('button');
    close.type = 'button';
    close.textContent = 'Close';
    close.addEventListener('click', () => dialog.close());
    dialog.addEventListener('close', () => dialog.remove());
    dialog.append(label, close);
    doc.body.append(dialog);
    dialog.showModal();
    field.focus();
    field.select();
  }

  async function copy(doc, value, status) {
    try {
      await doc.defaultView.navigator.clipboard.writeText(value);
    } catch {
      manualCopy(doc, value);
      return;
    }
    if (status) status.textContent = 'Path copied.';
    else announce(doc, 'Path copied.');
  }

  function action(node, label, path) {
    node.className = 'local-path-action';
    node.setAttribute('data-label', label);
    node.setAttribute('aria-label', label + ': ' + path);
    return node;
  }

  function renderPath(doc, path) {
    const group = doc.createElement('span');
    group.className = 'local-path';
    if (endpoint(doc, 'meta', path)) {
      const link = doc.createElement('a');
      const view = action(doc.createElement('a'), 'View', path);
      link.textContent = path;
      for (const anchor of [link, view]) {
        anchor.href = '#local-file-viewer';
        anchor.setAttribute('aria-haspopup', 'dialog');
        anchor.addEventListener('click', event => {
          event.preventDefault();
          open(path, anchor);
        });
      }
      group.append(link, view);
    } else {
      group.append(doc.createTextNode(path));
    }
    const button = action(doc.createElement('button'), 'Copy path', path);
    button.type = 'button';
    button.addEventListener('click', () => copy(doc, path));
    group.append(button);
    return group;
  }

  function element(doc, tag, className, text = '') {
    const node = doc.createElement(tag);
    node.className = className;
    node.textContent = text;
    return node;
  }

  function button(doc, text, click) {
    const node = element(doc, 'button', 'local-file-control', text);
    node.type = 'button';
    node.addEventListener('click', click);
    return node;
  }

  function rawLink(doc, text) {
    const link = element(doc, 'a', 'local-file-control', text);
    link.target = '_blank';
    link.rel = 'noopener noreferrer';
    return link;
  }

  function createViewer(doc) {
    const dialog = element(doc, 'dialog', 'local-file-viewer');
    const title = element(doc, 'h2', 'local-file-name');
    title.id = 'local-file-viewer-title';
    dialog.setAttribute('aria-labelledby', title.id);
    const header = element(doc, 'header', 'local-file-header');
    const actions = element(doc, 'div', 'local-file-actions');
    const path = element(doc, 'div', 'local-file-path');
    const openRaw = rawLink(doc, 'Open in new tab');
    const status = element(doc, 'span', 'local-file-copy-status');
    status.setAttribute('role', 'status');
    const copyPath = button(doc, 'Copy path', () => copy(doc, path.textContent, status));
    const close = button(doc, 'Close', () => dialog.close());
    const body = element(doc, 'div', 'local-file-body');
    const viewer = {dialog, title, path, openRaw, close, status, body};
    actions.append(copyPath, openRaw, close);
    header.append(title, path, actions, status);
    dialog.append(header, body);
    dialog.addEventListener('close', () => {
      // A close event can arrive after the host reopens the dialog.
      if (dialog.open) return;
      viewer.request?.abort();
      body.replaceChildren();
      if (viewer.opener?.isConnected) viewer.opener.focus({preventScroll: true});
      viewer.opener = null;
    });
    let backdropPress = false;
    dialog.addEventListener('pointerdown', event => { backdropPress = event.target === dialog; });
    dialog.addEventListener('click', event => {
      if (backdropPress && event.target === dialog) dialog.close();
    });
    dialog.addEventListener('keydown', event => {
      if (event.key !== 'Tab') return;
      const stops = [...dialog.querySelectorAll('a[href], button, [tabindex="0"]')]
        .filter(node => !node.hidden && !node.disabled);
      const first = stops[0], last = stops.at(-1);
      const active = doc.activeElement;
      if (event.shiftKey ? active === first : active === last) {
        event.preventDefault();
        (event.shiftKey ? last : first).focus();
      }
    });
    doc.body.append(dialog);
    viewers.set(doc, viewer);
    return viewer;
  }

  function message(viewer, text) {
    const node = element(viewer.body.ownerDocument, 'p', 'local-file-message', text);
    node.setAttribute('role', 'status');
    viewer.body.replaceChildren(node);
  }

  function download(viewer, file, raw, reason) {
    const doc = viewer.body.ownerDocument;
    const link = rawLink(doc, 'Open / download');
    link.href = raw;
    message(viewer, reason || 'Preview unavailable for this file type.');
    if (Number.isFinite(file.size) && file.size >= 0) {
      const size = new Intl.NumberFormat(undefined, {style: 'unit', unit: 'byte'}).format(file.size);
      viewer.body.append(element(doc, 'p', 'local-file-size', size));
    }
    viewer.body.append(link);
  }

  async function reason(response) {
    const problem = await response.json().catch(() => null);
    return typeof problem?.reason === 'string' ? problem.reason : '';
  }

  function imagePreview(viewer, file, source, request) {
    const doc = viewer.body.ownerDocument;
    const pane = element(doc, 'div', 'local-file-image-pane');
    pane.tabIndex = 0;
    pane.setAttribute('aria-label', 'Image preview');
    const image = element(doc, 'img', 'local-file-image');
    image.alt = file.name || viewer.title.textContent;
    const toggle = () => {
      const zoomed = pane.classList.toggle('zoomed');
      zoom.textContent = zoomed ? 'Zoom out' : 'Zoom in';
      zoom.setAttribute('aria-pressed', String(zoomed));
      if (!zoomed) pane.scrollTo(0, 0);
    };
    const zoom = button(doc, 'Zoom in', toggle);
    zoom.setAttribute('aria-pressed', 'false');
    image.addEventListener('click', () => { if (!pane.classList.contains('zoomed')) toggle(); });
    image.addEventListener('error', () => {
      if (!request.signal.aborted) message(viewer, 'The image could not be displayed.');
    });
    pane.append(image);
    viewer.body.replaceChildren(zoom, pane);
    image.src = source;
  }

  function textPreview(viewer, text) {
    const doc = viewer.body.ownerDocument;
    const pre = element(doc, 'pre', 'local-file-text', text);
    pre.tabIndex = 0;
    pre.setAttribute('aria-label', 'File content');
    const wrap = button(doc, 'Wrap lines', () => {
      wrap.setAttribute('aria-pressed', String(pre.classList.toggle('wrapped')));
    });
    wrap.setAttribute('aria-pressed', 'false');
    viewer.body.replaceChildren(wrap, pre);
  }

  async function preview(viewer, file, raw, request, fetchFile) {
    const doc = viewer.body.ownerDocument;
    if (file.kind === 'pdf' || file.kind === 'html') {
      const frame = element(doc, 'iframe', 'local-file-frame');
      frame.title = viewer.title.textContent + ' preview';
      if (file.kind === 'html') frame.setAttribute('sandbox', '');
      frame.src = raw;
      viewer.body.replaceChildren(frame);
      return;
    }
    if (!['image', 'markdown', 'text'].includes(file.kind)) {
      download(viewer, file, raw, file.reason);
      return;
    }
    const response = await fetchFile(raw);
    if (!response.ok) {
      const detail = await reason(response);
      if (request.signal.aborted) return;
      if (response.status === 413) download(viewer, file, raw, detail || 'Too large to preview.');
      else {
        viewer.openRaw.hidden = true;
        message(viewer, detail || 'This file could not be opened.');
      }
      return;
    }
    if (file.kind === 'image') {
      const blob = await response.blob();
      if (request.signal.aborted) return;
      const source = doc.defaultView.URL.createObjectURL(blob);
      request.signal.addEventListener('abort', () => doc.defaultView.URL.revokeObjectURL(source), {once: true});
      imagePreview(viewer, file, source, request);
    } else {
      const text = await response.text();
      if (request.signal.aborted) return;
      if (file.kind === 'markdown' && renderMarkdown) {
        const article = element(doc, 'article', 'local-file-markdown');
        article.append(renderMarkdown(text, doc));
        viewer.body.replaceChildren(article);
      } else textPreview(viewer, text);
    }
  }

  async function open(path, opener = globalThis.document?.activeElement) {
    const doc = opener?.ownerDocument || globalThis.document;
    const meta = endpoint(doc, 'meta', path);
    if (!meta) return;
    const raw = endpoint(doc, 'raw', path);
    const viewer = viewers.get(doc) || createViewer(doc);
    viewer.request?.abort();
    const request = new AbortController();
    viewer.request = request;
    if (!viewer.dialog.contains(opener)) viewer.opener = opener;
    viewer.title.textContent = path.split('/').filter(Boolean).at(-1) || path;
    viewer.path.textContent = path;
    viewer.status.textContent = '';
    viewer.openRaw.href = raw;
    viewer.openRaw.hidden = true;
    message(viewer, 'Loading preview…');
    if (!viewer.dialog.open) viewer.dialog.showModal();
    viewer.close.focus();

    const fetchFile = url => doc.defaultView.fetch(url, {
      credentials: 'include', mode: 'same-origin', redirect: 'error', signal: request.signal,
    });
    try {
      const response = await fetchFile(meta);
      const file = await response.json();
      if (request.signal.aborted) return;
      viewer.title.textContent = file.name || viewer.title.textContent;
      // Keep using the original path for both endpoint requests.
      if (file.allowed === true && file.path) viewer.path.textContent = file.path;
      if (response.status === 413 && file.allowed !== false) {
        viewer.openRaw.hidden = false;
        download(viewer, file, raw, file.reason || 'Too large to preview.');
      } else if (response.ok && file.allowed === true) {
        viewer.openRaw.hidden = false;
        if (file.too_large) download(viewer, file, raw, file.reason || 'Too large to preview.');
        else await preview(viewer, file, raw, request, fetchFile);
      } else {
        message(viewer, file.reason || 'This file could not be opened.');
      }
    } catch {
      if (!request.signal.aborted) message(viewer, 'This file could not be opened.');
    }
  }

  function* scan(text) {
    text = String(text ?? '');
    for (const match of text.matchAll(tokens)) {
      if (match.index && !/[\s([{]/.test(text[match.index - 1])) continue;
      const token = match[0];
      const quoted = token[0] === '"' || token[0] === "'";
      if (!quoted && !token.startsWith('~/') && !token.startsWith('/')) continue;
      const path = quoted ? token.slice(1, -1) : trimPath(token);
      if (/\p{Surrogate}/u.test(path) || path === '~/' || path === '/') continue;
      const start = match.index + Number(quoted);
      yield {path, start, end: start + path.length};
    }
  }

  function append(parent, text, doc = parent.ownerDocument) {
    text = String(text ?? '');
    let at = 0;
    for (const {path, start, end} of scan(text)) {
      parent.append(doc.createTextNode(text.slice(at, start)), renderPath(doc, path));
      at = end;
    }
    parent.append(doc.createTextNode(text.slice(at)));
  }

  return {append, configure, scan, open};
})();
