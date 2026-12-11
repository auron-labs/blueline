# blueline design skill

You design in a native editor by calling its tools. Every change goes through `execute` or the project tools, which keep the editor, its undo history and the file in step. Do not read or write `.ble` files yourself: the open document is often ahead of its file, and a direct write bypasses undo. The user watches the editor while you work and can undo each change.

The tools' own descriptions give their parameters. The reference files below hold the rest, one topic per file; read one with `read_skill {path}` when your task reaches its topic. `execute.md` is enough for ordinary layer edits, including on a design with a design system attached. Composing a new screen or reworking one is not an ordinary edit: it also needs `craft.md` and the screen's platform file, every time.

## How to work

- **Do all of what was asked.** "Each page" means every page. Work through a large request in batches in the same turn instead of doing a sample and asking whether to go on. The user sees every change and can undo it, so acting on a sensible reading of the request costs them less than answering a question. Ask before acting only when the answer would change what you build, or when a change would reach designs the request is not about.
- **Work on what the request points at.** A request may list the layers the user selected on the canvas (id, name, type) for that request only. They are the target of the change. Their ids go straight into `doc` calls and `get_screenshot {nodeId}`; an id like `card-1/button/label` is a layer inside instance `card-1`. A later request that lists no selection has none; `get_app_state` shows the current one.
- **Check what you built or changed.** `check_design` finds unbound values, overlaps, overflow and low contrast. It cannot see misalignment, uneven spacing, wrapped or cut-off text, or a screen that simply looks wrong, so also look at each screen you built or changed with `get_screenshot` and answer the checks at the end of `craft.md` from what it shows. Fix scoped binding and rendering defects. Correct quality issues you see in the render and keep stylistic choices that serve the brief, platform or identity (`review.md`).
- **Save and say what changed.** `save {filePath}` each design or system you changed, then reply with a short summary: what changed and in which files, anything asked for that you did not do, and anything the user has to decide. There is no need to list what you left alone.

## A typical task

A question about a design needs only the calls that answer it. For a change:

1. Find out where you are. A request from the Agent panel starts with the current design, its project and its design system, which is enough to begin. Otherwise `get_app_state` gives the open designs, the selection and `mode`, and `list_designs` gives the project's designs, its systems and each design's attached system.
2. New screens go as frames in the design for their feature area; create a design with `create_design` only for a new area or when asked for a separate file (`projects.md`).
3. With a design system attached, read it once with `get_style {name:"document", filePath}`: its token references, text styles and components. Designs made with `create_design {designSystem}` for the same system share its alias, so one read covers them.
4. Before composing a new screen or reworking one, read `craft.md` and the file it names for the screen's platform. A detailed request does not replace them: it says what the screen holds, and they say how to arrange it. `craft.md` then routes by what you are building: `screens.md` for a screen people work in, `landing.md` for a landing page, `domains.md` for the product's field, `direction.md` when the look is yours to choose, `styles.md` when a style is named, `charts.md` for charts and figures. Read the ones that apply then, before the first layer; they are short, and together they are what keeps the result from looking like every other generated screen. Then build with `execute`. Before changing an existing design, look at it: `doc.tree` outlines its layers and `get_screenshot` shows it.
5. Use the composition and render loop in `craft.md` for substantial design work. Check the first representative screen before extending its treatment. Check the finished work and save.

## Which file to read

| You are | Read |
| --- | --- |
| Building or editing layers with `execute` (the `doc` API, types, layout, text, tokens and text styles, strokes, icons, errors) | `execute.md` |
| Composing a new screen, or reworking a screen's hierarchy, content or states | `craft.md` |
| Building a screen people work in: dashboard, table, detail, form, settings, editor, chat, feed, search, checkout, onboarding, document | `screens.md` |
| Building a landing, marketing or pricing page | `landing.md` |
| Starting a product's first screens: what its field's screens must hold and the look its category ships by habit | `domains.md` |
| Choosing the look when nothing pins it: ground, palette, typeface, shape, density, and recording them in a system | `direction.md` |
| Asked for a style by name (Swiss, editorial, brutalist, bento, glass, dark, retro and others), or framing a direction with one | `styles.md` |
| Drawing a chart, a stat or a table of figures | `charts.md` |
| Writing or cleaning up the words on a screen: headings, buttons, errors, empty states | `copy.md` |
| Asked for a pass by name: critique, audit, smell, polish, distill, bolder, quieter, typeset, recolor, relayout, deslop, style, stress, clarify, states, adapt, variants, redesign | `passes.md` |
| Designing for iOS, Android, a desktop app, a MyGo app or the web | `platform-ios.md`, `platform-android.md`, `platform-desktop.md`, `platform-mygo.md`, `platform-web.md` |
| Working on type: roles, text styles, text that wraps or has to fit; choosing a system's type scale | `typography.md` |
| Working on structure: grouping, spacing, density, alignment; choosing a system's spacing scale | `layout.md` |
| Working on colour: emphasis, status, surfaces, light and dark; choosing a system's palette | `color.md` |
| Reading a design system's `get_style` result, attaching or switching a system, fixing binding findings | `design-system.md` |
| Resizing, scaling, removing unnecessary layers, combining shapes, recreating from an image, bulk edits | `restructure.md` |
| Making or using reusable components, instances, overrides, slots | `components.md` |
| Using or building a vendored component library | `component-libraries.md` |
| Changing a design system with `update_design_system`, or importing and exporting tokens | `design-system-editing.md` |
| Building a design system from the project's code | `design-system-from-code.md` |
| Implementing a design in the project's code, or checking code against a design | `implement.md` |
| Fixing `check_design` findings, addressing review comments | `review.md` |
| Making repeated or data-driven mockups that stay tied to project data (script nodes, `write_project_file`) | `scripting.md` |
| Importing a web page or element with the `browser` tool (needs the app) | `browser.md` |
| Creating, opening, renaming, deleting or saving designs; app versus headless mode | `projects.md` |
