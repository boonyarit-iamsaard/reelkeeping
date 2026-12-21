# Reelkeeping agent instructions

## Commands

- `pnpm run ci` runs every check. Run it before pushing.
- `pnpm fix` applies the automatic Biome, Prettier, and markdownlint fixes.
- `main.go` embeds `ui/dist`, so run `pnpm build:ui` before any `go` command
  that covers the root package on a clean checkout.
- `pnpm build:app` only rebuilds the exe. After a UI change, use `pnpm build`.

## Commits

One lowercase conventional subject, at most 72 characters, with no scope and no
body. Trailers are fine. `commitlint.config.ts` enforces this.

## Core invariants

Before changing Go code or the Wails bindings, read the "Core invariants"
section of `docs/architecture.md`. They protect the user's media files and
metadata.

## Agent skills

### Issue tracker

Issues and specs live in GitHub Issues, via the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels

The five default labels: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
