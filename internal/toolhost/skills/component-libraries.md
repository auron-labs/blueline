# Component libraries

A component library is a `.lib.mqt` kit of reusable components plus a token contract. It lives once in the global store; each project vendors a copy (`.maquette/libraries/<slug>/`), designs import that copy, and the project's design system themes it. Never read or write these files directly; use the tools.

## Vocabulary
- **Global library**: the master copy in the app's store, found with `list_libraries` (`global`) and identified by `id`. Editing it never changes a project until that project updates.
- **Vendored copy**: the project's snapshot, identified by `slug`, name or id (`project.libraries`). Its `status` says `updateAvailable` (the global library is newer), `locallyModified` (edited in the project) or `sourceMissing` (the global library is gone). The copy is a snapshot: later changes to the global library arrive only through `get_library_update` and `apply_library_update`.
- **Contract**: the tokens the library needs from a design system (`primary` colour, `radius` number, `font-sans` string, ...). Each is an ordinary variable holding a default, and the components reference it as `"$primary"`. An unbound library renders with its defaults.
- **Binding**: a contract token pointed at a design-system token (or a literal). The components then take the design system's value, and its modes (a Dark mockup gets the design system's Dark value).
- **Alias**: how a design refers to a library, `kit` in `{ref:"kit:button"}`. It is per design; `use_library` returns it.

## The starter libraries
Maquette ships two kits the user installs on demand (Libraries on the dashboard, "Add"): "Starter UI (shadcn-style)" (`shadcn`) and "Starter UI (UIArc-style)" (`uiarc`). If the project needs ordinary UI (buttons, inputs, cards, dialogs) and `list_libraries` has no such library, install the one that matches the project's design language with `create_library {starter: "shadcn"}` or `{starter: "uiarc"}`. Each installs once and is never overwritten: a second call returns the installed copy with `installed: false`. Then follow "Use a library in a project".

### shadcn
Its contract mirrors shadcn/ui's CSS variables: `background`, `foreground`, `card`, `card-foreground`, `primary`, `primary-foreground`, `secondary`, `secondary-foreground`, `muted`, `muted-foreground`, `accent`, `accent-foreground`, `destructive`, `destructive-foreground`, `border`, `input`, `ring` (colours, light and dark defaults), `radius` (number) and `font-sans` (string). Bind what the design system has; the rest keep their defaults.

Components are named `Group/Variant/Size` and have ids like `button-outline-sm`: `button-{default,secondary,outline,ghost,destructive}-{sm,md,lg}`, `input`, `input-focused`, `card`, `badge-{default,secondary,outline,destructive}`, `checkbox-{unchecked,checked}`, `switch-{off,on}`, `tabs`, `tabs-trigger-{active,inactive}` and `dialog`. Set a label through `descendants`, e.g. `{"button-default-md-label": {content: "Sign in"}}` for a Button, `card-title`, `card-description`, `input-text`, `dialog-title`, `dialog-description`, `badge-default-label`. Card and Dialog have empty slots (`card-content`, `card-footer`, `dialog-content`, `dialog-footer`): fill them with `descendants` `children`, and give instances `width: "fill_container"` inside a slot. Ghost buttons have no fill, so they show only on a surface.

### uiarc
Its contract mirrors UIArc's foundation tokens: `background`, `surface`, `surface-raised`, `surface-muted`, `foreground`, `text-secondary`, `text-muted`, `border`, `border-strong`, `accent-strong`, `control-on`, `control-glyph`, `control-track`, `control-thumb`, `control-thumb-on`, `success`, `warning`, `danger`, `info` and their `-subtle` tints (colours, light and dark defaults), `radius-control`, `radius-panel` and `radius-surface` (numbers) and `font-body` (string). Bind what the design system has; the rest keep their defaults.

