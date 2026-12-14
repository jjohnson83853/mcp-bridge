## Code Review Summary

**Mode:** specification, initial pass. Candidate `discovery-enrichment-r1f` r1. Reviewed spec-r1.md, staged ticket, refiner assessment, and HEAD sources in the read set. Read-only; no test/shell/LSP execution. Closure evidence: N/A (initial).

**Anchors verified accurate at HEAD:** search.go:24/57/251/268, bm25.go:17, wiring.go:314/329/350/376, index.go:23-25, embedding.go:32, tools.go:667/683, core.go:229, storage/snapshot.go:407-408.

### Issues

[HIGH][contract-contradiction] AC10 asserts a search-result invariant HEAD violates
File: .omp/artifacts/discovery14/spec-r1.md:110; internal/service/tools.go:1816-1820
ID: CR-R1-01 Confidence: HIGH
Issue: AC10 requires the marshaled result `description` to equal the upstream description byte-for-byte. HEAD's `searchPayload` always emits `boundSearchDescription(normalizeSearchDescription(result.Description))` — whitespace-normalized and capped at 36 JSON-encoded bytes with `…` (tools.go:1742-1744, 1747, 1776, 1804-1820). A realistic >36-byte enriched fixture fails AC10; "passing" would force removal of existing client behavior that R5 declares unchanged.
Fix: restate AC10 as byte-identity with the pre-change bounded projection (`boundSearchDescription(normalizeSearchDescription(...))`), and specify a >36-byte fixture.

[MEDIUM][coverage-gap] Non-default budget: BM25 source unspecified and untested
File: spec-r1.md:31-34; internal/search/search.go:403; internal/search/bm25.go:17
ID: CR-R1-02 Confidence: HIGH
Issue: The budget paragraph names three consumers; BM25 (`newBM25Index(snapshot.Documents)`) is a fourth and never says where `IndexedTextMaxChars` comes from. No AC exercises a configured budget end-to-end. Divergent budgets either change BM25 text only (contract violation) or cause silent vector loss / whole-pass refusal (mergeVectors + ToolSurface hash mismatch); AC2 is formatter-only, AC3 config-only.
Fix: pin `newBM25Index(documents, maxChars)` fed by `cfg.withDefaults().IndexedTextMaxChars`; add an AC at budget 256 end-to-end plus budget-change re-embed subset.

[MEDIUM][verifiability] AC3 "effective 4096" unobservable at the named oracle
File: spec-r1.md:99; internal/search/search.go:72-118; cmd/mcp-bridge/wiring.go:376
ID: CR-R1-03 Confidence: HIGH
Issue: defaulting happens in unexported `Config.withDefaults`; `searchSettings` is package main. An internal/config test can only observe `SearchSettings.IndexedTextMaxChars == 0`, not the effective 4096.
Fix: add an exported effective-budget accessor or assert default application in a search-layer test; keep parse/bounds assertions in config.

[MEDIUM][plan-omission] T2 embedder-signature change breaks undeclared test call sites
File: spec-r1.md:45; cmd/mcp-bridge/serve_oauth_test.go:1381,1386,1391; cmd/mcp-bridge/embedding_env_durable_test.go:51
ID: CR-R1-04 Confidence: HIGH
Issue: T2 lists only wiring.go/serve.go, but these tests call the three-argument `embedder` and fail compilation.
Fix: add both files to T2's file inventory.

[MEDIUM][unsupported-evidence] "already admitted under catalog schema/description byte bounds" is not true at HEAD
File: spec-r1.md:37; internal/config/config.go:698,992; internal/config/bounds.go:122
ID: CR-R1-05 Confidence: HIGH
Issue: `max_schema_bytes`/`max_description_bytes` are parsed and range-validated but have no consumer in cmd/internal. `FormatIndexedText` must unmarshal the whole schema before truncation, so R6's bounded-allocation rationale cites a nonexistent guard.
Fix: cite the actually enforced discovery/transport bound, or add an explicit input-schema byte cap before decoding; reword R6.

[LOW][normalization-divergence] Two rules for the budget value
File: spec-r1.md:31; internal/search/search.go:57,119-141
ID: CR-R1-06 Confidence: MEDIUM
Issue: `Config.validate` rejects outside [256,16384], while the formatter clamps ≤0→default and >16384→16384 yet accepts 1..255. Inconsistent, and invites caller divergence.
Fix: one `EffectiveIndexedTextMaxChars(raw int) int` used by every call site.

[LOW][state-accuracy] AC11 premise unreachable through startup build
File: spec-r1.md:108; internal/storage/reconcile.go:146-151
ID: CR-R1-07 Confidence: MEDIUM
Issue: `storage.Reconcile` already drops embeddings on model-digest change before `fillVectors`, so startup persists a snapshot with no v1 vectors. The AC11 test must inject the assembly/snapshot directly, and the design's lifecycle inventory omits this (actually strongest) invalidation gate.
Fix: clarify the AC11 fixture and name the Reconcile gate.

### Positive Observations
- Production text/hash construction is fully enumerated: search.go:268, wiring.go:314/329, index.go:24, tools.go:683; Document sites are tools.go:684 and embedding.go:45 (schema added by T3) — no missed site found.
- DefinitionDigest (whole canonical definition) vs EmbeddingContentHash (rendered text) split matches HEAD; reuse/drop gates (`IndexTools` hash retention, `Reconcile` digest filter, snapshot check, `missingVectors`, `mergeVectors`) make R3/R4 sound.
- Rune-prefix truncation, sorted properties, scalar-only enums, and rollback/validation claims are deterministic and consistent with HEAD.

### Recommendation
REQUEST CHANGES