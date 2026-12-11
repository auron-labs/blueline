# Desktop app screens

For native apps on macOS, Windows and Linux. The test: does it look like an app of that system, or like a web page in a window? A number below gives way to the attached system's token, text style or component for the same thing.

## The window

- Draw each frame as a window of one system; never blend two.
  - **macOS:** close, minimise and zoom buttons at the top left. The app's menus are in the system menu bar at the top of the screen, so there is no menu bar inside the window.
  - **Windows:** minimise, maximise and close at the top right. A menu bar, when the app has one, sits inside the window.
  - **Linux (GNOME):** the title bar and toolbar are one header bar with the window buttons at its end, and a menu button takes the place of a menu bar.
- For an app on several systems, design the one the request or the project names, and show another as its own frame where the chrome differs.
- Windows resize. Design the default size and decide what gives as the window narrows: which pane collapses first, and what the smallest useful size is. Phone-style breakpoints do not apply.

## Structure

- Panes, not pages: a sidebar for navigation, the content, and where it helps an inspector or detail pane. A selection in one pane drives the next, and content changes in place.
- A toolbar along the top holds the frequent commands of the current view.
- Tabs are for peer documents or views. No bottom tab bar, and no hamburger hiding navigation in a wide window.
- Settings get their own window or page, grouped by a sidebar or tabs.

## Pointer and keyboard

- The pointer is precise, so controls and rows are compact beside touch sizes, and density is expected in tools used all day. Do not size for thumbs.
- A static screen can still show how it responds: a selected row, a hovered row, the keyboard focus ring.
- Show shortcuts beside menu items and in tooltips, with ⌘ on macOS and Ctrl elsewhere.
- Context menus exist, so an action offered there and in the menus does not also need a button on every row.

## Type

- Text is smaller than on the web. macOS: 13 pt by default and never below 10 pt, with titles at 15, 17, 22 and 26. Windows: 14 for body and 12 for captions, with 20 and 28 for subtitle and title.
- The system faces are San Francisco on macOS and Segoe UI Variable on Windows.
- Windows emphasises with semibold rather than bold, and writes all its text, titles included, in sentence case.

## Dialogs

- Order the buttons as the system does. macOS: the default action at the trailing end, with Cancel before it. Windows: the action first, with Cancel last.
- On macOS a dialog about one window is a sheet attached to that window.

## What gives a web page away

- A toast in a corner. Desktop apps report in place, in a status area, or through the system's notifications.
- A dialog floating over a blurred or dimmed page. Use the system's alert or a sheet, and give settings their own window.
- A skeleton screen. A short wait shows nothing, a longer one a spinner, a long one a progress bar with what is happening.
- A hover tint on a push button. Rows, sidebar items and toolbar icon buttons show hover; plain buttons show pressed.
- An empty state with an illustration and a paragraph. An icon and a line are enough.
- A tour on first run.
- A hand-drawn window shadow or an odd window radius: the system draws the window. On macOS the window corner is about 10, scrollbars are overlays and are not drawn at rest, and a menu bar icon is one colour.
- A brand colour hard-coded where the system accent belongs, or a web font in the window's own chrome.
- Underlined links in navigation. Underlines are for links inside content.

## Appearance

When the work covers both appearances, inspect each render. Sidebars and title bars may use the system's window material rather than a flat fill. Selection and the default button follow the accent colour the user chose in the system, unless the app sets its own.
