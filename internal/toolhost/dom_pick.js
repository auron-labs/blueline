// Lets the person point at an element of the page: it outlines the element
// under the pointer, swallows the page's own mouse handlers, and records the
// clicked element for the app to read. Escape cancels. The app reads
// window[token].state; the page gets no way to call the app.
(token) => {
  const result = { state: 'picking', el: null, cancel: null };
  Object.defineProperty(window, token, { value: result, configurable: true });
  const root = document.documentElement;
  const cursor = root.style.cursor;
  root.style.cursor = 'crosshair';

  const overlay = document.createElement('div');
  overlay.style.cssText = 'position:fixed;display:none;pointer-events:none;z-index:2147483647;' +
    'box-sizing:border-box;border:2px solid #3b82f6;background:rgba(59,130,246,.16);margin:0;padding:0';
  const label = document.createElement('div');
  label.style.cssText = 'position:absolute;left:-2px;padding:1px 6px;font:11px/16px system-ui,sans-serif;' +
    'color:#fff;background:#3b82f6;white-space:nowrap;pointer-events:none';
  overlay.appendChild(label);
  root.appendChild(overlay);

  let hovered = null;
  const describe = (el) => {
    const tag = el.tagName.toLowerCase();
    const cls = typeof el.className === 'string' ? el.className.trim().split(/\s+/)[0] : '';
    const r = el.getBoundingClientRect();
    return (el.id ? tag + '#' + el.id : cls ? tag + '.' + cls : tag) + '  ' + Math.round(r.width) + ' x ' + Math.round(r.height);
  };
  const show = () => {
    if (!hovered) return;
    const r = hovered.getBoundingClientRect();
    Object.assign(overlay.style, {
      display: 'block', left: r.left + 'px', top: r.top + 'px', width: r.width + 'px', height: r.height + 'px',
    });
    label.textContent = describe(hovered);
    label.style.top = r.top < 22 ? '2px' : '-20px';
  };
  const finish = (state) => {
    if (result.state !== 'picking') return;
    result.state = state;
    for (const [type, fn, capture] of listeners) window.removeEventListener(type, fn, capture);
    overlay.remove();
    root.style.cursor = cursor;
  };
  result.cancel = () => finish('cancelled');

  const swallow = (e) => { e.preventDefault(); e.stopImmediatePropagation(); };
  const listeners = [
    ['mousemove', (e) => { if (e.target !== overlay) { hovered = e.target; show(); } }, true],
    ['scroll', show, true],
    ['resize', show, true],
    ['click', (e) => { swallow(e); result.el = e.target; finish('picked'); }, true],
    ['keydown', (e) => { if (e.key === 'Escape') { swallow(e); finish('cancelled'); } }, true],
  ];
  for (const type of ['mousedown', 'mouseup', 'pointerdown', 'pointerup', 'dblclick', 'auxclick', 'contextmenu', 'touchstart', 'touchend']) {
    listeners.push([type, swallow, true]);
  }
  for (const [type, fn, capture] of listeners) window.addEventListener(type, fn, capture);
  return true;
}
