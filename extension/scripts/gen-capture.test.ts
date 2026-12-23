import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import vm from "node:vm";
import capture from "../../internal/pagecapture/contract.json";
import { elementCaptureScript, pageCaptureScript } from "./gen-capture";

const captureSource = readFileSync(new URL("../../internal/pagecapture/dom_capture.js", import.meta.url), "utf8");
const pickSource = readFileSync(new URL("../../internal/pagecapture/dom_pick.js", import.meta.url), "utf8");

test("both wrappers parse with the real page scripts", () => {
  new vm.Script(pageCaptureScript(captureSource));
  new vm.Script(elementCaptureScript(pickSource, captureSource));
});

test("the page wrapper captures the whole page with the shared limits", () => {
  const context = vm.createContext({ document: { documentElement: "root" } });
  const args = vm.runInContext(pageCaptureScript("(...args) => args"), context);
  expect(args).toEqual(["root", true, capture.keepRepeats, false, capture.maxImageBytes]);
});

async function runElementScript(pick: string, capture: string): Promise<unknown[]> {
  const messages: Record<string, unknown>[] = [];
  const context = vm.createContext({
    browser: { runtime: { sendMessage: async (message: Record<string, unknown>) => void messages.push(message) } },
    // The capture's stall timer never fires.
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
    window[token] = { state: "picked", el: { id: "picked" }, settled: Promise.resolve("picked"), cancel: () => {} };
  }`;
  const capture = "async (el) => ({ json: \"capture-json\", el })";

  expect(await runElementScript(pick, capture)).toEqual([
    { type: "blueline:pick-result", status: "captured", capture: "capture-json" },
  ]);
});

test("the element wrapper reports cancellation", async () => {
  const pick = `(token) => {
    window[token] = { state: "cancelled", el: null, settled: Promise.resolve("cancelled"), cancel: () => {} };
  }`;
  const capture = "async () => ({ json: \"capture-json\" })";

  expect(await runElementScript(pick, capture)).toEqual([{ type: "blueline:pick-result", status: "cancelled" }]);
});

test("the element wrapper reports capture errors", async () => {
  const pick = `(token) => {
    window[token] = { state: "picked", el: { id: "picked" }, settled: Promise.resolve("picked"), cancel: () => {} };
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
      state: "picked", el: {}, settled: Promise.resolve("picked"), cancel: () => {},
      say: (text, tone) => globalThis.said.push([text, tone]),
      dispose: (ms) => globalThis.said.push(["dispose", ms]),
    };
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
  // The page script replaces this pick with a newer one while it is picking,
  // which settles this one as cancelled.
  const pick = `(token) => {
    let settle;
    window[token] = { state: "picking", el: null, settled: new Promise((done) => (settle = done)), cancel: () => {} };
    setTimeout(() => { window[token] = { state: "picking", newer: true }; settle("cancelled"); }, 0);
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
