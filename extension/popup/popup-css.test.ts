import { expect, test } from "bun:test";

const popupCss = await Bun.file(new URL("./popup.css", import.meta.url)).text();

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
