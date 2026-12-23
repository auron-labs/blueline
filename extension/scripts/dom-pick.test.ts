import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import vm from "node:vm";

// dom_pick.js needs layout, which no DOM library here provides, so these
// tests run it against a small stand-in for the pieces it touches.
const pickSource = readFileSync(new URL("../../internal/pagecapture/dom_pick.js", import.meta.url), "utf8");

type Rect = { left: number; top: number; width: number; height: number };

class FakeStyle {
  props = new Map<string, { value: string; priority: string }>();
  constructor(private owner: FakeElement) {}
  getPropertyValue(name: string) {
    return this.props.get(name)?.value ?? "";
  }
  getPropertyPriority(name: string) {
    return this.props.get(name)?.priority ?? "";
  }
  setProperty(name: string, value: string, priority = "") {
    this.props.set(name, { value, priority });
    this.owner.attrs.set("style", this.cssText);
  }
  removeProperty(name: string) {
    this.props.delete(name);
    if (this.owner.attrs.has("style")) this.owner.attrs.set("style", this.cssText);
  }
  get cssText() {
    return [...this.props].map(([n, p]) => `${n}: ${p.value}${p.priority ? " !" + p.priority : ""};`).join(" ");
  }
  set cssText(_: string) {}
  get length() {
    return this.props.size;
  }
}

class FakeElement {
  nodeType = 1;
  id = "";
  className = "";
  isConnected = true;
  clientLeft = 0;
  clientTop = 0;
  attrs = new Map<string, string>();
  style: FakeStyle & Record<string, unknown>;
  children: FakeElement[] = [];
  contentDocument: FakeDocument | null = null;
  readableFrame = true;
  constructor(
    public tagName: string,
    public ownerDocument: FakeDocument,
    public rect: Rect = { left: 0, top: 0, width: 0, height: 0 },
  ) {
    this.style = new FakeStyle(this) as FakeStyle & Record<string, unknown>;
  }
  matches(selector: string) {
    return selector.split(",").some((s) => s.trim() === this.tagName.toLowerCase());
  }
  getBoundingClientRect() {
    const { left, top, width, height } = this.rect;
    return { left, top, width, height, right: left + width, bottom: top + height };
  }
  hasAttribute(name: string) {
    return this.attrs.has(name);
  }
  getAttribute(name: string) {
    return this.attrs.get(name) ?? null;
  }
  setAttribute(name: string, value: string) {
    this.attrs.set(name, value);
  }
  removeAttribute(name: string) {
    this.attrs.delete(name);
  }
  parentElement: FakeElement | null = null;
  shadow: { children: FakeElement[]; appendChild(child: FakeElement): void } | null = null;
  appendChild(child: FakeElement) {
    this.children.push(child);
    child.parentElement = this;
    child.isConnected = true;
  }
  append(...children: FakeElement[]) {
    for (const child of children) this.appendChild(child);
  }
  attachShadow() {
    const shadow = { children: [] as FakeElement[], appendChild: (child: FakeElement) => void shadow.children.push(child) };
    this.shadow = shadow;
    return shadow;
  }
  remove() {
    this.isConnected = false;
  }
}

class FakeDocument {
  documentElement: FakeElement;
  frames: FakeElement[] = [];
  defaultView: { frameElement: FakeElement | null; getComputedStyle: typeof computedStyle };
  // Returns what is under a point, honouring frames that ignore the pointer.
  hit: (x: number, y: number) => FakeElement | null = () => null;
  constructor(frameElement: FakeElement | null = null) {
    this.documentElement = new FakeElement("HTML", this);
    this.defaultView = { frameElement, getComputedStyle: computedStyle };
  }
  createElement(tag: string) {
    return new FakeElement(tag.toUpperCase(), this);
  }
  querySelectorAll() {
    return this.frames;
  }
  elementFromPoint(x: number, y: number) {
    for (const f of this.frames) {
      const r = f.getBoundingClientRect();
      const inside = x >= r.left && x < r.right && y >= r.top && y < r.bottom;
      if (inside && f.style.getPropertyValue("pointer-events") !== "none") return f;
    }
    return this.hit(x, y);
  }
}

