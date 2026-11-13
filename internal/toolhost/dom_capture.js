// Reads layout, computed style, text, images and inline SVG from a page into
// a JSON payload (see domCapture in dom_import.go). It takes the element to
// capture; the page root is the document element. It only reads: nothing
// here calls into the app, and the payload is validated as data on receipt.
async (root, isPage) => {
  const MAX_NODES = 1500, MAX_DEPTH = 40, MAX_IMAGES = 60, MAX_BYTES = 8e6;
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

  const textItem = (node, cs, parentBox) => {
    const preserved = /^(pre|break-spaces)/.test(cs.whiteSpace);
    let text = preserved ? node.nodeValue : node.nodeValue.replace(/\s+/g, ' ').trim();
    if (!text.trim()) return null;
    if (cs.textTransform === 'uppercase') text = text.toUpperCase();
    else if (cs.textTransform === 'lowercase') text = text.toLowerCase();
    else if (cs.textTransform === 'capitalize') text = text.replace(/\b\p{L}/gu, (c) => c.toUpperCase());
    const range = document.createRange();
    range.selectNodeContents(node);
    const rects = Array.from(range.getClientRects()).filter((q) => q.width > 0 && q.height > 0);
    if (!rects.length) return null;
    const b = range.getBoundingClientRect();
    const lines = new Set(rects.map((q) => Math.round(q.top))).size;
    const size = px(cs.fontSize);
    return {
      tag: '#text', name: 'text', text,
      x: b.left + scrollX - parentBox.x, y: b.top + scrollY - parentBox.y, w: b.width, h: b.height,
      lines,
      font: {
        family: cs.fontFamily, size, weight: cs.fontWeight, style: cs.fontStyle,
        lineHeight: cs.lineHeight === 'normal' ? 0 : px(cs.lineHeight),
        letterSpacing: cs.letterSpacing === 'normal' ? 0 : px(cs.letterSpacing),
        color: cs.color, align: cs.textAlign, decoration: cs.textDecorationLine,
      },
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
    } else {
      out.flex = flexLayout(cs);
      out.children = childrenOf(el, box, out.flex, depth + 1);
    }
    return out;
  };

  const childrenOf = (el, box, flex, depth) => {
    const list = [];
    for (const node of el.childNodes) {
      if (count >= MAX_NODES) break;
      let item = null;
      if (node.nodeType === Node.ELEMENT_NODE) {
        item = walk(node, box, flex, depth);
        if (item && item.contents) { list.push(...item.contents); continue; }
      } else if (node.nodeType === Node.TEXT_NODE) {
        item = textItem(node, getComputedStyle(el), box);
        if (item) count++;
      }
      if (item) list.push(item);
    }
    return list;
  };

  const toDataURL = (blob) => new Promise((resolve) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result);
    reader.onerror = () => resolve(null);
    reader.readAsDataURL(blob);
  });
  const grab = async (src) => {
    try {
      if (src.startsWith('canvas:')) return canvases.get(src).toDataURL('image/png');
      if (src.startsWith('data:')) return src.length < MAX_BYTES ? src : null;
      const resp = await fetch(src);
      if (!resp.ok) return null;
      let blob = await resp.blob();
      if (blob.size > MAX_BYTES) return null;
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

  const tree = walk(root, rect(root), null, 0);
  if (!tree || tree.contents) throw new Error('nothing visible to capture');
  const sources = [...imageSources, ...canvases.keys()].slice(0, MAX_IMAGES);
  const images = {};
  await Promise.all(sources.map(async (src) => {
    const data = await grab(src);
    if (data) images[src] = data;
  }));
  return JSON.stringify({ root: tree, images });
}
