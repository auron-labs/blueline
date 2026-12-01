import { expect, test } from "bun:test";

const popupCss = await Bun.file(new URL("./popup.css", import.meta.url)).text();
const popupHtml = await Bun.file(new URL("./index.html", import.meta.url)).text();

function escapeRegExp(text: string) {
  return text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function rule(selector: string) {
  const match = popupCss.match(new RegExp(`(?:^|\\n)${escapeRegExp(selector)}\\s*\\{\\s*([^}]*)\\}`));
  expect(match, `missing rule for ${selector}`).not.toBeNull();
  return match![1];
}

test("the collapsed new-design form wins over its flex display rule", () => {
  const flexRule = popupCss.indexOf("#new-design {");
  const hiddenRule = popupCss.indexOf("#new-design[hidden] {");

  expect(flexRule).toBeGreaterThanOrEqual(0);
  expect(hiddenRule).toBeGreaterThan(flexRule);
  expect(rule("#new-design")).toContain("display: flex");
  expect(rule("#new-design[hidden]")).toContain("display: none");
});

test("declares the design-system colours in light and dark color schemes", () => {
  expect(rule(":root")).toContain("color-scheme: light dark");
  for (const token of [
    "--color-accent-default: #2F5FE8",
    "--color-accent-hover: #2450CC",
    "--color-accent-on-accent: #FFFFFF",
    "--color-border-default: #CBD1DB",
    "--color-border-strong: #B4BAC6",
    "--color-status-danger: #D93636",
    "--color-surface-page: #F6F7F9",
    "--color-surface-panel: #FFFFFF",
    "--color-surface-raised: #E8EBF1",
    "--color-text-primary: #12151B",
    "--color-text-secondary: #566070",
  ]) {
    expect(rule(":root")).toContain(token);
  }

  const dark = popupCss.match(/@media \(prefers-color-scheme: dark\)\s*\{\s*:root\s*\{\s*([^}]*)\}/);
  expect(dark, "missing dark color-scheme token block").not.toBeNull();
  for (const token of [
    "--color-accent-default: #4C7DFF",
    "--color-accent-hover: #6B93FF",
    "--color-accent-on-accent: #0E0E10",
    "--color-border-default: #26262A",
    "--color-border-strong: #34343A",
    "--color-status-danger: #FF6B6B",
    "--color-surface-page: #0E0E10",
    "--color-surface-panel: #141416",
    "--color-surface-raised: #1E1E21",
    "--color-text-primary: #EDEDEF",
    "--color-text-secondary: #A1A1A9",
  ]) {
    expect(dark![1]).toContain(token);
  }
});

test("uses the popup dimensions and vertical rhythm from the design", () => {
  expect(rule("*, *::before, *::after")).toContain("box-sizing: border-box");
  expect(rule("body")).toContain("width: 312px");
  expect(rule("body")).toContain("padding: var(--space-md)");
  expect(rule("body")).toContain("font-family: Inter, system-ui, sans-serif");
  expect(rule("form")).toContain("gap: var(--space-sm)");
  expect(rule("label")).toContain("font-size: var(--type-body-size)");
  expect(rule("label")).toContain("font-weight: var(--type-body-medium-weight)");
  expect(rule(".hint")).toContain("font-size: var(--type-caption-size)");
  expect(rule(".hint")).toContain("font-weight: var(--type-caption-weight)");
  expect(rule(".hint")).toContain("color: var(--color-text-secondary)");
});

test("styles text inputs as raised 32px controls", () => {
  expect(rule("input")).toContain("height: 32px");
  expect(rule("input")).toContain("border-radius: var(--radius-sm)");
  expect(rule("input")).toContain("padding: 0 var(--space-12)");
  expect(rule("input")).toContain("background: var(--color-surface-raised)");
  expect(rule("input")).toContain("color: var(--color-text-primary)");
  expect(rule("input")).toContain("font-size: var(--type-body-size)");
});

test("styles selects as bordered 30px controls with a wrapper chevron", () => {
  expect(rule(".select-wrap")).toContain("position: relative");
  expect(rule(".select-wrap select")).toContain("appearance: none");
  expect(rule(".select-wrap select")).toContain("height: 30px");
  expect(rule(".select-wrap select")).toContain("border: 1px solid var(--color-border-default)");
  expect(rule(".select-wrap select")).toContain("border-radius: var(--radius-sm)");
  expect(rule(".select-wrap select")).toContain("var(--space-sm)");
  expect(rule(".select-wrap select")).toContain("background: var(--color-surface-page)");
  expect(rule(".select-wrap::after")).toContain("width: 14px");
  expect(rule(".select-wrap::after")).toContain("height: 14px");
  expect(rule(".select-wrap::after")).toContain("right: var(--space-sm)");
  expect(rule(".select-wrap::after")).toContain("mask-image:");
  expect(rule(".select-wrap::after")).toContain("pointer-events: none");

  expect(popupHtml).toContain('<div class="select-wrap"><select id="project" required></select></div>');
  expect(popupHtml).toContain('<div class="select-wrap"><select id="design" required></select></div>');
});

test("styles the primary action as a full-width 28px accent button with states", () => {
  expect(rule('button[type="submit"]')).toContain("width: 100%");
  expect(rule('button[type="submit"]')).toContain("height: 28px");
  expect(rule('button[type="submit"]')).toContain("background: var(--color-accent-default)");
  expect(rule('button[type="submit"]')).toContain("color: var(--color-accent-on-accent)");
  expect(rule('button[type="submit"]')).toContain("font-size: var(--type-caption-size)");
  expect(rule('button[type="submit"]')).toContain("font-weight: var(--type-caption-weight)");
  expect(rule('button[type="submit"]:hover:not(:disabled)')).toContain("background: var(--color-accent-hover)");
  expect(rule('button[type="submit"]:disabled')).toContain("cursor: default");
  expect(rule('button[type="submit"]:disabled')).toContain("opacity:");
  expect(popupCss).toContain("button:focus-visible");
  expect(popupCss).toContain("outline: 2px solid var(--color-accent-default)");
});

test("places the page and element actions side by side and styles the element action as secondary", () => {
  expect(rule(".actions")).toContain("display: flex");
  expect(rule(".actions")).toContain("gap: var(--space-sm)");
  expect(rule(".actions button")).toContain("flex: 1");
  expect(rule("#pick-element")).toContain("height: 28px");
  expect(rule("#pick-element")).toContain("border: 1px solid var(--color-border-strong)");
  expect(rule("#pick-element")).toContain("border-radius: var(--radius-sm)");
  expect(rule("#pick-element")).toContain("background: transparent");
  expect(rule("#pick-element")).toContain("color: var(--color-text-primary)");
  expect(rule("#pick-element")).toContain("font-size: var(--type-body-size)");
  expect(rule("#pick-element")).toContain("font-weight: var(--type-body-medium-weight)");
  expect(rule("#pick-element:disabled")).toContain("cursor: default");
  expect(popupHtml).toContain('<button type="button" id="pick-element">Pick element</button>');
});

test("styles the secondary action as a caption link", () => {
  expect(rule("button.link")).toContain("background: none");
  expect(rule("button.link")).toContain("color: var(--color-text-secondary)");
  expect(rule("button.link")).toContain("font-size: var(--type-caption-size)");
  expect(rule("button.link")).toContain("font-weight: var(--type-caption-weight)");
  expect(rule("button.link")).toContain("text-decoration: underline");
});

test("hides an empty status and uses body or danger text when shown", () => {
  expect(rule("#status")).toContain("margin: var(--space-sm) 0 0");
  expect(rule("#status")).toContain("color: var(--color-text-primary)");
  expect(rule("#status")).toContain("font-size: var(--type-body-size)");
  expect(rule("#status")).not.toContain("min-height");
  expect(rule("#status:empty")).toContain("display: none");
  expect(rule("#status.error")).toContain("color: var(--color-status-danger)");
});