function computedStyle() {
  return { paddingLeft: "0px", paddingTop: "0px", overflowX: "visible", overflowY: "visible" };
}

function addFrame(doc: FakeDocument, rect: Rect, readable: boolean) {
  const frame = new FakeElement("IFRAME", doc, rect);
  const inner = new FakeDocument(frame);
  Object.defineProperty(frame, "contentDocument", {
    get() {
      if (!readable) throw new Error("cross-origin");
      return inner;
    },
  });
  doc.frames.push(frame);
  return { frame, inner };
}

function startPick(doc: FakeDocument, pickOptions: Record<string, unknown> = {}) {
  const listeners = new Map<string, (e: unknown) => void>();
  const options = new Map<string, unknown>();
  const window: Record<string, unknown> = {
    addEventListener: (type: string, fn: (e: unknown) => void, opts: unknown) => {
      listeners.set(type, fn);
      options.set(type, opts);
    },
    removeEventListener: (type: string) => listeners.delete(type),
  };
  const context = vm.createContext({ window, document: doc, getComputedStyle: computedStyle, setTimeout, clearTimeout });
  vm.runInContext(`(${pickSource})("pick", ${JSON.stringify(pickOptions)})`, context);
  const result = window.pick as { state: string; el: unknown; settled: Promise<string>; cancel: () => void };
  const fire = (type: string, x: number, y: number, target: FakeElement) =>
    listeners.get(type)?.({
      type,
      clientX: x,
      clientY: y,
      target,
      preventDefault() {},
      stopImmediatePropagation() {},
    });
  let cancelled = 0;
  // A touch event: its target stays where the touch began, as in a browser.
  const touch = (type: string, x: number, y: number, target: FakeElement) => {
    const point = { clientX: x, clientY: y };
    listeners.get(type)?.({
      type,
      target,
      touches: type === "touchend" ? [] : [point],
      changedTouches: [point],
      preventDefault() {
        cancelled++;
      },
      stopImmediatePropagation() {},
    });
  };
  const key = (k: string) => {
    let swallowed = false;
    listeners.get("keydown")?.({
      type: "keydown",
      key: k,
      preventDefault() {
        swallowed = true;
      },
      stopImmediatePropagation() {},
    });
    return swallowed;
  };
  return { result, fire, touch, key, listeners, options, window, cancelled: () => cancelled };
}

test("frames ignore the pointer while picking and get their own style back after", () => {
  const doc = new FakeDocument();
  const { frame } = addFrame(doc, { left: 100, top: 50, width: 400, height: 300 }, true);
  const styled = addFrame(doc, { left: 600, top: 50, width: 100, height: 100 }, true).frame;
  styled.style.setProperty("pointer-events", "auto");

  const { result } = startPick(doc);
  expect(frame.style.getPropertyValue("pointer-events")).toBe("none");
  expect(frame.style.getPropertyPriority("pointer-events")).toBe("important");

  result.cancel();
  expect(result.state).toBe("cancelled");
  expect(frame.hasAttribute("style")).toBe(false);
  expect(styled.style.getPropertyValue("pointer-events")).toBe("auto");
  expect(styled.style.getPropertyPriority("pointer-events")).toBe("");
});

test("clicking over a readable frame picks the element inside it", async () => {
  const doc = new FakeDocument();
  const body = new FakeElement("BODY", doc);
  doc.hit = () => body;
  const { inner } = addFrame(doc, { left: 100, top: 50, width: 400, height: 300 }, true);
  const card = new FakeElement("DIV", inner, { left: 20, top: 10, width: 200, height: 100 });
  let asked: number[] = [];
  inner.hit = (x, y) => {
    asked = [x, y];
    return card;
  };

  const { result, fire } = startPick(doc);
  // The frame ignores the pointer, so the page reports what is beneath it.
  fire("click", 150, 80, body);

  expect(result.state).toBe("picked");
  expect(await result.settled).toBe("picked");
  expect(result.el).toBe(card);
  expect(asked).toEqual([50, 30]);
});

