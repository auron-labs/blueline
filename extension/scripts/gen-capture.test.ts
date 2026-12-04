import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import vm from "node:vm";
import { elementCaptureScript, pageCaptureScript } from "./gen-capture";

const captureSource = readFileSync(new URL("../../internal/toolhost/dom_capture.js", import.meta.url), "utf8");
const pickSource = readFileSync(new URL("../../internal/toolhost/dom_pick.js", import.meta.url), "utf8");

test("the page capture script parses and keeps the whole-page invocation", () => {
  const script = pageCaptureScript(captureSource);

  new vm.Script(script);
  expect(script.startsWith("(")).toBe(true);
  expect(script.endsWith(")(document.documentElement, true, 20, false)")).toBe(true);
});

test("the element capture script parses and captures the picked root", () => {
  const script = elementCaptureScript(pickSource, captureSource);

  new vm.Script(script);
  expect(script.startsWith("void (async () => {")).toBe(true);
  expect(script).toContain(")(token, { toolbar: true });");
  expect(script).toContain(")(el, false, 20, false),");
  expect(script).toContain('status: "captured"');
  expect(script).toContain('status: "cancelled"');
  expect(script).toContain('status: "error"');
});

async function runElementScript(pick: string, capture: string): Promise<unknown[]> {
  const messages: Record<string, unknown>[] = [];
  const context = vm.createContext({
    browser: { runtime: { sendMessage: async (message: Record<string, unknown>) => void messages.push(message) } },
    // The picker poll runs at once; the capture's stall timer never fires.
    setTimeout: (fn: () => void, ms: number) => (ms > 1000 ? 0 : fn()),
    clearTimeout: () => {},
    window: {},
  });
  vm.runInContext(elementCaptureScript(pick, capture), context);
  await new Promise((resolve) => setImmediate(resolve));
  await new Promise((resolve) => setImmediate(resolve));
  for (const message of messages) {
    expect(typeof message.startedAt).toBe("number");
    delete message.startedAt;
  }
  return messages;
}

test("the element wrapper reports the captured JSON", async () => {
  const pick = `(token) => {
    window[token] = { state: "picked", el: { id: "picked" }, cancel: () => {} };
    return true;
  }`;
  const capture = "async (el) => ({ json: \"capture-json\", el })";

  expect(await runElementScript(pick, capture)).toEqual([
    { type: "blueline:pick-result", status: "captured", capture: "capture-json" },
  ]);
});

test("the element wrapper reports cancellation", async () => {
  const pick = `(token) => {
    window[token] = { state: "cancelled", el: null, cancel: () => {} };
    return true;
  }`;
  const capture = "async () => ({ json: \"capture-json\" })";

  expect(await runElementScript(pick, capture)).toEqual([{ type: "blueline:pick-result", status: "cancelled" }]);
});

test("the element wrapper reports capture errors", async () => {
  const pick = `(token) => {
    window[token] = { state: "picked", el: { id: "picked" }, cancel: () => {} };
    return true;
  }`;
  const capture = "async () => { throw new Error(\"capture failed\") }";

  expect(await runElementScript(pick, capture)).toEqual([
    { type: "blueline:pick-result", status: "error", error: "capture failed" },
  ]);
});

test("the element wrapper shows the import's outcome in the page's bar", async () => {
  const said: unknown[] = [];
  const pick = `(token) => {
    window[token] = {
      state: "picked", el: {}, cancel: () => {},
      say: (text, tone) => globalThis.said.push([text, tone]),
      dispose: (ms) => globalThis.said.push(["dispose", ms]),
    };
    return true;
  }`;
  const context = vm.createContext({
    said,
    browser: {
      runtime: {
        sendMessage: async () => ({ ok: true, outcome: { status: "success", message: "Imported 5 layers.", finishedAt: 1 } }),
      },
    },
    setTimeout: (fn: () => void, ms: number) => (ms > 1000 ? 0 : fn()),
    clearTimeout: () => {},
    window: {},
  });
  vm.runInContext(elementCaptureScript(pick, 'async () => ({ json: "{}" })'), context);
  for (let i = 0; i < 5; i++) await new Promise((resolve) => setImmediate(resolve));

  expect(said).toEqual([
    ["Sending to Blueline\u2026", "busy"],
    ["Imported 5 layers.", "done"],
    ["dispose", 4000],
  ]);
});

test("the element wrapper leaves a newer pick under the token alone", async () => {
  const messages: Record<string, unknown>[] = [];
  const window: Record<string, unknown> = {};
  // The page script replaces this pick with a newer one while it is picking.
  const pick = `(token) => {
    window[token] = { state: "picking", el: null, cancel: () => {} };
    setTimeout(() => { window[token] = { state: "picking", newer: true }; }, 0);
    return true;
  }`;
  const queue: (() => void)[] = [];
  const context = vm.createContext({
    browser: { runtime: { sendMessage: async (m: Record<string, unknown>) => void messages.push(m) } },
    setTimeout: (fn: () => void) => void queue.push(fn),
    clearTimeout: () => {},
    window,
  });
  vm.runInContext(elementCaptureScript(pick, 'async () => ({ json: "{}" })'), context);
  for (let i = 0; i < 5 && queue.length; i++) queue.shift()!();
  for (let i = 0; i < 5; i++) await new Promise((resolve) => setImmediate(resolve));

  expect(messages.map((m) => m.status)).toEqual(["cancelled"]);
  expect((window.__blueline_extension_pick as { newer?: boolean }).newer).toBe(true);
});
