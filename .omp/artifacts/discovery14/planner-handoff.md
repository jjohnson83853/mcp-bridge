BLOCKED? No \u2014 DRAFT bootstrap r1 complete, ready for TR1/TR2 review. No implementation/checks run by planner (planning only).

Key decisions: budget `search.indexed_text_max_chars` optional, default 4096 runes, range 256..16384 (absent=legal/default); single formatter seam in internal/search (FormatIndexedText/ContentHash v2, Document.InputSchema); FormatVersion v1\u2192v2 invalidates via both content hash and model digest; reuse preserved via DefinitionDigest vs EmbeddingContentHash split. AC1-AC11 each distinct oracle; T1 formatter/BM25, T2 config/wiring, T3 service/durable, TR1/TR2 reviews (blockedBy []).

Ticket revision the coordinator must apply to .omp/artifacts/discovery14/tickets/01-indexed-text-v2.md (append verbatim; anchors do not exist yet):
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