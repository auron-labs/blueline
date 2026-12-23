// Reads layout, computed style, text, images and inline SVG from a page into
// a JSON payload (see session.PrepareDOMCapture). It takes the element to
// capture; the page root is the document element. keep, when above 0, is how
// many items of each long repeated list to capture. With findOnly set it
// captures nothing and lists those lists instead. maxImageBytes is the
// largest image it keeps (contract.json). It only reads: nothing here calls
// into the app, and the payload is validated as data on receipt.
async (root, isPage, keep, findOnly, maxImageBytes) => {
  const MAX_NODES = 20000, MAX_DEPTH = 120, MAX_IMAGES = 60, MAX_SCROLL_HEIGHT = 10000;
  // How long one image may take to download before it is left to the app.
  const IMAGE_TIMEOUT_MS = 8000;
  // A long repeated list is at least REPEAT_MIN siblings of one shape that
  // span at least REPEAT_HEIGHT: the rows of a log table or a feed's items,
  // not a menu.
  const REPEAT_MIN = 30, REPEAT_HEIGHT = 2000;
  const timing = {};
  const lap = (name, since) => {
    const now = performance.now();
    timing[name] = Math.round(now - since);
    return now;
  };
  const SKIP = new Set(['SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE', 'HEAD', 'LINK', 'META', 'BR', 'WBR', 'TITLE']);
  const px = (v) => parseFloat(v) || 0;
  const imageSources = new Set();
  const canvases = new Map();
  let count = 0;

  const rect = (el) => {
    const r = el.getBoundingClientRect();
    return { x: r.left + scrollX, y: r.top + scrollY, w: r.width, h: r.height };
  };
  const nameOf = (el) => {
    const tag = el.tagName.toLowerCase();
    if (el.id) return tag + '#' + el.id;
    const cls = typeof el.className === 'string' ? el.className.trim().split(/\s+/)[0] : '';
    return cls ? tag + '.' + cls : tag;
  };
  const cornerRadii = (cs, w, h) => {
    const one = (v) => {
      const first = String(v).split(' ')[0];
      const n = parseFloat(first) || 0;
      return first.endsWith('%') ? (n / 100) * Math.min(w, h) : n;
    };
    const limit = Math.min(w, h) / 2;
    return [cs.borderTopLeftRadius, cs.borderTopRightRadius, cs.borderBottomRightRadius, cs.borderBottomLeftRadius]
      .map((v) => Math.min(one(v), limit));
  };
  const firstUrl = (value) => {
    const m = /url\((["']?)(.*?)\1\)/.exec(value || '');
    return m ? m[2] : '';
  };
  const flexLayout = (cs) => {
    if (!/flex$/.test(cs.display) || cs.flexWrap !== 'nowrap') return null;
    const column = cs.flexDirection.startsWith('column');
    return {
      dir: column ? 'column' : 'row',
      reverse: cs.flexDirection.endsWith('reverse'),
      gap: px(column ? cs.rowGap : cs.columnGap),
      padding: [cs.paddingTop, cs.paddingRight, cs.paddingBottom, cs.paddingLeft].map(px),
      justify: cs.justifyContent,
      align: cs.alignItems,
    };
  };

  const svgNumbers = (el, names) => names.map((n) => el[n].baseVal.value);
  const svgGeometry = (el) => {
    switch (el.tagName.toLowerCase()) {
      case 'path':
        return el.getAttribute('d') || '';
      case 'rect': {
        const [x, y, w, h] = svgNumbers(el, ['x', 'y', 'width', 'height']);
        const rx = Math.min(el.rx.baseVal.value || el.ry.baseVal.value, w / 2);
        const ry = Math.min(el.ry.baseVal.value || el.rx.baseVal.value, h / 2);
        if (!rx || !ry) return `M${x} ${y}H${x + w}V${y + h}H${x}Z`;
        return `M${x + rx} ${y}H${x + w - rx}A${rx} ${ry} 0 0 1 ${x + w} ${y + ry}V${y + h - ry}` +
          `A${rx} ${ry} 0 0 1 ${x + w - rx} ${y + h}H${x + rx}A${rx} ${ry} 0 0 1 ${x} ${y + h - ry}` +
          `V${y + ry}A${rx} ${ry} 0 0 1 ${x + rx} ${y}Z`;
      }
      case 'circle': {
        const [cx, cy, r] = svgNumbers(el, ['cx', 'cy', 'r']);
        return `M${cx - r} ${cy}A${r} ${r} 0 1 0 ${cx + r} ${cy}A${r} ${r} 0 1 0 ${cx - r} ${cy}Z`;
      }
      case 'ellipse': {
        const [cx, cy, rx, ry] = svgNumbers(el, ['cx', 'cy', 'rx', 'ry']);
        return `M${cx - rx} ${cy}A${rx} ${ry} 0 1 0 ${cx + rx} ${cy}A${rx} ${ry} 0 1 0 ${cx - rx} ${cy}Z`;
      }
      case 'line': {
        const [x1, y1, x2, y2] = svgNumbers(el, ['x1', 'y1', 'x2', 'y2']);
        return `M${x1} ${y1}L${x2} ${y2}`;
      }
      default: {
        const pts = Array.from(el.points || []);
        if (!pts.length) return '';
        const d = 'M' + pts.map((p) => p.x + ' ' + p.y).join('L');
        return el.tagName.toLowerCase() === 'polygon' ? d + 'Z' : d;
      }
    }
  };
  const svgShapes = (svg, box) => {
    const vb = svg.viewBox && svg.viewBox.baseVal;
    const viewBox = vb && vb.width && vb.height ? [vb.x, vb.y, vb.width, vb.height] : [0, 0, box.w, box.h];
    const shapes = [];
    for (const el of svg.querySelectorAll('path,rect,circle,ellipse,line,polyline,polygon')) {
      if (el.closest('defs,clipPath,mask,symbol,pattern,marker')) continue;
      const cs = getComputedStyle(el);
      if (cs.display === 'none' || cs.visibility === 'hidden') continue;
      let d = '';
      try { d = svgGeometry(el); } catch (e) { continue; }
      if (!d) continue;
      shapes.push({
        d, fill: cs.fill, stroke: cs.stroke, strokeWidth: px(cs.strokeWidth), opacity: parseFloat(cs.opacity),
        cap: cs.strokeLinecap, join: cs.strokeLinejoin,
      });
    }
    return { viewBox, shapes };
  };

  const collapseText = (raw, cs) => {
    const preserved = /^(pre|break-spaces)/.test(cs.whiteSpace);
    let text = preserved ? raw : raw.replace(/\s+/g, ' ').trim();
    if (!text.trim()) return '';
    if (cs.textTransform === 'uppercase') text = text.toUpperCase();
    else if (cs.textTransform === 'lowercase') text = text.toLowerCase();
    else if (cs.textTransform === 'capitalize') text = text.replace(/\b\p{L}/gu, (c) => c.toUpperCase());
    return text;
  };
  const textFont = (cs, color) => ({
    family: cs.fontFamily, size: px(cs.fontSize), weight: cs.fontWeight, style: cs.fontStyle,
    lineHeight: cs.lineHeight === 'normal' ? 0 : px(cs.lineHeight),
    letterSpacing: cs.letterSpacing === 'normal' ? 0 : px(cs.letterSpacing),
    color: color || cs.color, align: cs.textAlign, decoration: cs.textDecorationLine,
  });
  const textRun = (text, b, lines, cs, parentBox) => ({
    tag: '#text', name: 'text', text,
    x: b.left + scrollX - parentBox.x, y: b.top + scrollY - parentBox.y, w: b.width, h: b.height,
    lines, font: textFont(cs),
  });

  // Breaks a wrapped run into one item per line, for a run that starts or
  // ends mid-line (inline markup in a paragraph): one wrapped layer cannot
  // say that its first line is indented.
  const textLines = (node, cs, parentBox) => {
    const raw = node.nodeValue;
    const range = document.createRange();
    const lines = [];
    for (let i = 0; i < raw.length; i++) {
      range.setStart(node, i);
      range.setEnd(node, i + 1);
      const q = Array.from(range.getClientRects()).find((r) => r.width > 0 && r.height > 0);
      let line = lines[lines.length - 1];
      if (q) {
        if (!line || Math.abs(q.top - line.top) > q.height / 2) {
          line = { top: q.top, left: q.left, right: q.right, bottom: q.bottom, text: '' };
          lines.push(line);
        } else {
          line.left = Math.min(line.left, q.left);
          line.right = Math.max(line.right, q.right);
          line.bottom = Math.max(line.bottom, q.bottom);
        }
      }
      if (line) line.text += raw[i];
    }
    const items = [];
    for (const line of lines) {
      const text = collapseText(line.text, cs);
      if (!text) continue;
      const b = { left: line.left, top: line.top, width: line.right - line.left, height: line.bottom - line.top };
      items.push(textRun(text, b, 1, cs, parentBox));
    }
    return items;
  };

  const textItems = (node, cs, parentBox) => {
    const text = collapseText(node.nodeValue, cs);
    if (!text) return [];
    const range = document.createRange();
    range.selectNodeContents(node);
    const rects = Array.from(range.getClientRects()).filter((q) => q.width > 0 && q.height > 0);
    if (!rects.length) return [];
    const lineLefts = new Map();
    for (const q of rects) {
      const top = Math.round(q.top);
      lineLefts.set(top, Math.min(lineLefts.get(top) ?? Infinity, q.left));
    }
    const lefts = [...lineLefts.values()];
    const ragged = Math.max(...lefts) - Math.min(...lefts) > 1;
    if (lefts.length > 1 && ragged && /^(start|left|justify)$/.test(cs.textAlign)) {
      return textLines(node, cs, parentBox);
    }
    return [textRun(text, range.getBoundingClientRect(), lefts.length, cs, parentBox)];
  };

  // The visible text of an input, textarea or select: its value, else its
  // placeholder. These have no text nodes for the walk to find.
  const controlItem = (el, cs, box) => {
    const tag = el.tagName.toLowerCase();
    let text, color;
    if (tag === 'select') {
      if (el.multiple) return null;
      text = el.selectedOptions[0] ? el.selectedOptions[0].text.trim() : '';
    } else if (tag === 'input') {
      if (!/^(text|search|email|url|tel|number|password|date|datetime-local|month|week|time)$/.test(el.type)) return null;
      text = el.type === 'password' ? '\u2022'.repeat(el.value.length) : el.value;
    } else {
      text = el.value;
    }
    if (!text && tag !== 'select') {
      text = el.placeholder;
      color = getComputedStyle(el, '::placeholder').color;
    }
    if (!text) return null;
    const left = px(cs.borderLeftWidth) + px(cs.paddingLeft);
    const top = px(cs.borderTopWidth) + px(cs.paddingTop);
    const width = box.w - left - px(cs.borderRightWidth) - px(cs.paddingRight);
    const multiline = tag === 'textarea';
    const size = px(cs.fontSize);
    const lineHeight = cs.lineHeight === 'normal' ? size * 1.2 : px(cs.lineHeight);
    return {
      tag: '#text', name: 'text', text,
      x: left, y: multiline ? top : (box.h - lineHeight) / 2, w: width, h: multiline ? box.h - top : lineHeight,
      lines: multiline ? 2 : 1,
      font: textFont(cs, color),
    };
  };

  const walk = (el, parentBox, parentFlex, depth) => {
    if (count >= MAX_NODES || depth > MAX_DEPTH || SKIP.has(el.tagName)) return null;
    const cs = getComputedStyle(el);
    if (cs.display === 'none' || cs.visibility === 'hidden' || cs.opacity === '0') return null;
    if (cs.display === 'contents') {
      return { contents: childrenOf(el, parentBox, parentFlex, depth + 1) };
    }
    const box = rect(el);
    if (box.w < 1 && box.h < 1) return null;
    const isRoot = depth === 0;
    if (isRoot && isPage) {
      // The document element is as tall as the window when the content is
      // shorter: end the page where the body does.
      const body = rect(document.body);
      const bodyEnd = body.y + body.h + px(getComputedStyle(document.body).marginBottom) - box.y;
      box.w = Math.max(document.documentElement.scrollWidth, box.w);
      box.h = bodyEnd > 0 ? Math.max(bodyEnd, document.body.scrollHeight) : box.h;
    }
    count++;
    const tag = el.tagName.toLowerCase();
    const out = {
      tag, name: isRoot && isPage ? (document.title || location.host || 'page') : nameOf(el),
      x: isRoot ? 0 : box.x - parentBox.x, y: isRoot ? 0 : box.y - parentBox.y, w: box.w, h: box.h,
      opacity: parseFloat(cs.opacity),
      bg: cs.backgroundColor,
      radius: cornerRadii(cs, box.w, box.h),
      shadow: cs.boxShadow === 'none' ? '' : cs.boxShadow,
      clip: cs.overflowX !== 'visible' || cs.overflowY !== 'visible',
      absolute: cs.position === 'absolute' || cs.position === 'fixed',
      grow: parentFlex ? parseFloat(cs.flexGrow) || 0 : 0,
    };
    if (isRoot && isPage && (!out.bg || /rgba\(.*, 0\)$|transparent/.test(out.bg))) {
      const bodyBg = getComputedStyle(document.body).backgroundColor;
      out.bg = /rgba\(.*, 0\)$|transparent/.test(bodyBg) ? 'rgb(255, 255, 255)' : bodyBg;
    }
    const sides = ['Top', 'Right', 'Bottom', 'Left'];
    const widths = sides.map((s) => px(cs['border' + s + 'Width']));
    if (widths.some((w) => w > 0)) {
      out.border = {
        widths, colors: sides.map((s) => cs['border' + s + 'Color']), styles: sides.map((s) => cs['border' + s + 'Style']),
      };
    }
    const bgUrl = firstUrl(cs.backgroundImage);
    if (bgUrl) {
      out.bgImage = bgUrl;
      out.bgFit = cs.backgroundSize === 'contain' ? 'contain' : 'cover';
      imageSources.add(bgUrl);
    }
    if (tag === 'img') {
      out.src = el.currentSrc || el.src;
      out.fit = cs.objectFit;
      if (out.src) imageSources.add(out.src);
    } else if (tag === 'canvas') {
      out.src = 'canvas:' + canvases.size;
      canvases.set(out.src, el);
      out.fit = 'fill';
    } else if (tag === 'svg' || el instanceof SVGSVGElement) {
      out.svg = svgShapes(el, box);
    } else if (tag === 'input' || tag === 'textarea' || tag === 'select') {
      const item = controlItem(el, cs, box);
      if (item) {
        count++;
        out.children = [item];
      }
    } else {
      out.flex = flexLayout(cs);
      out.children = childrenOf(el, box, out.flex, depth + 1);
    }
    return out;
  };

  const childrenOf = (el, box, flex, depth) => {
    const list = [];
    // A closed <details> lays out only its first <summary>; the rest is
    // hidden but still has boxes.
    const closed = el.tagName === 'DETAILS' && !el.open;
    const summary = closed ? Array.from(el.children).find((c) => c.tagName === 'SUMMARY') : null;
    for (const node of el.childNodes) {
      if (count >= MAX_NODES) break;
      if (closed && node !== summary) continue;
      if (node.nodeType === Node.ELEMENT_NODE) {
        const item = walk(node, box, flex, depth);
        if (item && item.contents) list.push(...item.contents);
        else if (item) list.push(item);
      } else if (node.nodeType === Node.TEXT_NODE) {
        const items = textItems(node, getComputedStyle(el), box);
        count += items.length;
        list.push(...items);
      }
    }
    return list;
  };

  const toDataURL = (blob) => new Promise((resolve) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result);
    reader.onerror = () => resolve(null);
    reader.readAsDataURL(blob);
  });
  const load = async (src, signal) => {
    try {
      if (src.startsWith('canvas:')) return canvases.get(src).toDataURL('image/png');
      if (src.startsWith('data:')) return src.length < maxImageBytes ? src : null;
      const resp = await fetch(src, signal ? { signal } : undefined);
      if (!resp.ok) return null;
      let blob = await resp.blob();
      if (blob.size > maxImageBytes) return null;
      if (!/^image\/(png|jpeg|gif)$/.test(blob.type)) {
        // The project reads PNG, JPEG and GIF: redraw anything else as PNG.
        const bitmap = await createImageBitmap(blob);
        const canvas = document.createElement('canvas');
        canvas.width = bitmap.width;
        canvas.height = bitmap.height;
        canvas.getContext('2d').drawImage(bitmap, 0, 0);
        blob = await new Promise((resolve) => canvas.toBlob(resolve, 'image/png'));
      }
      return blob ? await toDataURL(blob) : null;
    } catch (e) {
      return null; // blocked by CORS or undecodable: the app tries the URL itself
    }
  };
  // An image whose server never finishes answering, such as a stream, would
  // otherwise hold the capture forever. Past the limit it is left to the app,
  // as a blocked one is.
  const grab = (src) => new Promise((resolve) => {
    const abort = typeof AbortController === 'function' ? new AbortController() : null;
    const timer = setTimeout(() => {
      if (abort) abort.abort();
      resolve(null);
    }, IMAGE_TIMEOUT_MS);
    load(src, abort && abort.signal).then((data) => {
      clearTimeout(timer);
      resolve(data);
    });
  });

  // The long repeated lists under root, outer lists before the lists inside
  // their items. Siblings share a shape when they have the same tag and the
  // same children's tags, so striped or selected rows still match.
  const findRepeats = () => {
    const shape = (el) => {
      let s = el.tagName;
      for (const c of el.children) s += ',' + c.tagName;
      return s;
    };
    const lists = [];
    for (const parent of [root, ...root.querySelectorAll('*')]) {
      if (parent.childElementCount < REPEAT_MIN) continue;
      let run = [], last = '';
      const close = () => {
        if (run.length < REPEAT_MIN) return;
        const height = run[run.length - 1].getBoundingClientRect().bottom - run[0].getBoundingClientRect().top;
        if (height >= REPEAT_HEIGHT) lists.push({ parent, items: run, height });
      };
      for (const child of parent.children) {
        if (SKIP.has(child.tagName)) continue;
        const s = shape(child);
        if (s !== last) {
          close();
          run = [];
          last = s;
        }
        run.push(child);
      }
      close();
    }
    return lists;
  };
  // inside reports whether el or an ancestor below root is in set.
  const inside = (el, set) => {
    for (let a = el; a && a !== root; a = a.parentElement) {
      if (set.has(a)) return true;
    }
    return false;
  };

  if (findOnly) {
    const started = performance.now();
    const items = new Set();
    const repeats = [];
    for (const list of findRepeats()) {
      if (!inside(list.parent, items)) {
        repeats.push({
          name: nameOf(list.parent) + ' › ' + nameOf(list.items[0]), count: list.items.length, height: Math.round(list.height),
        });
      }
      for (const item of list.items) items.add(item);
    }
    lap('find', started);
    return JSON.stringify({ repeats, timing });
  }

  // Every element whose style the capture changed, with its style attribute
  // before, so the page gets them all back before it can run other code.
  const changed = new Map();
  const restyle = (el, props) => {
    if (!changed.has(el)) changed.set(el, el.getAttribute('style'));
    for (const [name, value] of Object.entries(props)) el.style.setProperty(name, value, 'important');
  };

  // Hides all but the first keep items of each long repeated list, so the
  // page lays out as if the list were that long, and returns how many items
  // it hid. A list inside a hidden item is already gone.
  const trimRepeats = () => {
    if (!(keep > 0)) return 0;
    const hidden = new Set();
    for (const list of findRepeats()) {
      if (inside(list.parent, hidden)) continue;
      for (const item of list.items.slice(keep)) {
        hidden.add(item);
        restyle(item, { display: 'none' });
      }
    }
    return hidden.size;
  };

  // Scroll containers show only part of their content; the design should hold
  // all of it, up to MAX_SCROLL_HEIGHT: a longer feed or log stays clipped to
  // its visible box rather than making a design tens of thousands of pixels
  // tall. Lay the page out once with every vertical scroller, and the boxes
  // holding it, grown to fit.
  const expandScrollers = () => {
    const scrollers = [root, ...root.querySelectorAll('*')].filter((el) => {
      if (el === document.documentElement || el === document.body) return false;
      const overflow = getComputedStyle(el).overflowY;
      return (overflow === 'auto' || overflow === 'scroll') && el.scrollHeight > el.clientHeight + 1
        && el.scrollHeight <= MAX_SCROLL_HEIGHT;
    });
    const grown = new Set();
    for (const scroller of scrollers) {
      for (let el = scroller; el; el = el.parentElement) {
        if (grown.has(el)) break;
        grown.add(el);
        const column = el.parentElement && /^column/.test(getComputedStyle(el.parentElement).flexDirection)
          && getComputedStyle(el.parentElement).display.includes('flex');
        const fixed = ['absolute', 'fixed'].includes(getComputedStyle(el).position);
        restyle(el, { height: 'auto', 'max-height': 'none', 'overflow-y': 'visible' });
        if (column) restyle(el, { flex: '0 0 auto' });
        if (fixed) restyle(el, { bottom: 'auto' });
        if (el === root) break;
      }
    }
  };

  let t = performance.now();
  let tree, trimmed = 0;
  try {
    trimmed = trimRepeats();
    t = lap('trim', t);
    expandScrollers();
    t = lap('expand', t);
    tree = walk(root, rect(root), null, 0);
  } finally {
    for (const [el, style] of changed) {
      // Setting the attribute first: Chrome writes an inline style changed
      // through el.style back to the attribute lazily, so removing it straight
      // away leaves style="" behind.
      el.setAttribute('style', style ?? '');
      if (style === null) el.removeAttribute('style');
    }
  }
  t = lap('walk', t);
  if (!tree || tree.contents) throw new Error('nothing visible to capture');
  const sources = [...imageSources, ...canvases.keys()].slice(0, MAX_IMAGES);
  const images = {};
  await Promise.all(sources.map(async (src) => {
    const data = await grab(src);
    if (data) images[src] = data;
  }));
  t = lap('images', t);
  const json = JSON.stringify({ root: tree, images, trimmed });
  lap('json', t);
  return { json, timing, nodes: count };
}
