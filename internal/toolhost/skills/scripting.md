# Script nodes

A script node is a layer whose children a TypeScript module generates from its inputs and from JSON data files. The output is derived: it is never saved in the design, and it stays live. Edit the script or a data file and every design that uses it updates.

Use a script node when the layers must follow data that outlives this turn (a table of rows, a list of fixtures several designs share) or are repeated with inputs the person will change. For a one-off repeat, a loop in `execute` is simpler and gives ordinary layers.

## Files

Scripts and data live directly in the project's `.blueline` folder, shared by the designs in all its folders:

- `scripts/**/*.ts`: script modules.
- `data/**/*.json`: data a script imports.
- `types/` and `tsconfig.json`: written by Blueline whenever you write a `.ts` file. Do not edit them.

Write and delete them with `write_project_file {path, content}` and `delete_project_file {path}`; `path` is relative to `.blueline`, such as `scripts/team.ts`. Do not write these files any other way. A file that does not compile (`.ts`) or parse (`.json`) is refused with its line, and nothing is written. Both tools return `usedBy`: each script node in an open design that uses the file, with its generated `children` count and its `error` and `logs` from the run that just happened. There is no undo for these files; git is the record.

## A script

The default export is `defineScript({inputs, generate})`. `generate(ctx)` returns `{children}`, a list of layer specs shaped like `doc.createTree` specs (children nest, `x`/`y` are relative to the parent).

    import { defineScript, token, textStyle, component, icon, type NodeSpec } from "blueline";
    import members from "../data/members.json";

    export default defineScript({
      inputs: {
        count: { type: "number", default: 3, description: "rows to show" },
        title: { type: "string", default: "Team" },
      },
      generate(ctx) {
        const rows: NodeSpec[] = members.slice(0, ctx.inputs.count).map((m, i) => ({
          type: "text", y: 32 + i * 24, content: m.name, ...textStyle("body"), fill: token("color.text"),
        }));
        return { children: [
          { type: "text", content: ctx.inputs.title, ...textStyle("heading") },
          { type: "icon", icon: icon("users"), x: ctx.width - 24, width: 24, height: 24, fill: token("color.text") },
          ...rows,
        ] };
      },
    });

`ctx` is `{inputs, width, height, variables}`: the node's inputs over the declared defaults (types `number`, `string`, `boolean`, `color`; the inspector shows them), its size, and the design's variables resolved in its mode. A layer without an `id` gets `<node id>-gen-<index>`.

## Bind to the system

Import these from `"blueline"` instead of writing values. They return references, so generated layers follow the design system when it changes, and they throw with close names when the name is wrong.

- `token(name)`: a token name from `get_style`, as `"color.text"` (not `"$romlin:color.text"`). Returns the reference for `fill`, `gap` and the rest. A variable of the design itself also works.
- `textStyle(name)`: the style's properties, to spread into a text layer, `{type: "text", ...textStyle("body"), content}`. Properties after the spread win.
- `component(id)`: the reference for `{type: "ref", ref: component("button-primary")}`.
- `icon(name, library?)`: a checked icon name in an Iconify icon set (`lucide` by default), such as `icon("house-bold", "ph")`; set the same `library` on the icon layer. Scripts check only the form of the name; Blueline downloads the artwork outside script execution, and `check_design` reports a name Iconify does not serve.
- `measureText(content, style, maxWidth?)`: `{width, height, lineCount}` as the layout would size it; `style` is `{textStyle}` or `{fontFamily, fontSize, fontWeight, letterSpacing, lineHeight}`.

## Data

`import rows from "../data/rows.json"` gives the parsed file. Imports must be relative `.ts` or `.json` files inside `.blueline`; nothing else resolves. Keep data in `data/` and logic in the script, so a person can change the data without touching code.

## Use it in a design

    doc.create("script", {scriptUri: "./scripts/team.ts", inputs: {count: 5}, width: 320, height: 200})

`scriptUri` must be a `.ts` file, named relative to the design's own folder: a design in `.blueline/mobile` uses `../scripts/team.ts`. Set `width` and `height`; generated layers are placed inside that box.

## Errors and limits

- A failing script draws its error on the node. `check_design` reports it as `script-error`, and an `execute` result carries `scriptErrors: [{nodeId, scriptUri, error}]` when any script node fails, though the snippet itself succeeded. Errors name the script file and line.
- A `check_design` finding on a generated layer names the script node and file: fix the script. Generated layers are not in `doc.find`, `doc.tree` or `doc.get`, and cannot be edited directly.
- `console.log`, `warn` and `error` are kept (the first 50) and returned in `usedBy[].logs`.
- A run gets 300 ms and 64 MiB. There is no file system, network or timers. `Math.random` is deterministic per node, so output is stable.
- Only erasable TypeScript runs: types, interfaces and `as` are fine; `enum` and `namespace` with values are errors. Blueline strips types and does not check them.
- With a shell, `tsc --noEmit -p .blueline` (for example `bunx -p typescript tsc --noEmit -p .blueline`) checks scripts against the project's token, text style and component names and the JSON files' shapes.
- The person can turn a script node into ordinary layers with "Convert to layers" in the inspector.
