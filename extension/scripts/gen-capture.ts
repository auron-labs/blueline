// Wraps internal/pagecapture's capture and pick scripts, which the app's browser
// pane runs, so executeScript({files}) can run them in a tab.
import { copyFileSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import capture from "../../internal/pagecapture/contract.json";
import { PICK_RESULT_TYPE, PICK_TOKEN } from "../lib/pick";

const captureArgs = (root: string, isPage: boolean) =>
  `${root}, ${isPage}, ${capture.keepRepeats}, false, ${capture.maxImageBytes}`;

export function pageCaptureScript(captureSource: string): string {
  return `(${captureSource})(${captureArgs("document.documentElement", true)})`;
}

// The element script runs the picker with its bar, captures what was picked,
// and posts the capture to the background, which answers with the import's
// outcome for the bar to show. A new pick in the tab replaces this one's
// picker under the same token, which settles this one as cancelled, so this
// script only ever touches its own.
export function elementCaptureScript(pickSource: string, captureSource: string): string {
  return `void (async () => {
  const token = ${JSON.stringify(PICK_TOKEN)};
  const resultType = ${JSON.stringify(PICK_RESULT_TYPE)};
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
    let result = await send(Object.assign({ type: resultType }, message, { startedAt }));
    if (!result.sent && message.status === "captured") {
      result = await send({
        type: resultType,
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
    const state = await pick.settled;
    if (state !== "picked" || !mine()) {
      await finish({ status: "cancelled" });
      return;
    }
    const el = pick.el;
    if (!el) throw new Error("No element was picked.");
    say("Sending to Blueline\u2026", "busy");
    let timer;
    const captured = await Promise.race([
      (${captureSource})(${captureArgs("el", false)}),
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error("Reading that element took too long. Try a smaller part of the page.")), CAPTURE_TIMEOUT_MS);
      }),
    ]).finally(() => clearTimeout(timer));
    await finish({ status: "captured", capture: captured && captured.json });
  } catch (error) {
    await finish({
      status: "error",
      error: error instanceof Error ? error.message : String(error),
    });
  }
})()`;
}

export function writeCaptureScripts(): void {
  const captureSource = readFileSync(new URL("../../internal/pagecapture/dom_capture.js", import.meta.url), "utf8");
  const pickSource = readFileSync(new URL("../../internal/pagecapture/dom_pick.js", import.meta.url), "utf8");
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
