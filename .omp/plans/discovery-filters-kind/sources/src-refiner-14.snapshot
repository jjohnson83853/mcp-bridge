Status: READY (wording refinement only; not approval).
Source: GH #14, [discovery-enrichment] 01 — Indexed text v2: schema surface in the search document; .omp/artifacts/discovery14/issue.json sha256 aa0fde343a6ea84801bbae918af00ca861a26502086dacbcd4c82ab98037f29a; 2368 bytes. Parent: #135; milestone: discovery-enrichment.

Proposed rewritten request (C1-C6 wording references, not planner ACs):
Enrich the search-only document consumed by both BM25 and embeddings so tools can be retrieved through schema terms absent from prose description (logql, vmid, entity_id illustrative).
C1. Include raw tool name, description, top-level input property names, enum values, property descriptions, bounded by configurable per-document character budget.
C2. Version indexed-text content identity (new formatter identity); invalidate every v1 cached vector and re-embed before serving.
C3. Preserve v2 vector reuse: schema-only change leaving indexed text unchanged keeps vector; row identity still tracks exact definition digest.
C4. tools/list wire payload byte-identical; enrichment search-only.
C5. Pathological schemas (deep nesting, huge enums) neither exceed budget nor grow index memory without bound.
C6. Tests: property-name-only retrieval, enum-only retrieval, client-facing descriptor did not grow.

Bidirectional map: O1<->C1 (five sources + bound; no nested expansion), O2<->C2, O3<->C3, O4<->C4 (byte-level), O5<->C5, O6<->C6. Nothing deferred.
Unresolved facts: budget setting/default and formatter-identity seam are design choices for planner; no owner decision/split justified.
