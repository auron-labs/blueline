![Blueline — A native desktop design editor](assets/branding/readme-banner.png)

# Blueline

Blueline is a native desktop editor for app mockups. You draw on a canvas, keep your designs in a folder on your own machine, and build them from reusable components and a shared design system. A built-in Agent panel lets you ask a local AI agent, such as one you already run from the command line, to create or change designs alongside you.

It is for people who design interfaces and for people who want an agent to help, with every change reviewable and undoable.

Blueline is built with [MyGo](https://github.com/auron-labs/mygo) and Onevra.

## Features

- Local projects: a project is a folder you choose, and its designs live in a `.blueline` folder inside it.
- A canvas with drawing tools, layers, auto-layout, boolean operations and a per-layer inspector.
- Components with linked instances, overrides and slots, plus bundled shadcn-style and UIArc-style starter libraries.
- Design systems: tokens, light and dark modes, text styles and components that designs bind to instead of copying values.
- Art files for logos and illustrations drawn as vectors, placed in designs as linked artwork and exported as SVG.
- An Agent panel that works with the agent tools you have installed, and a `blueline-cli` command for scripts and other tools.
- Comments for review notes, and import of pen.dev `.pen` files.

## Install

Blueline runs on macOS, Windows and Linux. Download the file for your system from the [releases page](https://github.com/auron-labs/blueline/releases/latest):

| System | File | Then |
| --- | --- | --- |
| macOS | The `.dmg` disk image | Open it and drag **Blueline** into Applications. |
| Windows | The `blueline-setup-<version>-<arch>.exe` installer | Run it. |
| Linux | The `.deb` or `.rpm` package, or the `.tar.gz` archive with `install.sh` | Install the package, or run `sh install.sh` on the archive. |

Releases are not signed yet, so macOS and Windows ask you to confirm the first time you open the app. [Install Blueline](docs/install.md) has the steps for each system, and covers updating, uninstalling and the `blueline-cli` command.

To use the Agent panel, you also need a supported agent installed and signed in. See [the Agent guide](docs/agent.md#set-up-an-agent).

To build Blueline from source instead, see [Development](docs/development.md#build-and-run).

## Quick start

1. Open Blueline. It shows **Home**.
2. Choose **Add project** and select a folder. Right-click the project in the sidebar and choose **New design**: Blueline creates a `.blueline` folder inside it and opens the design.
3. Press R and drag on the canvas to draw a rectangle. It appears in **Layers**, and the inspector shows its properties.
4. Optional: open the **Agent** tab, choose an agent in the model menu under the message, and send a request such as "design a sign-in screen". The agent's edits appear on the canvas as it works.
5. Choose **Export…** at the bottom of the inspector, then **Export PNG**, to save the design as an image.

[Getting started](docs/getting-started.md) walks through a first project step by step.

## Documentation

- [Getting started](docs/getting-started.md): a first project, from install to an exported screen.
- [Editing designs](docs/editing.md): projects, the canvas, components, slots, comments and version history.
- [Logos and illustrations](docs/art.md): art files, placing artwork and exporting it.
- [Design systems](docs/design-systems.md): tokens, modes, token import and export, and the Romlin example.
- [The Agent panel](docs/agent.md): setup, requests, permissions, safety and the tool reference.
- [Export and present](docs/export.md): images, PDF, SVG, HTML and React, and presenting.
- [Command line](docs/cli.md): `blueline-cli`, pen.dev import, MCP clients and the editor in a browser.
- [Troubleshooting](docs/troubleshooting.md).

The full index is in [docs/README.md](docs/README.md).

## Storage, privacy and scope

- Project designs are files in `<project>/.blueline/`. They stay in your project folder.
- The project list, preferences, Agent conversations and version history live in Blueline's folder under your operating system's configuration directory. See [where Blueline keeps its files](docs/install.md#where-blueline-keeps-its-files).
- There are no accounts, paid tiers or collaboration service.
- When you use the Agent panel, your request and attached files go to the model service of the agent you chose. See [what is sent](docs/agent.md#what-is-sent-to-the-model-service).
- A build made with a `SENTRY_DSN` reports unexpected errors and crashes to its maintainers' Sentry project, without design files. A build made without one sends nothing. See [Development](docs/development.md#error-reporting).

## Working on Blueline

To work on Blueline itself, read [the development guide](docs/development.md).

Created in [T3 Code](https://t3.codes).
