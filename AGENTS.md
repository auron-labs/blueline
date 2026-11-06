# Agent guidance

## Mission

Penpoc is a local, native design editor where LLM agents and people design app mockups together inside a project folder.

- **Agents design projects, not just documents.** An agent can create, revise and organise several mockup files in a project's `.pen/` directory, inspect its own output, and leave every change reviewable and undoable.
- **The design system is the source of truth.** A project's `.lib.pen` design system holds tokens, modes, text styles, components and usage guidance. Mockups bind to it instead of copying values, so editing the system updates every mockup that uses it.
- **Compatible with pen.dev, not a clone of it.** Read and write `.pen` v2.22 and follow pen.dev's agent tool contracts where they exist. Penpoc-specific data lives under the `penpoc` extension. Hosted pen.dev features (accounts, sharing, web app) are out of scope unless requested.
- **Local and provider-neutral.** Use agents the user already has installed. Project files stay in the project folder.

When a parity item conflicts with this mission, the mission wins.

## Conventions

- Keep application Go code under `cmd/` or `internal/`. Use `pkg/` only for an intentionally supported public package.
- Issues and specs use the local Markdown tracker in `.scratch/<feature>/`; follow [the tracker conventions](docs/agents/issue-tracker.md).
- Use the vocabulary and decisions in `GLOSSARY.md` and `docs/adr/` when present; see [domain documentation conventions](docs/agents/domain.md). Their absence is normal.
- Compatibility work targets the pinned evidence in [reference/REFERENCE.md](reference/REFERENCE.md). Do not refresh upstream snapshots or checksums unless asked.
- If a `.codegraph/` index exists, use CodeGraph before text searches to locate or understand code. Do not create an index automatically.
