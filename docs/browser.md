# Bring in a web page

The browser panel loads a web page inside the editor and brings it into the open design, as editable layers or as a screenshot. Use it to start a design from a page of your running app, such as `localhost:3000`, or from a public site.

The browser panel is not available when you [use Blueline in a web browser](cli.md#use-blueline-in-a-browser).

## Open a page

1. Open a design.
2. Choose the globe button in the header, or **Window → Browser** (⌘⇧B, or Ctrl+Shift+B on Windows and Linux). The panel slides in over the canvas and inspector.
3. Type an address in the **Web address** field and press Enter.

Blueline loads `https` addresses. It loads `http` only for `localhost` and hosts on your local network. Other kinds of address, such as `file:`, are refused with a message under the field.

**Back**, **Forward** and **Reload** work as in a browser. The page and its history are kept while the panel is closed.

## Choose the size

**Device** sets the size the page is laid out at:

| Device | Size |
| --- | --- |
| Fit pane | The panel's own size |
| iPhone 15 | 393×852 |
| iPad | 820×1180 |
| Desktop | 1440×900 |

**Zoom** scales the page in the panel. **Fit** shrinks a device to show it whole.

The bar under the page shows the page's host and how long it took to load, then the page's size.

## Import the page as layers

Choose **Import page**. Blueline reads the page and adds it to the open design as frames, text, shapes and images that you can edit.

To import one part of the page:

1. Choose **Pick element**. The main button reads **Import element** while you pick.
2. Click the element in the page. Esc, or **Pick element** again, stops picking.

The outline follows the innermost element under the pointer. To pick a container its children fill, such as a list with a border around its items, press ↑ to outline its parent, ↓ to step back, then click inside the outline or press Enter.

When the page has long repeated lists, such as a table with hundreds of rows, Blueline asks how many items of each list to keep:

- Choose a number in **Keep**, then **Import**, to keep that many of each list.
- **Import all** keeps every item.
- **Cancel** imports nothing.

## Add a screenshot

1. In the list beside **Screenshot**, choose **Visible area**, **Full page** or **Picked element**.
2. Choose **Screenshot**. With **Picked element**, then click the element in the page.

The screenshot is added to the design as an image layer. Blueline also records the page's address as the design's `url` [metadata](editing.md#metadata), replacing any earlier value.

## Send a page from your browser

The Blueline browser extension sends the page or element you are looking at, with your sign-ins and everything on screen, to a design as editable layers. It works in Chrome, Edge and Firefox.

### Install the extension

Build it from a source checkout (see [Development](development.md)), which needs [mise](https://mise.jdx.dev):

```sh
mise run ext:build
```

This writes an unpacked extension per browser to `extension/dist/` (`chrome`, `edge`, `firefox`), plus a zip of each. Load the folder as an unpacked extension in Chrome or Edge, or the Firefox zip as a temporary add-on.

### Pair it with Blueline

1. In Blueline, open **Settings** and choose **Copy pairing key** under **Browser extension**. Without the app, run `blueline-cli extension key` and copy what it prints.
2. In the browser, open the extension and paste the key.

The key lets the extension write to your projects, so keep it private.

### Send a page or element

1. Open the page you want.
2. Open the extension, then choose a **Project** and a **Design**. Choose **New design…** to create one.
3. Choose **Send page** for the whole page. For one part of it, choose **Pick element**, then click that element in the page.

The page or element is added to the design as one change, so a single undo removes it. The extension reports how many layers it added, and any images or list items it left out. It remembers your last project and design.

**Pick element** closes the popup and shows a bar at the bottom of the page while you pick:

- Click an element to send it. The outline follows the innermost element under the pointer.
- Press ↑ to outline the parent of what is outlined, such as the bordered list around the item under the pointer, and ↓ to step back. Click inside the outline, or press Enter, to send it.
- Press Esc, or choose **Cancel** in the bar, to stop. **Cancel** works even when the keyboard is in the address bar. The bar then says **Click this bar to use ↑ ↓ and Esc**: clicking it gives the page the keyboard without picking anything.

The bar then shows **Sending to Blueline…** and the result, such as how many layers were added. An image that takes more than a few seconds to download is left for Blueline to fetch, so a slow page can't hold the send up.

With touch input, such as touch simulation in Firefox's responsive design mode, touch the element instead: dragging moves the outline, and lifting picks what is under it. Reopening the popup shows whether a pick is in progress, finished, was cancelled or failed. Choosing **Pick element** again starts over. Choosing **New design…** with **Pick element** creates the design only after an element is captured, so cancelling leaves nothing behind.

### Keyboard shortcuts

**Alt+Shift+S** sends the page and **Alt+Shift+E** starts picking an element, both to the project and design you last used in the popup. The toolbar icon shows a green ✓ when a page was sent, or a red ! with the reason on hover when it could not be, such as when no design has been chosen in the popup yet. Change the keys in `chrome://extensions/shortcuts` (Edge: `edge://extensions/shortcuts`) or, in Firefox, **Manage Extension Shortcuts** in the add-ons page.

It works with the app closed: the [background process](cli.md#use-with-other-mcp-clients) writes the design file instead. When the app is open, the design shows the page at once. Closing the extension's popup does not stop a send or pick.

### Revoke the key

Choose **New key** in **Settings → Browser extension**, or run `blueline-cli extension key --new`. The old key stops working. Copy the new one into the extension again.

### Limits

- Images behind a sign-in may be missing, because Blueline fetches them without your browser's cookies.
- Long repeated lists keep their first 20 items.
- The extension talks to Blueline on port 7421 of your computer. If another program uses it, Settings says so and the extension cannot connect.
- Pages the browser protects, such as its settings pages and extension stores, can't be sent.
- Picking reaches inside frames from the page's own site, such as a Storybook preview. A frame from another site is picked whole and comes in as an empty frame, and some shadow-DOM content picks its host element.

## Capture another app's window

On macOS, **Edit → Capture Window…** (⌘⇧I) adds a screenshot of a window you choose as an image layer.

Blueline needs Screen Recording access for this. Allow it in **System Settings → Privacy & Security → Screen Recording**, then quit and reopen Blueline.

## Close the panel

Press Esc, or choose the globe button again. Esc first cancels a pick in progress.

## Let an agent do it

Agents can load a page and import it with the `browser` tool, for example "open localhost:3000/settings and import the form as layers". The app must be running. See the [tool reference](agent.md#tools).
