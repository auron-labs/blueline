# Component libraries

A component library is a set of components you build once and use in any project. This guide covers creating a library, adding it to a project, theming it with the project's design system, and updating it.

A library differs from a [design system](design-systems.md). A design system belongs to one project and holds its tokens, modes and text styles. A library travels between projects. It names the tokens it needs, and each project decides which of its own tokens supply them.

## How libraries are stored

- Your libraries live in Blueline's own folder, outside any project. Home lists them under **Component libraries**.
- Adding a library to a project copies it into the project's `.blueline/libraries` folder. The project keeps working if the original is deleted, and the copy is committed with the project.
- Each save of a library that changes its content gives it a new revision number. Blueline uses the revision to tell when a project's copy is behind.

## Create or add a library

On Home, under **Component libraries**:

| Action | What it does |
| --- | --- |
| **New library** | Creates an empty library with a small token contract. |
| **Add starter library** | Adds a bundled starter: Starter UI (shadcn-style) or Starter UI (UIArc-style). |
| **Import…** | Adds a library from a folder that someone exported. |

Choose a library to open it. Build its components as in any design: draw a layer, then choose **Create component**. See [Components](editing.md#components).

Right-click a library for **Open**, **Export…** and **Delete…**. **Export…** writes the library and its assets into a folder you can share or keep as a backup. **Delete…** removes it from your libraries. Projects that already have a copy keep it.

## The contract

A library's contract is the list of tokens it needs from a design system, such as a primary colour or a corner radius. Each contract token has a type, a description and a default value. The default is used when the project binds nothing to it.

Edit the contract in the library's catalogue, under **Contract**. Use the contract tokens for fills, strokes, spacing and type inside the library's components, so each project can theme them.

## Add a library to a project

1. In the sidebar, right-click the project and choose **Libraries…**.
2. Choose **Add library** and pick one.

Then, in a design of that project:

1. Open the **Assets** tab.
2. Under **Components**, choose **Use <library name>** at the end of the list. The library's components are now listed for this design.
3. Click or drag a component to insert an instance.

You can also add one of the project's libraries with **+** beside **Component libraries** in **Properties**, with nothing selected.

**Stop using**, the button beside the library's heading, removes the library from the design. Blueline refuses while the design still uses the library's components or tokens.

## Theme a library with the design system

Binding connects each contract token to a token of the project's design system. The library's components then follow the project's colours, type and modes.

1. In the sidebar, right-click the project and choose **Libraries…**.
2. Open the library's actions menu and choose **Bind tokens**.
3. Choose the **Design system** to bind to. If the project has none, create one first.
4. Choose **Auto-match** to propose bindings by name. Nothing is bound until you **Accept** a proposal, or **Accept all**.
5. Bind the remaining tokens yourself, or give one a literal value.

A bound library shows **Themed by** and the design system's name. Tokens you leave unbound keep the library's defaults.

## Update a project's copy

When you save a new revision of a library, each project's copy stays as it was until you update it. Home shows the number of library updates on the project, and the project's **Libraries…** shows a status beside the library:

| Status | Meaning |
| --- | --- |
| Update available | Your library has a newer revision than the project's copy. |
| Modified locally | The copy was edited inside the project. Updating replaces those edits. |
| Source missing | The library is no longer in your libraries, so there is nothing to update from. |

To update:

1. Choose **Update…** beside the library.
2. Review what changes: components and tokens that are added, changed or removed, bindings that will be removed, and instances that will break because they use something that no longer exists.
3. Choose **Apply update**. For a copy that was modified in the project, the button is **Overwrite and update**.

**Remove from project** in the library's actions menu deletes the project's copy.

## With an agent

Agents can list libraries, add one to a project, use it in a design, bind its tokens and preview or apply an update. See the library tools in the [tool reference](agent.md#tools).
