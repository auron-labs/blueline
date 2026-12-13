# The browser tool

The `browser` tool needs the Blueline app: it drives the browser pane of the design's window, which the user watches. When `get_app_state` reports `mode: "headless"` the app is not running and the tool is not offered. Without an editor window for the design, a call fails saying the browser needs the app.

`browser {action, filePath?, target?, querySelector?, url?}`:
- `load-page {url}` loads a page (https, or http for localhost) and returns its final `url` and `title`. Load a page before using the other actions.
- `import-to-canvas` imports the page (`target:"full-page"`, the default) or one element (`target:"query"` with `querySelector`) as editable layers beside the design's content, one undo step per turn, and returns the new frame's `nodeId`. Each layer's `context` is its source tag, and values matching the attached system's tokens are bound. Long repeated lists (table rows, feed items) keep their first 20 items; pass `maxRepeats` to keep more, or `0` for all, and read `repeatedItemsLeftOut` in the response. Imported text is the page's real content: replace personal and identifying data (names, emails, phone numbers, addresses, account and host names, keys) with invented content of the same shape and length.
- `return-element` returns an element's DOM and computed styles as JSON text without importing. Query a small element, since the result is capped.
- `screenshot-to-canvas` places a screenshot of the target as an image layer (a `rectangle` with an image fill) and returns its `nodeId`. It also records the page's address as the design's `url` metadata, replacing any earlier value.
- `return-screenshot` returns the screenshot as an image without changing the design.
