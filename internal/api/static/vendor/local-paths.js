globalThis.ArgusLocalPaths = (() => {
  const tokens = /\x60[^\x60]+\x60|\b[a-zA-Z][a-zA-Z0-9+.-]*:\/\/[^\s<>"'\x60]+|"(?:~\/|\/(?!\/))[^"\r\n\x60<>]+"|'(?:~\/|\/(?!\/))[^'\r\n\x60<>]+'|(?:~\/|\/(?!\/))[^\s<>"'\x60*]+/g;
  const brackets = {')': '(', ']': '[', '}': '{'};
  let notice, noticeTimer;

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

  function manualCopy(doc, value, fileURL) {
    const dialog = doc.createElement('dialog');
    dialog.className = 'local-path-copy';
    dialog.setAttribute('aria-label', 'Copy location');
    const label = doc.createElement('label');
    label.textContent = fileURL ? 'Copy this file URL, then paste it into the address bar.' : 'Copy this path.';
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

  async function copy(doc, value, fileURL) {
    try {
      await doc.defaultView.navigator.clipboard.writeText(value);
    } catch {
      manualCopy(doc, value, fileURL);
      return;
    }
    announce(doc, fileURL ? 'File URL copied. Paste it into the address bar.' : 'Path copied.');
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
    if (path.startsWith('/')) {
      const url = 'file://' + path.split('/').map(encodeURIComponent).join('/');
      const link = doc.createElement('a');
      const view = action(doc.createElement('a'), 'View in browser', path);
      link.textContent = path;
      for (const anchor of [link, view]) {
        anchor.href = url;
        if (doc.location.protocol === 'http:' || doc.location.protocol === 'https:') {
          anchor.title = 'Copy the file URL for the browser address bar';
          anchor.addEventListener('click', event => {
            event.preventDefault();
            return copy(doc, url, true);
          });
        }
      }
      group.append(link, view);
    } else {
      group.append(doc.createTextNode(path));
    }
    const button = action(doc.createElement('button'), 'Copy path', path);
    button.type = 'button';
    button.addEventListener('click', () => copy(doc, path, false));
    group.append(button);
    return group;
  }

  function append(parent, text, doc = parent.ownerDocument) {
    text = String(text ?? '');
    let at = 0;
    for (const match of text.matchAll(tokens)) {
      if (match.index && !/[\s([{]/.test(text[match.index - 1])) continue;
      const token = match[0];
      const quoted = token[0] === '"' || token[0] === "'";
      if (!quoted && !token.startsWith('~/') && !token.startsWith('/')) continue;
      const path = quoted ? token.slice(1, -1) : trimPath(token);
      if (/\p{Surrogate}/u.test(path) || path === '~/' || path === '/') continue;
      const start = match.index + Number(quoted);
      parent.append(doc.createTextNode(text.slice(at, start)), renderPath(doc, path));
      at = start + path.length;
    }
    parent.append(doc.createTextNode(text.slice(at)));
  }

  return {append};
})();
