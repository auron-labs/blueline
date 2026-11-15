![Blueline — A native desktop design editor](assets/branding/readme-banner.png)

# Blueline

Blueline is a native desktop editor for app mockups. You draw on a canvas, keep your designs in a folder on your own machine, and build them from reusable components and a shared design system. A built-in Agent panel lets you ask a local AI agent, such as one you already run from the command line, to create or change designs alongside you.

It is for people who design interfaces and for people who want an agent to help, with every change reviewable and undoable.

Blueline is built with [MyGo](https://github.com/egoist/mygo) and Onevra.

## Features

- Local projects: a project is a folder you choose, and its designs live in a `.blueline` folder inside it.
- A canvas with drawing tools, layers, auto-layout, boolean operations and a per-layer inspector.
- Components with linked instances, overrides and slots, plus bundled shadcn-style and UIArc-style starter libraries.
- Design systems: tokens, light and dark modes, text styles and components that designs bind to instead of copying values.
- An Agent panel that works with the agent tools you have installed, and a `blueline-cli` command for scripts and other tools.
- Comments for review notes, and import of pen.dev `.pen` files.

## Install

Blueline runs on macOS, Windows and Linux. Download the build for your system from the [releases page](https://github.com/auron-labs/blueline/releases/latest).

Releases are not signed yet, so your operating system asks you to confirm the first time you open the app.

### macOS

1. Download the `.dmg` and open it.
2. Drag **Blueline** into your Applications folder.
3. Open Blueline from Applications. macOS says it cannot verify the app.
4. Open **System Settings → Privacy & Security**, scroll to **Security**, and choose **Open Anyway** next to Blueline.

### Windows

1. Download the Windows build and run it.
2. If Microsoft Defender SmartScreen shows "Windows protected your PC", choose **More info**, then **Run anyway**.

### Linux

1. Download the Linux build and unpack it.
2. Run `blueline` from the unpacked folder.

### After installing

The app includes `blueline-cli`, which runs the same features without a window. To use it from a terminal, open **Settings** in the app and choose **Install** in the **Command line tool** row. See [Command line](docs/cli.md#install-the-command).

To use the Agent panel, you also need a supported agent installed and signed in. See [the Agent guide](docs/agent.md#set-up-an-agent).

To build Blueline from source instead, see [Development](docs/development.md#build-and-run).

## Quick start

1. Start the app. It opens the **Projects** screen.
2. Choose **Add project**, select an existing folder, and give the project a name. Blueline creates a `.blueline` folder inside it.
3. Choose **New design**. A blank design opens in an editor window.
4. Choose a tool in the toolbar and drag on the canvas to draw. A shape appears in **Layers**, and the inspector shows its properties.
5. Optional: open the **Agent** tab, choose a **Local agent**, and send a request such as "design a sign-in screen". The agent's edits appear on the canvas as it works.

The Agent tab needs a supported agent installed first. If no agent is listed, see [the Agent guide](docs/agent.md#set-up-an-agent).

## Documentation

- [Editing designs](docs/editing.md): projects, the canvas, components, slots and comments.
- [Design systems](docs/design-systems.md): tokens, modes, token import and export, and the Romlin example.
- [The Agent panel](docs/agent.md): setup, requests, permissions, safety and the tool reference.
- [Command line](docs/cli.md): `blueline-cli`, pen.dev import, MCP clients and exports.
- [Development](docs/development.md): building, tests, source layout and tooling.

The full index is in [docs/README.md](docs/README.md).

## Storage, privacy and scope

- Project designs are files in `<project>/.blueline/`. They stay in your project folder.
- The project list, recent files, selected project and editor preferences live in Blueline's folder under your operating system's configuration directory: `~/Library/Application Support/blueline` on macOS, and `$XDG_CONFIG_HOME/blueline` or `~/.config/blueline` on Linux.
- There are no accounts, paid tiers or collaboration service.
- Error reporting to Sentry is off in builds made without a `SENTRY_DSN`. See [Development](docs/development.md#error-reporting).
- When you use the Agent panel, your request and attached files go to the model service of the agent you chose. See [what is sent](docs/agent.md#what-is-sent-to-the-model-service).

## Working on Blueline

To work on Blueline itself, read [the development guide](docs/development.md).

Created in [T3 Code](https://t3.codes).
