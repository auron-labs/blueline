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
  expect(script).toContain(")(token);");
  expect(script).toContain(")(el, false, 20, false);");
  expect(script).toContain('status: "captured"');
  expect(script).toContain('status: "cancelled"');
  expect(script).toContain('status: "error"');
});

async function runElementScript(pick: string, capture: string): Promise<unknown[]> {
  const messages: Record<string, unknown>[] = [];
  const context = vm.createContext({
    browser: { runtime: { sendMessage: async (message: Record<string, unknown>) => void messages.push(message) } },
    setTimeout: (fn: () => void) => fn(),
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