test("hovering inside a readable frame outlines the inner element in page coordinates", () => {
  const doc = new FakeDocument();
  const body = new FakeElement("BODY", doc);
  doc.hit = () => body;
  const { inner } = addFrame(doc, { left: 100, top: 50, width: 400, height: 300 }, true);
  const card = new FakeElement("DIV", inner, { left: 20, top: 10, width: 200, height: 100 });
  card.className = "card";
  inner.hit = () => card;

  const { fire } = startPick(doc);
  fire("mousemove", 150, 80, body);

  const overlay = doc.documentElement.children[0];
  expect(overlay.style.left).toBe("120px");
  expect(overlay.style.top).toBe("60px");
  expect((overlay.children[0] as unknown as { textContent: string }).textContent).toBe("div.card  200 x 100");
});

test("clicking over a frame whose page can't be read picks the frame", () => {
  const doc = new FakeDocument();
  const body = new FakeElement("BODY", doc);
  doc.hit = () => body;
  const { frame } = addFrame(doc, { left: 100, top: 50, width: 400, height: 300 }, false);

  const { result, fire } = startPick(doc);
  fire("click", 150, 80, body);

  expect(result.el).toBe(frame);
});

test("clicking outside frames picks the element under the pointer", () => {
  const doc = new FakeDocument();
  const heading = new FakeElement("H1", doc);
  doc.hit = () => heading;
  addFrame(doc, { left: 100, top: 50, width: 400, height: 300 }, true);

  const { result, fire } = startPick(doc);
  fire("click", 20, 20, heading);

  expect(result.el).toBe(heading);
});

test("a touch outlines what is under it, dragging follows the touch, and lifting picks", () => {
  const doc = new FakeDocument();
  const top = new FakeElement("DIV", doc, { left: 0, top: 0, width: 300, height: 100 });
  top.id = "top";
  const bottom = new FakeElement("DIV", doc, { left: 0, top: 100, width: 300, height: 100 });
  bottom.id = "bottom";
  doc.hit = (_x, y) => (y < 100 ? top : bottom);

  const { result, touch, cancelled } = startPick(doc);
  touch("touchstart", 20, 20, top);
  const overlay = doc.documentElement.children[0];
  expect((overlay.children[0] as unknown as { textContent: string }).textContent).toBe("div#top  300 x 100");

  // The touch keeps its first target as it moves, so the picker hit-tests.
  touch("touchmove", 20, 150, top);
  expect(overlay.style.top).toBe("100px");
  expect(result.state).toBe("picking");

  touch("touchend", 20, 150, top);
  expect(result.state).toBe("picked");
  expect(result.el).toBe(bottom);
  // Cancelling the touches stops the page's handlers and the click the
  // browser would otherwise make from them.
  expect(cancelled()).toBe(3);
});

test("lifting a touch over a readable frame picks the element inside it", () => {
  const doc = new FakeDocument();
  const body = new FakeElement("BODY", doc);
  doc.hit = () => body;
  const { inner } = addFrame(doc, { left: 100, top: 50, width: 400, height: 300 }, true);
  const card = new FakeElement("DIV", inner, { left: 20, top: 10, width: 200, height: 100 });
  inner.hit = () => card;

  const { result, touch } = startPick(doc);
  touch("touchstart", 150, 80, body);
  touch("touchend", 150, 80, body);

  expect(result.el).toBe(card);
});

test("touch listeners can cancel the touch", () => {
  const { options, result } = startPick(new FakeDocument());
  // Browsers make window touchstart and touchmove listeners passive by default,
  // which would ignore preventDefault and let the page scroll and click.
  for (const type of ["touchstart", "touchmove", "touchend"]) {
    expect(options.get(type)).toMatchObject({ capture: true, passive: false });
  }
  result.cancel();
});

