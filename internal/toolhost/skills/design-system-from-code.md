# Build a design system from the project's code

Use this when asked to create or refresh a design system from an existing codebase. You run in the project folder and can read its files; Blueline's tools write the system. Read the sources, then build with the tools below. Never edit `.ble` files directly. The `update_design_system` operations are listed in `design-system-editing.md`; components use `execute` (`execute.md`) and `components.md`.

## 1. Find the sources
Search the project (skip `node_modules`, `dist`, `build`, `.git`, `.blueline`):
- CSS custom properties: `*.css`, `*.scss`, `*.pcss` with `:root`, `html`, `.dark`, `[data-theme=dark]`, `@media (prefers-color-scheme: dark)`; Tailwind v4 `@theme { --color-*: ... }` in the main stylesheet.
- Tailwind v3 and similar: `tailwind.config.{js,ts,cjs,mjs}` `theme` and `theme.extend` (`colors`, `spacing`, `fontSize`, `fontFamily`, `borderRadius`, `boxShadow`).
- Theme objects: `theme.{ts,js}`, `tokens.*`, `styled-components` / emotion / Chakra / MUI themes, `design-tokens.json`.
- Components: `components/`, `ui/`, `src/components/**` (Button, Input, Card, Badge, Dialog, Nav). Read the markup and class names to get padding, radius, colours, type and states.
- App name, logo and tone from `README`, `package.json`, the main layout.

Prefer values the code actually uses. When a source is a framework default (an untouched Tailwind palette), take only what the components use. Ask the user only if nothing usable exists.

## 2. Plan the tokens
- Colours: semantic names first (`color.surface.page`, `color.text`, `color.text-muted`, `color.border`, `color.brand`, `color.brand-text`, `color.danger`), then a few palette steps only when components use them. Alias semantic tokens to palette tokens (`"$color.blue-600"`).
- Light and dark: one mode axis. Name the modes `Light` and `Dark` when the code has both; the default mode is the first one. Build the components once; they follow either mode, so do not draw a sheet per mode; view the other with `get_screenshot`'s `theme`. A token that differs in dark mode gets a value per mode; a token that does not keeps one value.
- Numbers: spacing (`space.1`..), radius (`radius.sm|md|lg`), sizes. Convert rem to px (16px per rem). Strings: font families (`font.sans`).
- Text styles: heading / body / caption sizes, weights and line heights from the config or components (`setTextStyle`).
- Keep it small: the tokens the components and a sign-in plus dashboard screen would use, not every scale step.

## 3. Create and import
1. `create_design_system {title}` named for the product. Note the returned `filePath` and `designSystem`.
2. CSS variables: `import_css_variables {filePath, css}` with the file's text (one call per file; send the whole file or the relevant blocks). `:root` goes to the default mode and a dark selector to `Dark`; hsl, oklch and rem values are converted. `diagnostics` lists anything skipped or kept as text; fix those with `update_design_system`.
3. Tailwind config and theme objects: send them through `update_design_system` `addToken` operations (values per mode with `values`), or build a small W3C tokens JSON and `import_tokens {filePath, tokens}` (`{"color":{"brand":{"$type":"color","$value":"#1F6FEB"}},"space":{"4":{"$type":"dimension","$value":{"value":16,"unit":"px"}}}}`).
4. Tidy with `update_design_system`: `setToken` for `group` and `description`, aliases, `addMode`, `setTextStyle`, `setOverview` (brand voice and how to use the system). Imported CSS names are kept as written (`--color-primary` is `color-primary`, shadcn's `--primary` is `primary`). Rename to a clearer dotted scheme only when it helps; `renameToken` leaves the old name behind as an alias, so in a new system `removeToken` it afterwards (nothing uses it yet).
5. `save {filePath}`.

## 4. Components
Mirror the codebase's key components (Button, Input, Card, then Badge, Nav if used) in the system, following "Adding a component to the system" in `components.md`: ids such as `button`, `input` and `card`, every colour, radius, gap and padding bound to tokens, and text styles for type. Match the code's structure: padding, gap, icon slots, and variants such as primary and secondary as separate components. `save` the system again.

## 5. Verify
- `get_screenshot {filePath}` of the system and of a design that uses it; compare with the app's look and fix differences.
- Designs built from the system reference its tokens under its alias (`"$<alias>:color.brand"`, not the `"$color.brand"` used inside the system file) and never copy the values you just imported; `get_style {name:"document", filePath}` on the design lists the exact references. See `design-system.md`.
- `check_design {filePath}` on a design built from the system: it should report no copied values. Re-run after any token rename.
- Tell the user what the system contains, what you could not map, and which source files each part came from.
