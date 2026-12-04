// Wraps the panel's capture and pick scripts so executeScript({files}) can
// run them in a tab. 20 matches toolhost.DefaultKeepRepeats.
import { copyFileSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";

export function pageCaptureScript(captureSource: string): string {
  return `(${captureSource})(document.documentElement, true, 20, false)`;
}

export function elementCaptureScript(pickSource: string, captureSource: string): string {
  return `void (async () => {
  const token = "__blueline_extension_pick";
  const startedAt = Date.now();
  const runtime = (typeof browser !== "undefined" ? browser : chrome).runtime;
  const send = async (message) => {
    try {
      const sent = runtime.sendMessage(message);
      if (sent && typeof sent.then === "function") await sent;
      return true;
    } catch (error) {
      return false;
    }
  };
  const finish = async (message) => {
    const pick = window[token];
    if (pick && pick.cancel) pick.cancel();
    delete window[token];
    if (await send(Object.assign({}, message, { startedAt }))) return;
    if (message.status === "captured") {
      await send({
        type: "blueline:pick-result",
        status: "error",
        error: "That element is too large to send. Pick a smaller part of the page.",
        startedAt,
      });
    }
  };
  try {
    (${pickSource})(token);
    const state = await new Promise((resolve) => {
      const poll = () => {
        const pick = window[token];
        if (!pick) {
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
    const el = window[token] && window[token].el;
    if (!el) throw new Error("No element was picked.");
    const captured = await (${captureSource})(el, false, 20, false);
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
