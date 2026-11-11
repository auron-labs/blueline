// Measures the area to capture and moves the page under the web view so the
// app can photograph it in pieces. Operations:
//   measure(root, full): the page's viewport and the region to capture, in
//     document pixels: the visible area when root is null, else root's box.
//   scroll(root, x, y, hideFixed): scroll there, settle, report where it landed.
//     Fixed and sticky elements are hidden, except root and what holds or is
//     inside it, so they do not cover the pieces they were not part of.
//   restore(): put the page back as it was.
(async (op, root, a, b, c) => {
  const doc = document.documentElement;
  if (op === 'measure') {
    const view = { iw: innerWidth, ih: innerHeight, vw: doc.clientWidth, vh: doc.clientHeight };
    const full = a;
    let box;
    if (!root) {
      box = { x: scrollX, y: scrollY, w: view.vw, h: view.vh };
    } else if (full) {
      box = {
        x: 0, y: 0,
        w: Math.max(doc.scrollWidth, document.body ? document.body.scrollWidth : 0),
        h: Math.max(doc.scrollHeight, document.body ? document.body.scrollHeight : 0),
      };
    } else {
      const r = root.getBoundingClientRect();
      const left = Math.max(0, Math.floor(r.left + scrollX));
      const top = Math.max(0, Math.floor(r.top + scrollY));
      box = { x: left, y: top, w: Math.ceil(r.right + scrollX) - left, h: Math.ceil(r.bottom + scrollY) - top };
    }
    if (box.w < 1 || box.h < 1) throw new Error('the element has no visible area to capture');
    return JSON.stringify({ ...view, region: box });
  }
  if (op === 'scroll') {
    const s = window.__maquetteShot || (window.__maquetteShot = { x: scrollX, y: scrollY, hidden: [] });
    if (c && s.hidden.length === 0) {
      for (const el of document.querySelectorAll('body *')) {
        const p = getComputedStyle(el).position;
        if ((p === 'fixed' || p === 'sticky') && !(root && (el.contains(root) || root.contains(el)))) {
          s.hidden.push([el, el.style.visibility]);
          el.style.visibility = 'hidden';
        }
      }
    }
    scrollTo({ left: a, top: b, behavior: 'instant' });
    await new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(done, 40))));
    return JSON.stringify([scrollX, scrollY]);
  }
  const s = window.__maquetteShot;
  if (!s) return '';
  for (const [el, visibility] of s.hidden) el.style.visibility = visibility;
  scrollTo({ left: s.x, top: s.y, behavior: 'instant' });
  delete window.__maquetteShot;
  return '';
})
