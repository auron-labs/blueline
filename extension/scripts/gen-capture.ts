// Wraps the panel's capture and pick scripts so executeScript({files}) can
// run them in a tab. 20 matches toolhost.DefaultKeepRepeats.
import { copyFileSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";

export function pageCaptureScript(captureSource: string): string {
  return `(${captureSource})(document.documentElement, true, 20, false)`;
}

// The element script runs the picker with its bar, captures what was picked,
// and posts the capture to the background, which answers with the import's
// outcome for the bar to show. A new pick in the tab replaces this one's
// picker under the same token, so this script only ever touches its own.
export function elementCaptureScript(pickSource: string, captureSource: string): string {
  return `void (async () => {
  const token = "__blueline_extension_pick";
  const startedAt = Date.now();
  const runtime = (typeof browser !== "undefined" ? browser : chrome).runtime;
  // A capture slower than this has stalled; the person is told rather than
  // left waiting on a pick that never ends.
  const CAPTURE_TIMEOUT_MS = 60000;
  const send = async (message) => {
    try {
      const reply = runtime.sendMessage(message);
      return { sent: true, reply: reply && typeof reply.then === "function" ? await reply : reply };
    } catch (error) {
      return { sent: false };
    }
  };
  let pick = null;
  const mine = () => !!pick && window[token] === pick;
  const say = (text, tone) => pick && pick.say && pick.say(text, tone);
  const dispose = (ms) => pick && pick.dispose && pick.dispose(ms);
  const finish = async (message) => {
    if (pick && pick.cancel) pick.cancel();
    const superseded = !mine();
    if (!superseded) delete window[token];
    let result = await send(Object.assign({}, message, { startedAt }));
    if (!result.sent && message.status === "captured") {
      result = await send({
        type: "blueline:pick-result",
        status: "error",
        error: "That element is too large to send. Pick a smaller part of the page.",
        startedAt,
      });
    }
    if (!pick || superseded || message.status === "cancelled") {
      dispose(0);
      return;
    }
    const outcome = result.sent && result.reply && result.reply.outcome;
    if (outcome && outcome.status === "success") {
      say(outcome.message, "done");
      dispose(4000);
    } else if (outcome && outcome.status === "error") {
      say(outcome.error, "error");
      dispose(8000);
    } else {
      dispose(0);
    }
  };
  try {
    (${pickSource})(token, { toolbar: true });
    pick = window[token];
    const state = await new Promise((resolve) => {
      const poll = () => {
        if (!mine()) {
          resolve("cancelled");
          return;
        }
        if (pick.state !== "picking") {
          resolve(pick.state);
          return;
        }
        setTimeout(poll, 100);
      };
      poll();
    });
    if (state !== "picked") {
      await finish({ type: "blueline:pick-result", status: "cancelled" });
      return;
    }
    const el = pick.el;
    if (!el) throw new Error("No element was picked.");
    say("Sending to Blueline\u2026", "busy");
    let timer;
    const captured = await Promise.race([
      (${captureSource})(el, false, 20, false),
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error("Reading that element took too long. Try a smaller part of the page.")), CAPTURE_TIMEOUT_MS);
      }),
    ]).finally(() => clearTimeout(timer));
    await finish({ type: "blueline:pick-result", status: "captured", capture: captured && captured.json });
  } catch (error) {
    await finish({
      type: "blueline:pick-result",
      status: "error",
      error: error instanceof Error ? error.message : String(error),
    });
  }
})()`;
}

export function writeCaptureScripts(): void {
  const captureSource = readFileSync(new URL("../../internal/toolhost/dom_capture.js", import.meta.url), "utf8");
  const pickSource = readFileSync(new URL("../../internal/toolhost/dom_pick.js", import.meta.url), "utf8");
  mkdirSync(new URL("../public/", import.meta.url), { recursive: true });
  writeFileSync(new URL("../public/capture.js", import.meta.url), pageCaptureScript(captureSource));
  writeFileSync(new URL("../public/capture-element.js", import.meta.url), elementCaptureScript(pickSource, captureSource));
}

// The popup's typeface, from the files the editor ships, with its licence.
export function copyPopupFonts(): void {
  mkdirSync(new URL("../public/fonts/", import.meta.url), { recursive: true });
  for (const [source, name] of [
    ["internal/fonts/Inter-Regular.ttf", "Inter-Regular.ttf"],
    ["internal/fonts/Inter-Medium.ttf", "Inter-Medium.ttf"],
    ["docs/third-party/inter-LICENSE", "inter-LICENSE"],
  ]) {
    copyFileSync(new URL(`../../${source}`, import.meta.url), new URL(`../public/fonts/${name}`, import.meta.url));
  }
}

if (import.meta.main) {
  writeCaptureScripts();
  copyPopupFonts();
}
