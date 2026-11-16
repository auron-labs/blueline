# Agent guidance

## Mission

Blueline is a local, native design editor where LLM agents and people design app mockups together inside a project folder.

- **Agents design projects, not just documents.** An agent can create, revise and organise several mockup files in a project's `.blueline/` directory, inspect its own output, and leave every change reviewable and undoable.
- **The design system is the source of truth.** A project's `.lib.ble` design system holds tokens, modes, text styles, components and usage guidance. Mockups bind to it instead of copying values, so editing the system updates every mockup that uses it.
- **Its own format.** Designs are `.ble` files (JSON, format version 1) and design systems are `.lib.ble`. Blueline writes only `.ble` and can import pen.dev `.pen` v2.22 files into a project as `.ble`. Blueline-specific data lives under the `blueline` key. Hosted services (accounts, sharing, web app) are out of scope unless requested.
- **Local and provider-neutral.** Use agents the user already has installed. Project files stay in the project folder.

## Conventions

- Keep application Go code under `cmd/` or `internal/`. Use `pkg/` only for an intentionally supported public package.
- Use the vocabulary and decisions in `GLOSSARY.md` and `docs/adr/` when present; see [domain documentation conventions](docs/agents/domain.md). Their absence is normal.
- If a `.codegraph/` index exists, use CodeGraph before text searches to locate or understand code. Do not create an index automatically.

## Blueline Designs

- Any changes to the project ui that aren't coming from the blueline design should have the blueline designs updated
- When implementing Blueline designs, update the designs with implementation tracking
