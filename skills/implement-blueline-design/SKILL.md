---
name: implement-blueline-design
description: Implement Blueline designs in a project's code. Blueline designs are the `.ble` mockups and `.lib.ble` design system in a project's `.blueline/` folder. Use when asked to build, implement, port or update a screen, component or design system from Blueline in a web, desktop or mobile codebase in any language or UI framework, to bring code back in line after a design changed, or to record which designs are implemented. Not for creating or editing the designs themselves.
---

# Implement Blueline designs in code

A project's `.blueline/` folder holds mockups of the app the codebase builds. Blueline ships the workflow for implementing them with its tools, so it always matches the installed version. Reach the tools, read the workflow, and follow it.

## Reach the design tools

Read designs through Blueline's tools. Do not parse `.ble` files: an open design is often ahead of its file.

- **MCP.** When your tools include Blueline's (`read_skill`, `list_designs`, `get_style`, `execute`, `get_screenshot`), call them directly. Pass `filePath` on every call that reads a design, as the absolute path `list_designs` returns.
- **Shell.** Otherwise pipe calls to `blueline-cli interactive`, from the project folder:

  ```sh
  blueline-cli interactive -i ".blueline/Home.ble" <<'EOF'
  read_skill {"path":"implement.md"}
  list_designs
  get_style {"name":"document"}
  execute {"input":"return doc.tree({depth: 1})"}
  get_screenshot {"nodeId":"home-window"}
  EOF
  ```

  - One call per line: the tool name, then a JSON object with quoted keys. Each result is printed on stdout; errors go to stderr.
  - `-i` is any design of the project. A call without `filePath` acts on it. To act on another design or on the system file, pass `filePath` as the absolute path `list_designs` returns; a relative path is refused.
  - `get_screenshot` prints the PNG's path as `image`. Open that file to see it.
  - `tools` lists the tool names.

If `blueline-cli` is missing, the user installs it from the Blueline app: **Settings**, then **Install** in the **Command line tool** row. `blueline-cli mcp install` adds the MCP server to the project's `.mcp.json` for the next session; suggest it instead of running it.

## Read the workflow

Call `read_skill {"path":"implement.md"}` first and follow it. It covers reading the design system and each screen, mapping tokens, components and layout to the code's own, adapting to web, desktop and mobile, comparing the result with the design, and recording it when the project tracks implementation. It writes calls as `tool {key:"value"}`; in the shell, send the same call as strict JSON.

`read_skill {"path":"execute.md"}` documents the `doc` API that `execute` snippets read designs with.

If `read_skill` answers that `implement.md` is not a skill file, the installed Blueline is older than this skill: ask the user to update it.
