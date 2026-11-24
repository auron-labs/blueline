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

## Import the page as layers

Choose **Import page**. Blueline reads the page and adds it to the open design as frames, text, shapes and images that you can edit.

To import one part of the page:

1. Choose **Pick element**.
2. Click the element in the page. Esc cancels.

When the page has long repeated lists, such as a table with hundreds of rows, Blueline asks how many items of each list to keep:

- Choose a number in **Keep**, then **Import**, to keep that many of each list.
- **Import all** keeps every item.
- **Cancel** imports nothing.

## Add a screenshot

1. In **Screenshot of**, choose **Visible area**, **Full page** or **Picked element**.
2. Choose **Screenshot**. With **Picked element**, then click the element in the page.

The screenshot is added to the design as an image layer. Blueline also records the page's address as the design's `url` [metadata](editing.md#metadata), replacing any earlier value.

## Capture another app's window

On macOS, **Edit → Capture Window…** (⌘⇧I) adds a screenshot of a window you choose as an image layer.

Blueline needs Screen Recording access for this. Allow it in **System Settings → Privacy & Security → Screen Recording**, then quit and reopen Blueline.

## Close the panel

Press Esc, or choose the globe button again. Esc first cancels a pick in progress.

## Let an agent do it

Agents can load a page and import it with the `browser` tool, for example "open localhost:3000/settings and import the form as layers". The app must be running. See the [tool reference](agent.md#tools).
