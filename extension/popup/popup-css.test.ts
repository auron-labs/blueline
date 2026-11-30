import { expect, test } from "bun:test";

test("the collapsed new-design form wins over its flex display rule", async () => {
  const popupCss = await Bun.file(new URL("./popup.css", import.meta.url)).text();
  const flexRule = popupCss.indexOf("#new-design { display: flex;");
  const hiddenRule = popupCss.indexOf("#new-design[hidden] { display: none; }");

  expect(flexRule).toBeGreaterThanOrEqual(0);
  expect(hiddenRule).toBeGreaterThan(flexRule);
});
