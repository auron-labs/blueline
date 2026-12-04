// Lets the person point at an element of the page: it outlines the element
// under the pointer, swallows the page's own mouse handlers, and records the
// clicked element for the app to read. Escape cancels. The app reads
// window[token].state; the page gets no way to call the app.
//
// A frame takes the mouse events over it, so the picker would never see the
// pointer inside one. While picking, frames ignore the pointer and the picker
// finds them itself: it picks inside a frame whose page it can read, such as a
// same-origin preview, and the frame itself otherwise.
//
// Touch input picks too: a touch outlines the element under it, dragging
// moves the outline, and lifting picks. Firefox's responsive design mode
// turns the mouse into touches when touch simulation is on, and sends the
// page no mouse moves or clicks at all.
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

  // Each frame's own inline pointer-events, restored when picking ends.
  const FRAMES = 'iframe, frame, embed, object';
  const frames = new Map();
  const isFrame = (el) => !!el && el.nodeType === 1 && el.matches(FRAMES);
  const hold = (f) => f.style.setProperty('pointer-events', 'none', 'important');
  const release = (f) => {
    const [value, priority] = frames.get(f);
    f.style.removeProperty('pointer-events');
    if (value) f.style.setProperty('pointer-events', value, priority);
  };
  const block = (f) => {
    if (frames.has(f)) return;
    const style = f.style;
    frames.set(f, [style.getPropertyValue('pointer-events'), style.getPropertyPriority('pointer-events'), f.hasAttribute('style')]);
    hold(f);
  };
  const unblock = () => {
    for (const [f, [, , hadStyle]] of frames) {
      release(f);
      // Setting the attribute first: Chrome writes el.style back to the
      // attribute lazily, so removing it straight away leaves style="".
      const css = f.style.cssText;
      f.setAttribute('style', css);
      if (!css && !hadStyle) f.removeAttribute('style');
    }
    frames.clear();
  };
  document.querySelectorAll(FRAMES).forEach(block);

  const px = (v) => parseFloat(v) || 0;
  // Where a frame's page starts, in the viewport of the page holding it.
  const origin = (f) => {
    const r = f.getBoundingClientRect();
    const cs = getComputedStyle(f);
    return { x: r.left + f.clientLeft + px(cs.paddingLeft), y: r.top + f.clientTop + px(cs.paddingTop) };
  };
  const readable = (f) => {
    try {
      return f.contentDocument || null;
    } catch (e) {
      return null;
    }
  };
  // Where el's page starts in this page's viewport, through readable frames.
  const offset = (el) => {
    let x = 0, y = 0;
    for (let doc = el.ownerDocument; doc && doc !== document;) {
      const f = doc.defaultView && doc.defaultView.frameElement;
      if (!f) break;
      const o = origin(f);
      x += o.x;
      y += o.y;
      doc = f.ownerDocument;
    }
    return { x, y };
  };
  // The element under the event's pointer. The frames over the point take
  // the pointer back for the hit test, then the picker looks inside the frame
  // it hit when it can read its page.
  const under = (e) => {
    let x = e.clientX, y = e.clientY;
    let el = e.target;
    if (isFrame(el)) block(el); // added while picking
    const over = [];
    for (const f of frames.keys()) {
      if (!f.isConnected) continue;
      const r = f.getBoundingClientRect();
      if (x >= r.left && x < r.right && y >= r.top && y < r.bottom) over.push(f);
    }
    if (over.length) {
      over.forEach(release);
      el = document.elementFromPoint(x, y) || el;
      over.forEach(hold);
    }
    for (let doc; isFrame(el) && (doc = readable(el));) {
      const o = origin(el);
      x -= o.x;
      y -= o.y;
      const inner = doc.elementFromPoint(x, y);
      if (!inner) break;
      el = inner;
    }
    return el;
  };
  // What a wheel over el inside a frame scrolls: its nearest ancestor, up to
  // the frame's own page, that can still move that way. Wheels over this page
  // scroll as usual.
  const scroller = (el, dx, dy) => {
    const moves = (pos, size, client, delta) => size > client && (delta > 0 ? pos + client < size - 1 : delta < 0 && pos > 0);
    const scrolls = /auto|scroll|overlay/;
    for (let n = el; n && n.ownerDocument !== document;) {
      const doc = n.ownerDocument;
      const page = n === doc.scrollingElement;
      const cs = doc.defaultView.getComputedStyle(n);
      if ((page || scrolls.test(cs.overflowY)) && moves(n.scrollTop, n.scrollHeight, n.clientHeight, dy)) return n;
      if ((page || scrolls.test(cs.overflowX)) && moves(n.scrollLeft, n.scrollWidth, n.clientWidth, dx)) return n;
      n = n.parentElement || doc.defaultView.frameElement;
    }
    return null;
  };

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
    const o = offset(hovered);
    const top = r.top + o.y;
    Object.assign(overlay.style, {
      display: 'block', left: r.left + o.x + 'px', top: top + 'px', width: r.width + 'px', height: r.height + 'px',
    });
    label.textContent = describe(hovered);
    label.style.top = top < 22 ? '2px' : '-20px';
  };
  // A touch event as a pointer: its touch point, and what is under it. A
  // touch's target stays where the touch began, so it is hit-tested here.
  const touch = (e) => {
    const t = (e.changedTouches && e.changedTouches[0]) || (e.touches && e.touches[0]);
    if (!t) return null;
    return { clientX: t.clientX, clientY: t.clientY, target: document.elementFromPoint(t.clientX, t.clientY) || e.target };
  };
  const hover = (e) => {
    const el = under(e);
    if (el) {
      hovered = el;
      show();
    }
  };
  const wheel = (e) => {
    const n = scroller(under(e), e.deltaX, e.deltaY);
    if (!n) return;
    e.preventDefault();
    const unit = e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? n.clientHeight : 1;
    n.scrollBy(e.deltaX * unit, e.deltaY * unit);
    hover(e);
  };
  const finish = (state) => {
    if (result.state !== 'picking') return;
    result.state = state;
    for (const [type, fn, options] of listeners) window.removeEventListener(type, fn, options);
    overlay.remove();
    unblock();
    root.style.cursor = cursor;
  };
  result.cancel = () => finish('cancelled');

  const swallow = (e) => { e.preventDefault(); e.stopImmediatePropagation(); };
  // Cancelling the touch also stops the page's own touch handling, scrolling,
  // and the mouse events and click the browser would make from the touch.
  const touched = (e) => {
    swallow(e);
    const p = touch(e);
    if (p) hover(p);
  };
  const lifted = (e) => {
    swallow(e);
    const p = touch(e);
    const el = (p && under(p)) || hovered;
    if (!el) return;
    result.el = el;
    finish('picked');
  };
  const listeners = [
    ['mousemove', hover, true],
    ['wheel', wheel, { capture: true, passive: false }],
    ['scroll', show, true],
    ['resize', show, true],
    ['click', (e) => { swallow(e); result.el = under(e) || e.target; finish('picked'); }, true],
    ['keydown', (e) => { if (e.key === 'Escape') { swallow(e); finish('cancelled'); } }, true],
    // Touch listeners on the window are passive unless told otherwise.
    ['touchstart', touched, { capture: true, passive: false }],
    ['touchmove', touched, { capture: true, passive: false }],
    ['touchend', lifted, { capture: true, passive: false }],
    ['touchcancel', swallow, true],
  ];
  for (const type of ['mousedown', 'mouseup', 'pointerdown', 'pointerup', 'dblclick', 'auxclick', 'contextmenu']) {
    listeners.push([type, swallow, true]);
  }
  for (const [type, fn, options] of listeners) window.addEventListener(type, fn, options);
  return true;
}
