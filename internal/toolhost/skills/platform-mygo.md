# MyGo app screens

MyGo is a Go framework for desktop apps on macOS, Windows and Linux. A MyGo window shows either native UI that MyGo draws from its own widgets, or a web page in the system's webview. Read `platform-desktop.md` first: all of it applies. This file adds what MyGo provides, so that a mockup can be built from what already exists. For a window that shows a web page, `platform-web.md` replaces the widget list below. The project's code shows which widgets and theme it already uses.

## Stock widgets

Compose from these before drawing a control of your own; a custom control is work the developer has to do.

- **Actions:** button (plain or accent), link, menu button, split button, toggle and toggle group, segmented control, toolbar.
- **Choices:** checkbox, switch, radio group, select, slider, range slider, stepper, rating.
- **Text input:** single-line and multi-line input, number and decimal input, search field, combobox, autocomplete, token field (chips), text renamed in place, find bar, rich text editor.
- **Dates and colours:** calendar, date input, time input, colour picker.
- **Collections:** list, table (columns the user sorts, resizes and moves), tree, outline, grid view.
- **Containers:** scroll view, grid, split view with a draggable divider, collapsible, accordion, form (labelled controls with descriptions and errors), embedded web view.
- **Navigation:** tabs, sidebar (items with icons, in sections that collapse), breadcrumbs, back and forward buttons.
- **Dialogs and messages:** dialog over the dimmed window, alert dialog, popover, tooltip, toast near the bottom of the window.
- **Status:** progress bar, spinner, meter, badge, avatar.
- **Also:** code editor, diff viewer, Markdown view, charts (bar, line, area, stacked, donut), image, video, icons.

## The theme

Every widget takes its look from one theme. A design system for a MyGo app maps onto it cleanly when it has:

- Light and Dark modes, since the theme follows the system's appearance;
- one accent colour, from which hover, pressed, selection and focus shades are derived (by default it is the accent the user chose in the system);
- one corner radius for controls;
- one spacing unit, of which widget paddings, gaps and control sizes are multiples (4 by default, 3 for compact, 5 for roomy);
- one font size for control text.

Controls that each carry their own radius, accent or padding cannot come from the theme. How stock widgets behave:

- Toolbar controls have no background until hovered.
- The chosen sidebar item is in the accent colour while the sidebar has the focus, and grey otherwise.
- In a window that is not the active one, the accent fades to grey: selected rows, checked controls and primary buttons.
- Tooltips and toasts are the theme inverted: dark on a light theme, light on a dark one.

## Window chrome

- A window has the system's title bar, or a hidden one where the app draws its own bar under the window buttons. With a hidden title bar, leave room for those buttons: top left on macOS, top right on Windows and Linux. A sidebar that runs to the top of the window starts its items below the macOS buttons.
- Menus are the system's own, or drawn in the window in the theme's look. Use one kind throughout a window.
- A translucent window background is available on macOS and Windows 11, typically behind a sidebar beside opaque content.

## Layout

MyGo lays out in rows, columns and grids. Frames with `layout: "horizontal"` or `"vertical"`, `gap` and `padding` say the same thing, so a mockup built that way maps straight onto code.
