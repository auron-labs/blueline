// Describes an element of the page as JSON text for an agent: its tag,
// attributes, text, position and the computed styles that set it apart, with
// its descendants. It only reads. The tree is capped, and says when it is.
(el) => {
  const MAX_NODES = 400, MAX_DEPTH = 12, MAX_TEXT = 200, MAX_ATTR = 200;
  const STYLES = [
    'display', 'position', 'z-index', 'overflow', 'opacity',
    'flex-direction', 'flex-wrap', 'justify-content', 'align-items', 'align-self', 'flex-grow', 'flex-shrink', 'gap',
    'grid-template-columns', 'grid-template-rows',
    'width', 'height', 'margin', 'padding',
    'background-color', 'background-image', 'color',
    'border', 'border-radius', 'box-shadow',
    'font-family', 'font-size', 'font-weight', 'font-style', 'line-height', 'letter-spacing',
    'text-align', 'text-decoration-line', 'text-transform',
  ];
  // Text properties are inherited: show them where they change.
  const INHERITED = new Set(['color', 'font-family', 'font-size', 'font-weight', 'font-style', 'line-height',
    'letter-spacing', 'text-align', 'text-decoration-line', 'text-transform']);
  const DEFAULTS = new Set(['', 'none', 'normal', 'auto', '0px', 'static', 'visible', '1', '0',
    'rgba(0, 0, 0, 0)', 'nowrap', 'row', 'stretch', 'flex-start', 'start']);
  const SKIP = new Set(['SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE', 'LINK', 'META']);
  let count = 0, truncated = false;

  const styles = (node, parentStyle) => {
    const cs = getComputedStyle(node);
    const out = {};
    for (const name of STYLES) {
      const value = cs.getPropertyValue(name).trim();
      if (name === 'border' && /^0px\b/.test(value)) continue;
      if (DEFAULTS.has(value)) continue;
      if (INHERITED.has(name) && parentStyle && parentStyle.getPropertyValue(name).trim() === value) continue;
      out[name] = value;
    }
    return { out, cs };
  };

  const describe = (node, parentStyle, depth) => {
    count++;
    const r = node.getBoundingClientRect();
    const { out, cs } = styles(node, parentStyle);
    const item = {
      tag: node.tagName.toLowerCase(),
      x: Math.round((r.left + scrollX) * 100) / 100, y: Math.round((r.top + scrollY) * 100) / 100,
      width: Math.round(r.width * 100) / 100, height: Math.round(r.height * 100) / 100,
      style: out,
    };
    const attrs = {};
    for (const a of node.attributes) {
      if (a.name === 'style') continue;
      attrs[a.name] = a.value.length > MAX_ATTR ? a.value.slice(0, MAX_ATTR) + '…' : a.value;
    }
    if (Object.keys(attrs).length) item.attributes = attrs;
    const children = [];
    for (const child of node.childNodes) {
      if (child.nodeType === Node.TEXT_NODE) {
        const text = child.nodeValue.replace(/\s+/g, ' ').trim();
        if (text) children.push(text.length > MAX_TEXT ? text.slice(0, MAX_TEXT) + '…' : text);
      } else if (child.nodeType === Node.ELEMENT_NODE && !SKIP.has(child.tagName)) {
        if (count >= MAX_NODES || depth >= MAX_DEPTH) { truncated = true; continue; }
        children.push(describe(child, cs, depth + 1));
      }
    }
    if (children.length) item.children = children;
    return item;
  };

  const tree = describe(el, null, 0);
  const result = { url: location.href, element: tree };
  if (truncated) result.truncated = 'Elements beyond ' + MAX_NODES + ' nodes or depth ' + MAX_DEPTH + ' are left out; query a smaller element.';
  return JSON.stringify(result);
}
