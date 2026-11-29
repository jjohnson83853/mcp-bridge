# CLOSED — this directory is not a ticket tracker

The local Markdown tracker that lived under `.scratch/<feature>/` was migrated to
GitHub issues on 2026-11-26 and is closed as of 2026-11-29.

- Tickets are read and written only with `gh issue` from the repository root.
- No ticket is created, read, updated, resolved or announced from `.scratch/`.
- `.scratch/MIGRATION.md` maps every pre-migration file to its issue; where a file
  here and an issue disagree, the issue wins.
- What remains here is a frozen archive: pre-migration tickets, working maps, and
  the specification documents still bound by `.omp/plans/execution-state.json`
  (`spec.path`). Those specs are inputs to canonical state, not tickets — do not
  move or rewrite them without the state writer that owns the binding.

The authoritative pointer for agents is `docs/agents/issue-tracker.md`.
