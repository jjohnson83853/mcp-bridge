# 01 — Indexed text v2: schema surface in the search document

**Type:** task

**What to build:** Discovery stops depending on prose descriptions. The text that BM25 and embeddings see for each tool gains its input-schema surface — top-level property names, enum values, and property descriptions — so `"logql"`, `"vmid"`, or `"entity_id"` retrieve the right tool even when the description never says it.

**Blocked by:** None — can start immediately.

**Status:** ready-for-agent

- [ ] Indexed text includes raw name, description, top-level input property names, enum values, and property descriptions, bounded by a configurable character budget per document.
- [ ] The content identity of the indexed text is versioned (a new formatter identity); every cached vector built from v1 text is invalidated and re-embedded before it can be served again.
- [ ] Existing vector-reuse semantics are preserved for v2: a schema-only change that does not alter indexed text keeps the vector; row identity still tracks the exact definition digest.
- [ ] The `tools/list` wire payload is byte-identical to today apart from no intentional change — enrichment is search-only.
- [ ] A pathological schema (deep nesting, huge enums) cannot exceed the budget or grow index memory without bound.
- [ ] Tests cover a query that only matches a property name, an enum-only match, and confirmation that the client-facing descriptor did not grow.

Part of #135 (discovery-enrichment specification).

---
_Migrated from `.scratch/discovery-enrichment/issues/01-indexed-text-v2-schema-surface.md` (original status: ready-for-agent) on 2026-11-26. The local Markdown tracker is no longer authoritative; this issue is._

## Acceptance anchors
- AC-1: Indexed text includes raw name, description, top-level property names, enum values, property descriptions.
- AC-2: Indexed text never exceeds the configured character budget (rune-prefix truncation).
- AC-3: search.indexed_text_max_chars absent defaults to 4096; present valid propagates; out-of-range rejected.
- AC-4: v2 formatter identity invalidates every v1 cached vector before serving; re-embed carries v2 hash.
- AC-5: Unchanged indexed text keeps the vector; DefinitionDigest still tracks exact definition.
- AC-6: tools/list wire payload byte-identical.
- AC-7: Pathological schemas bounded, top-level only, malformed tolerated.
- AC-8: Property-name-only query retrieves the tool.
- AC-9: Enum-only query retrieves the tool.
- AC-10: Search result descriptor not grown; description stays upstream description.
- AC-11: Invalid vectors + embed failure \u2192 keyword mode, visible degraded reason, BM25 still serves.

Risks: three-site v1 text duplication must be swept completely (T3 grep check); cold admission serves BM25 before first re-embed (existing lifecycle, AC11-pinned); rollback binary rejects the new YAML key (documented). Full nine-section body is in `specification` (region-marker bootstrap form for coordinator conversion/lint; lint not run by planner).
