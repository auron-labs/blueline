# Agent guidance

- Keep application Go code under `cmd/` or `internal/`. Use `pkg/` only for an intentionally supported public package.
- Issues and specs use the local Markdown tracker in `.scratch/<feature>/`; follow [the tracker conventions](docs/agents/issue-tracker.md).
- Use the vocabulary and decisions in `GLOSSARY.md` and `docs/adr/` when present; see [domain documentation conventions](docs/agents/domain.md). Their absence is normal.
- Compatibility work targets the pinned evidence in [reference/REFERENCE.md](reference/REFERENCE.md). Do not refresh upstream snapshots or checksums unless asked.
- If a `.codegraph/` index exists, use CodeGraph before text searches to locate or understand code. Do not create an index automatically.