// A page whose list fills its bordered wrapper: the pointer only ever lands on
// an item, as on the page the wrapper could not be picked from.
function listPage() {
  const doc = new FakeDocument();
  const body = new FakeElement("BODY", doc, { left: 0, top: 0, width: 800, height: 600 });
  doc.documentElement.appendChild(body);
  const section = new FakeElement("SECTION", doc, { left: 0, top: 0, width: 800, height: 400 });
  body.appendChild(section);
  const list = new FakeElement("UL", doc, { left: 20, top: 40, width: 700, height: 200 });
  list.id = "orders";
  section.appendChild(list);
  const item = new FakeElement("LI", doc, { left: 21, top: 41, width: 698, height: 50 });
  list.appendChild(item);
  doc.hit = (_x, y) => (y >= 41 && y < 91 ? item : body);
  return { doc, body, section, list, item };
}

const overlayOf = (doc: FakeDocument) => doc.documentElement.children.find((c) => c.tagName === "DIV" && !c.shadow)!;
const barOf = (doc: FakeDocument) => doc.documentElement.children.find((c) => c.shadow)!;
const labelOf = (doc: FakeDocument) => (overlayOf(doc).children[0] as unknown as { textContent: string }).textContent;

test("Up outlines the container an item fills, and a click inside it picks the container", () => {
  const { doc, list, item } = listPage();
  const { result, fire, key } = startPick(doc);
  fire("mousemove", 100, 60, item);
  expect(labelOf(doc)).toBe("li  698 x 50");

  expect(key("ArrowUp")).toBe(true);
  expect(labelOf(doc)).toBe("ul#orders  700 x 200");

  // The pointer still rests on the item; moving within the outline keeps it.
  fire("mousemove", 110, 70, item);
  expect(labelOf(doc)).toBe("ul#orders  700 x 200");
  fire("click", 110, 70, item);
  expect(result.state).toBe("picked");
  expect(result.el).toBe(list);
});

test("Down steps back towards the pointer and Enter picks what is outlined", () => {
  const { doc, list, item } = listPage();
  const { result, fire, key } = startPick(doc);
  fire("mousemove", 100, 60, item);
  key("ArrowUp");
  key("ArrowUp");
  expect(labelOf(doc)).toBe("section  800 x 400");
  key("ArrowDown");
  expect(labelOf(doc)).toBe("ul#orders  700 x 200");

  key("Enter");
  expect(result.el).toBe(list);
});

test("Up stops at the body, and leaving a raised outline outlines what is under the pointer", () => {
  const { doc, body, item } = listPage();
  const outside = new FakeElement("P", doc, { left: 0, top: 500, width: 800, height: 20 });
  body.appendChild(outside);
  doc.hit = (_x, y) => (y >= 41 && y < 91 ? item : y >= 500 ? outside : body);
  const { result, fire, key } = startPick(doc);
  fire("mousemove", 100, 60, item);
  for (let i = 0; i < 6; i++) key("ArrowUp");
  expect(labelOf(doc)).toBe("body  800 x 600");

  key("ArrowDown");
  key("ArrowDown");
  fire("mousemove", 100, 505, outside);
  expect(labelOf(doc)).toBe("p  800 x 20");
  fire("click", 100, 505, outside);
  expect(result.el).toBe(outside);
});

test("Up from inside a readable frame reaches the frame itself", () => {
  const doc = new FakeDocument();
  const body = new FakeElement("BODY", doc);
  doc.documentElement.appendChild(body);
  doc.hit = () => body;
  const { frame, inner } = addFrame(doc, { left: 100, top: 50, width: 400, height: 300 }, true);
  body.appendChild(frame);
  const innerBody = new FakeElement("BODY", inner, { left: 0, top: 0, width: 400, height: 300 });
  inner.documentElement.appendChild(innerBody);
  const card = new FakeElement("DIV", inner, { left: 20, top: 10, width: 200, height: 100 });
  innerBody.appendChild(card);
  inner.hit = () => card;

  const { result, fire, key } = startPick(doc);
  fire("mousemove", 150, 80, body);
  key("ArrowUp");
  key("ArrowUp");
  key("Enter");
  expect(result.el).toBe(frame);
});

