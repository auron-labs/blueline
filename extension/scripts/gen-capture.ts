// Wraps the panel's capture script so executeScript({files}) evaluates it
// and returns its completion value. 20 matches toolhost.DefaultKeepRepeats.
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";

const source = readFileSync(new URL("../../internal/toolhost/dom_capture.js", import.meta.url), "utf8");
mkdirSync(new URL("../public/", import.meta.url), { recursive: true });
writeFileSync(
  new URL("../public/capture.js", import.meta.url),
  `(${source})(document.documentElement, true, 20, false)`,
);