Component ids: `button-{primary,secondary,ghost,danger}-{sm,md,lg}`, `input`, `input-focused`, `input-error`, `card`, `badge-{neutral,success,warning,danger,info}`, `checkbox-{unchecked,checked}`, `switch-{off,on}`, `tabs`, `tabs-trigger-{active,inactive}`, `toast` and `dialog`. Labels and slots work as in shadcn: `button-primary-md-label`, `card-title`, `toast-title`, `toast-description`, `dialog-title`; Card and Dialog have the same empty slots (`card-content`, `card-footer`, `dialog-content`, `dialog-footer`).

## Use a library in a project
1. `list_libraries`: pick from `global`, or find it in `project.libraries` (then skip step 2). Create one with `create_library` only when asked to build a new kit.
2. `add_library_to_project {libraryId}`. Skip this when `inProject` is already true; it fails if the project already has the library.
3. `use_library {filePath, library}` for each design. It is one undoable edit and returns the `alias`, `components` (qualified ids) and `contract`.
4. `bind_library_tokens {library, autoMatch: true}`. The result's `proposals` pair contract tokens with design-system tokens of the same type, by name first and then by common aliases (primary/brand, background/surface, foreground/text, radius/radius-md, font-sans/font, border/outline, destructive/danger/error). Nothing is applied. Check each proposal makes sense, then apply the ones you accept: `bind_library_tokens {library, bindings: {primary: "brand", radius: "radius.md"}}`. A literal is `{literal: "#1F6FEB"}`. Tokens you do not bind keep the library default; say so in your summary. If `designSystem` is omitted, the library's current system, or the project's only one, is used. The result lists each token's value and any `issues`: a design-system token that is missing or has another type. Fix those by choosing another token.
5. `unbind: ["primary"]` restores a token to the library default.
6. Place components with `execute`, by `ref: "<alias>:<component id>"` exactly like components of an attached design system: `doc.create("ref", {ref: "kit:button", x: 24, y: 24})`. The alias and ids are in `use_library`'s result; `get_style {name:"document", filePath}` lists the design's `libraries` (alias, contract state, components) and `get_app_state` summarises them. Override an instance's text or props with `doc.setOverride` (`components.md`). Then `get_screenshot` and `save {filePath}`. After binding, instances take the design system's values at once, in every open design that uses the library.

`stop_using_library` removes the import; it is refused while the design still has instances of the library's components or binds its tokens.

## Build a library
1. `create_library {name, description?, contract?}`. Choose the contract carefully: only what a design system should theme (brand/action colour, background, foreground, border, destructive, radius, font). Give each token a clear description and a sensible default. The default contract has `primary`, `radius` and `font-sans`. Private variables (not in the contract) are fine for values the library owns; they keep their own values.
2. `execute` on the returned `filePath`: create each component as a frame with `reusable: true`, a clear `name` and an id such as `button`. Style it with the contract variables (`doc.create("frame", {reusable: true, name: "Button", cornerRadius: "$radius", fill: "$primary", ...})`, `fontFamily: "$font-sans"`), not literals, so a design system can theme it. Make variants separate components (`button-secondary`). `get_screenshot` the file to look at them.
3. `save {filePath}`. Saving records a new revision when the content changed.
4. `add_library_to_project` for the project that should use it, or `get_library_update` / `apply_library_update` for projects that already have an older copy.

## Update a project's copy
1. `list_libraries`: `status.updateAvailable` marks libraries with a newer global revision.
2. `get_library_update {library}` previews without changing anything: components added/removed/changed, contract tokens added/removed/retyped/default changed, `breakingUsages` (instances whose component was removed or whose override targets a removed part, by design) and `bindingLosses`.
3. `apply_library_update {library}`. Bindings are replayed against the new revision; bindings for removed or retyped tokens are dropped and returned in `droppedBindings`. Designs that use the library reload. Fix `breakingUsages` with `execute`, and bind any new contract tokens.
4. If the copy was edited in the project, the call changes nothing and returns `needsConfirmation: true`. Tell the user what would be overwritten and ask. Call again with `overwriteLocal: true` only if they agree. Do not set it on your own.

Do not edit the components of a vendored copy to fix a library. A library you did not create in this conversation is changed by the user in Maquette (Libraries on the dashboard); tell them what to change, then update the project.
