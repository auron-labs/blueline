// Lets the person point at an element of the page: it outlines the element
// under the pointer, swallows the page's own mouse handlers, and records the
// clicked element for the app to read. Escape cancels. window[token].settled
// resolves to "picked" or "cancelled" when the pick ends, and .el is then the
// picked element; the page gets no way to call the app.
//
// The pointer outlines the innermost element under it, so a container its
// children fill, such as a bordered list, is reached from the keyboard: Up
// outlines the parent of what is outlined, Down steps back towards the
// pointer, and Enter picks what is outlined. A click inside a raised outline
// picks the outline, not the child under the pointer.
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
//
// options.toolbar shows a bar at the bottom of the page with the keys and a
// Cancel button, for callers whose own UI is not beside the page (the browser
// extension). Keyboard focus can be outside the page there, in the address
// bar, where Escape never reaches the page. The bar sits at the bottom, clear
// of the popup and the address bar's dropdown, which open over the top of the
// page. After a pick the bar stays to report progress through
// result.say(text, tone) until result.dispose(ms).
(token, options) => {
  options = options || {};
  // A picker already running under this token is replaced, so a new pick
  // never runs beside an old one or inherits its listeners.
  const previous = window[token];
  if (previous && typeof previous.cancel === 'function') previous.cancel();
  if (previous && typeof previous.dispose === 'function') previous.dispose(0);
  let settle;
  const settled = new Promise((resolve) => { settle = resolve; });
  const result = { state: 'picking', el: null, settled, cancel: null, say: () => {}, dispose: () => {} };
  Object.defineProperty(window, token, { value: result, configurable: true, writable: true });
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

  // The bar lives in a closed shadow root so the page's styles cannot reach
  // it. Styles are set through the CSSOM, which a page's CSP does not block.
  let bar = null, barText = null, barKeys = null, barCancel = null, barTimer = 0;
  if (options.toolbar) {
    bar = document.createElement('div');
    bar.style.cssText = 'all:initial;position:fixed;z-index:2147483647;bottom:16px;left:50%;' +
      'transform:translateX(-50%);display:block;margin:0;padding:0';
    const shadow = bar.attachShadow({ mode: 'closed' });
    // Colours, sizes and spacing are the Blueline system's dark theme
    // (surface.raised, border.strong, text.primary and .secondary, the btn
    // component), as drawn in Browser extension.ble's page bar.
    const pill = document.createElement('div');
    pill.style.cssText = 'display:flex;align-items:center;gap:12px;box-sizing:border-box;max-width:calc(100vw - 24px);' +
      'padding:6px 6px 6px 12px;border:1px solid #34343A;border-radius:10px;background:#1E1E21;color:#EDEDEF;' +
      'font:500 13px/18px Inter,system-ui,-apple-system,"Segoe UI",sans-serif;box-shadow:0 4px 16px rgba(0,0,0,.25);' +
      'cursor:default;user-select:none;white-space:nowrap';
    barText = document.createElement('span');
    barKeys = document.createElement('span');
    barKeys.style.cssText = 'color:#A1A1A9;font-size:12px;overflow:hidden;text-overflow:ellipsis';
    barCancel = document.createElement('span');
    barCancel.setAttribute('role', 'button');
    barCancel.textContent = 'Cancel';
    barCancel.style.cssText = 'display:inline-flex;align-items:center;box-sizing:border-box;height:28px;padding:0 16px;' +
      'border:1px solid #34343A;border-radius:6px;color:#EDEDEF;cursor:pointer';
    pill.append(barText, barKeys, barCancel);
    shadow.appendChild(pill);
    barText.textContent = 'Click an element to send it to Blueline';
    root.appendChild(bar);
  }
  const removeBar = () => {
    clearTimeout(barTimer);
    if (bar) bar.remove();
    bar = null;
  };
  // say replaces the bar's text once the pick is over: 'busy', 'done' or
  // 'error'. It does nothing once the bar is gone.
  result.say = (text, tone) => {
    if (!bar) return;
    barText.textContent = text;
    barText.style.color = tone === 'error' ? '#FF6B6B' : '#EDEDEF';
    barKeys.textContent = '';
    barCancel.remove();
  };
  result.dispose = (ms) => {
    clearTimeout(barTimer);
    if (!ms) removeBar();
    else barTimer = setTimeout(removeBar, ms);
  };
  const onBar = (e) => !!bar && e.target === bar;
  // The keys only reach the page while it has keyboard focus. When the
  // address bar has it, the bar says so; pressing on the bar gives the page
  // focus without picking anything.
  const KEYS = '\u2191 \u2193 parent / child \u00b7 Enter picks \u00b7 Esc cancels';
  const UNFOCUSED = 'Click this bar to use \u2191 \u2193 and Esc';
  const hint = () => {
    if (!bar || result.state !== 'picking') return;
    const focused = typeof document.hasFocus !== 'function' || document.hasFocus();
    barKeys.textContent = focused ? KEYS : UNFOCUSED;
  };
  hint();
  const inside = (el, e) => {
    const r = el.getBoundingClientRect();
    return e.clientX >= r.left && e.clientX < r.right && e.clientY >= r.top && e.clientY < r.bottom;
  };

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

  // base is the innermost element under the pointer; target is the outlined
  // one, base itself or an ancestor the person raised it to with Up.
  let base = null, target = null, raised = false;
  // The element around el: its parent, then the frame holding its page. The
  // top page's body is as far as it goes.
  const up = (el) => {
    const doc = el.ownerDocument;
    const p = el.parentElement;
    if (p && p !== doc.documentElement) return p;
    if (doc === document) return null;
    return (doc.defaultView && doc.defaultView.frameElement) || null;
  };
  const contains = (outer, el) => {
    for (let n = el; n; n = up(n)) if (n === outer) return true;
    return false;
  };
  // The child of outer on the way down to el.
  const towards = (outer, el) => {
    let n = el;
    while (n && up(n) !== outer) n = up(n);
    return n || el;
  };
  const describe = (el) => {
    const tag = el.tagName.toLowerCase();
    const cls = typeof el.className === 'string' ? el.className.trim().split(/\s+/)[0] : '';
    const r = el.getBoundingClientRect();
    return (el.id ? tag + '#' + el.id : cls ? tag + '.' + cls : tag) + '  ' + Math.round(r.width) + ' x ' + Math.round(r.height);
  };
  const show = () => {
    if (!target) return;
    const r = target.getBoundingClientRect();
    const o = offset(target);
    const top = r.top + o.y;
    Object.assign(overlay.style, {
      display: 'block', left: r.left + o.x + 'px', top: top + 'px', width: r.width + 'px', height: r.height + 'px',
    });
    label.textContent = describe(target);
    label.style.top = top < 22 ? '2px' : '-20px';
  };
  // A touch event as a pointer: its touch point, and what is under it. A
  // touch's target stays where the touch began, so it is hit-tested here.
  const touch = (e) => {
    const t = (e.changedTouches && e.changedTouches[0]) || (e.touches && e.touches[0]);
    if (!t) return null;
    return { clientX: t.clientX, clientY: t.clientY, target: document.elementFromPoint(t.clientX, t.clientY) || e.target };
  };
  // Moving keeps a raised outline while the pointer stays inside it.
  const hover = (e) => {
    if (onBar(e)) return;
    const el = under(e);
    if (!el || el === bar) return;
    base = el;
    if (!(raised && target && contains(target, el))) {
      target = el;
      raised = false;
    }
    show();
  };
  const pick = (el) => {
    result.el = el;
    finish('picked');
  };
  // What a click or a lifted touch at e picks: the raised outline when it is
  // inside it, and otherwise what is under it. The bar's Cancel cancels.
  const pickAt = (e) => {
    if (onBar(e)) {
      if (barCancel && barCancel.isConnected && inside(barCancel, e)) finish('cancelled');
      return;
    }
    const el = under(e);
    if (el === bar) return;
    if (el && raised && target && contains(target, el)) pick(target);
    else if (el || target) pick(el || target);
  };
  const keys = (e) => {
    if (e.key === 'Escape') {
      swallow(e);
      finish('cancelled');
    } else if (e.key === 'ArrowUp' && target) {
      swallow(e);
      const p = up(target);
      if (p) {
        target = p;
        raised = true;
        show();
      }
    } else if (e.key === 'ArrowDown' && target) {
      swallow(e);
      if (raised && base) {
        target = towards(target, base);
        raised = target !== base;
        show();
      }
    } else if (e.key === 'Enter' && target) {
      swallow(e);
      pick(target);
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
    for (const [type, fn, opts] of listeners) window.removeEventListener(type, fn, opts);
    overlay.remove();
    unblock();
    root.style.cursor = cursor;
    if (state !== 'picked') removeBar();
    settle(state);
  };
  result.cancel = () => finish('cancelled');

  const swallow = (e) => { e.preventDefault(); e.stopImmediatePropagation(); };
  // A press on the bar keeps its default action, which focuses the page.
  const press = (e) => {
    if (onBar(e)) e.stopImmediatePropagation();
    else swallow(e);
  };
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
    if (p) pickAt(p);
    else if (target) pick(target);
  };
  const listeners = [
    ['mousemove', hover, true],
    ['wheel', wheel, { capture: true, passive: false }],
    ['scroll', show, true],
    ['resize', show, true],
    ['click', (e) => { swallow(e); pickAt(e); }, true],
    ['keydown', keys, true],
    // Touch listeners on the window are passive unless told otherwise.
    ['touchstart', touched, { capture: true, passive: false }],
    ['touchmove', touched, { capture: true, passive: false }],
    ['touchend', lifted, { capture: true, passive: false }],
    ['touchcancel', swallow, true],
    ['mousedown', press, true],
    ['pointerdown', press, true],
    ['focus', hint, false],
    ['blur', hint, false],
  ];
  for (const type of ['mouseup', 'pointerup', 'dblclick', 'auxclick', 'contextmenu']) {
    listeners.push([type, swallow, true]);
  }
  for (const [type, fn, opts] of listeners) window.addEventListener(type, fn, opts);
  return true;
}
