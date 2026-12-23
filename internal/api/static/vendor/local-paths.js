globalThis.BoardLocalPaths = globalThis.LocalPaths = (() => {
  const tokens = /\x60[^\x60]+\x60|\b[a-zA-Z][a-zA-Z0-9+.-]{0,31}:\/\/[^\s<>"'\x60]+|"(?:~\/|\/(?!\/))[^"\r\n\x60<>]+"|'(?:~\/|\/(?!\/))[^'\r\n\x60<>]+'|(?:~\/|\/(?!\/))[^\s<>"'\x60*]+/g;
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

  function copyControl(path, doc) {
    const button = action(doc.createElement('button'), 'Copy path', path);
    button.type = 'button';
    button.addEventListener('click', () => copy(doc, path));
    return button;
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
    group.append(copyControl(path, doc));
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

  function setMenu(viewer, open, refocus) {
    viewer.menu.hidden = viewer.scrim.hidden = !open;
    viewer.toggle.setAttribute('aria-expanded', String(open));
    if (open) viewer.copyPath.focus();
    else if (refocus) viewer.toggle.focus();
  }

  function copyStatus(doc) {
    const status = element(doc, 'span', 'local-file-copy-status');
    status.setAttribute('role', 'status');
    return status;
  }

  function createViewer(doc) {
    const dialog = element(doc, 'dialog', 'local-file-viewer');
    const title = element(doc, 'h2', 'local-file-name');
    title.id = 'local-file-viewer-title';
    dialog.setAttribute('aria-labelledby', title.id);
    const header = element(doc, 'div', 'local-file-header');
    const toggle = button(doc, '⋯', () => setMenu(viewer, viewer.menu.hidden, true));
    toggle.className = 'local-file-icon';
    toggle.setAttribute('aria-label', 'File details');
    toggle.setAttribute('aria-expanded', 'false');
    toggle.setAttribute('aria-controls', 'local-file-menu');
    // Each image preview supplies what this does.
    const zoom = button(doc, '⊕', () => viewer.toggleZoom());
    zoom.className = 'local-file-icon';
    zoom.hidden = true;
    const close = button(doc, '✕', () => dialog.close());
    close.className = 'local-file-icon';
    close.setAttribute('aria-label', 'Close');
    // A press must not focus this: that closes the menu, which can shrink the
    // dialog and move the button before the click lands.
    close.addEventListener('mousedown', event => event.preventDefault());
    // The menu shares a grid cell with the content, so the dialog grows to fit it.
    const main = element(doc, 'div', 'local-file-main');
    // Frame and image presses don't reach the dialog, so catch them above the content.
    const scrim = element(doc, 'div', 'local-file-scrim');
    const menu = element(doc, 'div', 'local-file-menu');
    menu.id = 'local-file-menu';
    scrim.hidden = menu.hidden = true;
    const path = element(doc, 'div', 'local-file-path');
    const facts = element(doc, 'div', 'local-file-facts');
    const status = copyStatus(doc);
    const copyPath = button(doc, 'Copy path', () => copy(doc, path.textContent, status));
    const openRaw = rawLink(doc, 'Open in new tab');
    const tools = element(doc, 'div', 'local-file-tools');
    const body = element(doc, 'div', 'local-file-body');
    const viewer = {dialog, title, zoom, toggle, close, scrim, menu, path, facts, status, copyPath, openRaw, tools, body};
    menu.append(path, facts, copyPath, openRaw, tools, status);
    header.append(title, zoom, toggle, close);
    main.append(scrim, menu, body);
    dialog.append(header, main);
    dialog.addEventListener('close', () => {
      // A close event can arrive after the host reopens the dialog.
      if (dialog.open) return;
      viewer.request?.abort();
      setMenu(viewer, false);
      body.replaceChildren();
      tools.replaceChildren();
      if (viewer.opener?.isConnected) viewer.opener.focus({preventScroll: true});
      viewer.opener = null;
    });
    const inMenu = node => menu.contains(node) || toggle.contains(node);
    // Where the press started: a drag, such as selecting the path, can end elsewhere.
    let backdropPress = false, menuPress = false;
    dialog.addEventListener('pointerdown', event => {
      backdropPress = event.target === dialog;
      menuPress = inMenu(event.target);
    });
    dialog.addEventListener('click', event => {
      if (backdropPress && event.target === dialog) dialog.close();
      else if (!menu.hidden && !menuPress && !inMenu(event.target)) {
        setMenu(viewer, false, true);
      }
    });
    dialog.addEventListener('focusin', event => {
      const target = event.target;
      if (!menu.hidden && target !== dialog && !inMenu(target)) setMenu(viewer, false);
    });
    // Escape closes the menu first. `cancel` covers close requests with no key press.
    const dismissMenu = event => {
      if (menu.hidden) return;
      event.preventDefault();
      setMenu(viewer, false, true);
    };
    dialog.addEventListener('cancel', dismissMenu);
    dialog.addEventListener('keydown', event => {
      if (event.key === 'Escape') dismissMenu(event);
      if (event.key !== 'Tab') return;
      const stops = [...dialog.querySelectorAll('a[href], button, [tabindex="0"]')]
        .filter(node => !node.closest('[hidden]') && !node.disabled);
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
    viewer.tools.replaceChildren();
    viewer.zoom.hidden = true;
    viewer.body.replaceChildren(node);
  }

  // A state with no content to show keeps the path one press away.
  function unavailable(viewer, text, ...links) {
    const doc = viewer.body.ownerDocument;
    message(viewer, text);
    const actions = element(doc, 'div', 'local-file-actions');
    const status = copyStatus(doc);
    actions.append(...links, button(doc, 'Copy path', () => copy(doc, viewer.path.textContent, status)), status);
    viewer.body.append(actions);
  }

  function sizeText(size) {
    if (!Number.isFinite(size) || size < 0) return '';
    return new Intl.NumberFormat(undefined, {style: 'unit', unit: 'byte'}).format(size);
  }

  function download(viewer, file, raw, reason) {
    const doc = viewer.body.ownerDocument;
    const link = rawLink(doc, 'Open / download');
    link.href = raw;
    unavailable(viewer, reason || 'Preview unavailable for this file type.', link);
    const size = sizeText(file.size);
    if (size) viewer.body.lastChild.before(element(doc, 'p', 'local-file-size', size));
    viewer.body.prepend(element(doc, 'p', 'local-file-full-name', viewer.title.textContent));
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
    const show = zoomed => {
      pane.classList.toggle('zoomed', zoomed);
      const label = zoomed ? 'Zoom out' : 'Zoom in';
      viewer.zoom.textContent = zoomed ? '⊖' : '⊕';
      viewer.zoom.setAttribute('aria-label', label);
      viewer.zoom.title = label;
    };
    // Zoom means full width, so it only helps a picture that fits narrower than that.
    const measure = () => {
      const zoomable = image.naturalWidth > 0 &&
        pane.offsetWidth * image.naturalHeight / image.naturalWidth > pane.offsetHeight + 1;
      if (!zoomable) show(false);
      pane.classList.toggle('zoomable', zoomable);
      viewer.zoom.hidden = !zoomable;
    };
    const toggle = point => {
      if (!pane.classList.contains('zoomable')) return;
      setMenu(viewer, false);
      if (pane.classList.contains('zoomed')) {
        show(false);
        pane.scrollTop = 0;
        return;
      }
      // How far down the picture, inside its letterboxed fit, the press landed.
      let down = 0, offset = 0;
      if (point) {
        const box = image.getBoundingClientRect();
        const height = image.naturalHeight *
          Math.min(box.width / image.naturalWidth, box.height / image.naturalHeight);
        offset = point.clientY - box.top;
        down = Math.min(1, Math.max(0, (offset - (box.height - height) / 2) / height));
      }
      show(true);
      pane.scrollTop = down * image.offsetHeight - offset;
    };
    viewer.toggleZoom = () => toggle();
    image.addEventListener('click', toggle);
    image.addEventListener('load', measure);
    // Covers window resizes and rotation.
    const resized = new doc.defaultView.ResizeObserver(measure);
    resized.observe(pane);
    request.signal.addEventListener('abort', () => resized.disconnect(), {once: true});
    show(false);
    image.addEventListener('error', () => {
      if (!request.signal.aborted) unavailable(viewer, 'The image could not be displayed.');
    });
    pane.append(image);
    viewer.tools.replaceChildren();
    viewer.body.replaceChildren(pane);
    image.src = source;
  }

  function textPreview(viewer, text) {
    const doc = viewer.body.ownerDocument;
    const pre = element(doc, 'pre', 'local-file-text', text);
    pre.tabIndex = 0;
    pre.setAttribute('aria-label', 'File content');
    const wrap = button(doc, 'Wrap lines', () => {
      wrap.setAttribute('aria-pressed', String(pre.classList.toggle('wrapped')));
      setMenu(viewer, false, true);
    });
    wrap.setAttribute('aria-pressed', 'false');
    viewer.tools.replaceChildren(wrap);
    viewer.body.replaceChildren(pre);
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
        unavailable(viewer, detail || 'This file could not be opened.');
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
    viewer.facts.replaceChildren();
    setMenu(viewer, false);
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
      viewer.facts.replaceChildren(...[sizeText(file.size), file.media_type]
        .filter(Boolean).map(fact => element(doc, 'span', 'local-file-fact', fact)));
      if (response.status === 413 && file.allowed !== false) {
        viewer.openRaw.hidden = false;
        download(viewer, file, raw, file.reason || 'Too large to preview.');
      } else if (response.ok && file.allowed === true) {
        viewer.openRaw.hidden = false;
        if (file.too_large) download(viewer, file, raw, file.reason || 'Too large to preview.');
        else await preview(viewer, file, raw, request, fetchFile);
      } else {
        unavailable(viewer, file.reason || 'This file could not be opened.');
      }
    } catch {
      if (!request.signal.aborted) unavailable(viewer, 'This file could not be opened.');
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

  // Whether all of `text` is one path, bare or quoted, that this page can open.
  function whole(text, doc) {
    const [found] = scan(text);
    if (!found || !endpoint(doc, 'meta', found.path)) return false;
    const {start, end} = found;
    return (start === 0 && end === text.length) ||
      (start === 1 && end === text.length - 1 && /["']/.test(text[0]) && text[end] === text[0]);
  }

  // Whether this page can open `path`, which may hold spaces.
  const openable = (path, doc) => !!endpoint(doc, 'meta', path);

  return {append, configure, scan, open, whole, openable, copyControl};
})();