test("Escape cancels", () => {
  const { doc, item } = listPage();
  const { result, fire, key } = startPick(doc);
  fire("mousemove", 100, 60, item);
  expect(key("Escape")).toBe(true);
  expect(result.state).toBe("cancelled");
});

test("the bar's Cancel cancels the pick and removes the bar", () => {
  const { doc, item } = listPage();
  const { result, fire } = startPick(doc, { toolbar: true });
  const bar = barOf(doc);
  expect(bar.isConnected).toBe(true);
  const pill = bar.shadow!.children[0];
  const [text, , cancel] = pill.children as unknown as (FakeElement & { textContent: string })[];
  expect(text.textContent).toBe("Click an element to send it to Blueline");
  cancel.rect = { left: 500, top: 12, width: 60, height: 24 };

  // Moving over the bar keeps the outline; clicking its text does nothing.
  fire("mousemove", 100, 60, item);
  fire("mousemove", 300, 20, bar);
  expect(labelOf(doc)).toBe("li  698 x 50");
  fire("click", 300, 20, bar);
  expect(result.state).toBe("picking");

  fire("click", 520, 20, bar);
  expect(result.state).toBe("cancelled");
  expect(bar.isConnected).toBe(false);
});

test("after a pick the bar reports progress until it is disposed", () => {
  const { doc, item } = listPage();
  const { result, fire } = startPick(doc, { toolbar: true });
  const bar = barOf(doc);
  fire("click", 100, 60, item);
  expect(result.state).toBe("picked");
  expect(bar.isConnected).toBe(true);

  const r = result as unknown as { say: (t: string, tone: string) => void; dispose: (ms: number) => void };
  r.say("Imported 5 layers.", "done");
  const text = bar.shadow!.children[0].children[0] as unknown as { textContent: string };
  expect(text.textContent).toBe("Imported 5 layers.");
  r.dispose(0);
  expect(bar.isConnected).toBe(false);
});

test("starting a picker replaces the one already running under the token", async () => {
  const { doc, item } = listPage();
  const first = startPick(doc, { toolbar: true });
  const firstBar = barOf(doc);
  const context = vm.createContext({ window: first.window, document: doc, getComputedStyle: computedStyle, setTimeout, clearTimeout });
  vm.runInContext(`(${pickSource})("pick", { toolbar: true })`, context);

  expect(first.result.state).toBe("cancelled");
  expect(await first.result.settled).toBe("cancelled");
  expect(firstBar.isConnected).toBe(false);
  const second = first.window.pick as { state: string };
  expect(second).not.toBe(first.result);
  expect(second.state).toBe("picking");
  void item;
});

test("without keyboard focus the bar says to click it, and pressing it is left to focus the page", () => {
  const { doc, item } = listPage();
  let focused = false;
  (doc as unknown as { hasFocus: () => boolean }).hasFocus = () => focused;
  const { result, listeners, fire } = startPick(doc, { toolbar: true });
  const bar = barOf(doc);
  const keys = bar.shadow!.children[0].children[1] as unknown as { textContent: string };
  expect(keys.textContent).toBe("Click this bar to use ↑ ↓ and Esc");

  let prevented = false;
  let stopped = false;
  listeners.get("mousedown")?.({
    target: bar,
    preventDefault() {
      prevented = true;
    },
    stopImmediatePropagation() {
      stopped = true;
    },
  });
  expect(prevented).toBe(false);
  expect(stopped).toBe(true);

  focused = true;
  listeners.get("focus")?.({});
  expect(keys.textContent).toBe("↑ ↓ parent / child · Enter picks · Esc cancels");

  // A press on the page itself is still swallowed.
  listeners.get("mousedown")?.({
    target: item,
    preventDefault() {
      prevented = true;
    },
    stopImmediatePropagation() {},
  });
  expect(prevented).toBe(true);
  fire("mousemove", 100, 60, item);
  expect(result.state).toBe("picking");
});
