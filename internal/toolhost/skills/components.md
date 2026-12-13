# Reusable components, instances and slots

These `doc` methods run inside `execute` (see `execute.md`).

## Where a component lives

Where a component lives decides which designs can place it:
- **The design system** (a `reusable: true` node in the `.lib.ble`): every design attached to the system places it as `{ref:"<alias>:<id>"}`. Use it for the project's own parts that several designs share.
- **A component library**: a kit shared across projects and themed by each project's design system. See `component-libraries.md`.
- **One design** (a `reusable: true` node in a `.ble`): only that design can place it; other designs cannot reference it.

Add or change a system component when the request is about how designs built from it look, or asks for a new component or variant. Token values and modes are a separate matter (`design-system-editing.md`). Name the system components you added or changed in your summary, since every design that uses them changes with them. When frames or designs repeat an element the system lacks (a sidebar, header or page shell on every screen), build it once as a component and place instances: add it to the system when several designs use it, otherwise make it a local component of the design. Never regenerate the same layers for every frame. A system with Light and Dark modes carries both: draw each component sheet once, in one mode, not a copy per mode unless the request asks for it; view the other with `get_screenshot`'s `theme`.

## Components and instances

A component origin is a node with `reusable: true`, set at creation or later; any node type works, and a frame is typical. Instances are `ref` nodes whose `ref` is the origin's id (`alias:id` for a component of an attached design system or library). An origin may contain instances of other origins, and instances of the outer one inherit the nested content.

    const button = doc.create("frame", {reusable: true, layout: "horizontal", padding: "$romlin:space.3", fill: "$romlin:color.brand"});
    const label = doc.create("text", {content: "Button", textStyle: "label", fill: "$romlin:color.on-brand"}, button);
    const card = doc.create("frame", {layout: "vertical", width: 300, height: 200});
    doc.set(card, "reusable", true);                      // turn an existing node into an origin
    const action = doc.create("ref", {ref: button}, card); // nested component
    const inst = doc.create("ref", {ref: card, x: 40, y: 40});
    doc.setOverride(inst, action + "/" + label, {content: "Continue"});  // see Instance overrides below

Instances render the origin's current content, so edit the origin to change every instance. Fill a slot through the instance's `descendants` (see Slots).

## Instance overrides

Overrides live in the instance's `descendants` map, keyed by path. Use these methods instead of rewriting the map:

    doc.descendants(id);                                   // [{path: "button", type: "ref"}, {path: "button/button-label", type: "text"}, ...]
    doc.setOverride(id, "button/button-label", {content: "Continue"});  // merges into any existing override
    doc.override(id, "button/button-label");               // {content: "Continue"} or null
    doc.clearOverride(id, "button/button-label", "content"); // remove listed properties
    doc.clearOverride(id, "button/button-label");          // remove the whole override

`setOverride` rejects a path that does not exist in the instance and the keys `id`, `type` and `children`; replace a descendant's type or children by writing the `descendants` map with `doc.set`. To override an instance's nested Button label that way, preserve any existing overrides:

    doc.set(id, "descendants", {"nested-button/button-label": {content: "Continue"}});

Use the actual component IDs returned by `get_style {name:"document", filePath}` and keep qualified component IDs and source descendant paths when writing `descendants` overrides.

## Slots

A slot is an empty frame inside a component origin (`reusable: true`) that instances may fill. Mark one with `doc.set(frameId, "slot", ["button", "romlin:icon-button"])`: the list holds suggested component ids (qualified with the library alias for attached systems) and may be empty; `doc.set(frameId, "slot", false)` removes slot status. Suggestions guide what belongs there and do not restrict it. Read them with `doc.get(frameId, "slot")`, or for every component of an attached system from `get_style {name:"document"}`, where each `designSystem.components` entry lists its `slots` by frame id. To fill a slot in an instance, write the content as the slot's `children` in the instance's `descendants` map: `doc.set(instanceId, "descendants", {"body": {children: [{type: "ref", ref: "button", id: "cta", width: "fill_container", height: "fill_container"}]}})`, keeping any other overrides.

## Adding a component to the system

1. `execute` on the system's `.lib.ble` (`list_designs` lists it under `designSystems`). Read `doc.bounds` of its top-level frames, then create the component as a top-level frame clear of them, with `reusable: true`, a `name` and a readable id (`order-row`). Give readable ids to the layers designs will override (`order-row-title`).
2. Inside the system file, tokens have no alias: `fill: "$color.surface.card"`, `padding: "$space.4"`. `"$romlin:color.surface.card"` is how a design refers to the same token; in the system it resolves to nothing. Type takes a text style (`textStyle: "body"`), and the system's other components are placed by bare id (`{type: "ref", ref: "button-primary"}`).
3. Make each variant a separate component (`button-primary`, `button-secondary`), and mark empty content areas as slots (see Slots).
4. `update_design_system {filePath, operations: [{op: "setComponentNote", component, text, group}]}` saying when to use it, then `get_screenshot {filePath, nodeId}` to look at it.
5. `save` the system. Then place it in designs with `doc.create("ref", {ref: "<alias>:<id>"})`, replace copies built by hand (`check_design` reports them as `detached-instance`) and `save` those designs.

Changing a system component changes every instance in every design attached to the system at once, in the open designs before the system is saved. Designs override layers inside an instance by id path (`order-row/order-row-title`), so keep the ids of existing inner layers: an override whose layer you remove, or replace under a new id, stops applying without any error. After the change, `get_screenshot` a design that uses the component.
