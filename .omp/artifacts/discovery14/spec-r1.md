<!-- specdd:requirements:start -->
## 2. REQUIREMENTS

Objective: enrich the search-only indexed text (consumed by BM25 and by the embedding provider) with the tool's input-schema surface so schema terms retrieve tools prose descriptions never mention, without changing any client-facing payload.

- R1 Schema surface. For every indexed tool the indexed text contains, in order: the raw tool name, the description, and for each top-level input-schema property: the property name, the property's own `description` (when a string), and its scalar `enum` values. Only the root `properties` object is read; nested properties are never included.
- R2 Bounded, configurable budget. The indexed text length never exceeds a per-document character budget. The budget is operator-configurable as YAML `search.indexed_text_max_chars`, absent-means-default, with planner-pinned bounds (design section 4). "Character" means one Unicode code point (rune); truncation is a rune prefix cut with no marker.
- R3 Versioned formatter identity. The indexed-text formatter identity changes from v1 to v2 (`search.FormatVersion`). Every cached vector built from v1 text is unusable: it must not be attached to a serving document, and the tool must be treated as missing its vector until re-embedded under v2.
- R4 v2 reuse preserved. In v2, a definition change that does not alter the rendered indexed text keeps the cached vector. Row identity still tracks the exact definition: `core.DefinitionDigest` (canonical whole-definition digest) continues to move on any real definition change, including changes invisible to the indexed text.
- R5 Search-only. The `tools/list` wire payload and every client-facing descriptor remain byte-identical to today; enrichment exists only inside the search document and the embedding input. Search results keep carrying the upstream description, never the rendered indexed text.
- R6 Pathological inputs bounded. Deep nesting cannot be traversed (no recursion past the root properties), huge enums cannot exceed the budget in output, and malformed/absent/non-object schemas degrade to name+description text without error or panic.
- R7 Retrieval evidence. Tests prove: a query matching only a property name retrieves the tool; a query matching only an enum value retrieves the tool; the client-facing descriptor did not grow.
- R8 Failure visibility preserved. When v1 vectors are invalidated and re-embedding fails or is unavailable, search still answers over the v2 BM25 text in keyword mode with the existing visible degraded reason (no silent fallback to v1 vectors, no error surface change).

Non-goals: nested/`$ref`/`allOf` schema resolution; output-schema indexing; ranking/weight/RRF changes; any `tools/list` or descriptor change; storage schema migration (existing row fields are reused); tickets 02-07 of discovery-enrichment (#15-#20) are out of scope.
<!-- specdd:requirements:end -->
<!-- specdd:design:start -->
## 4. DESIGN

### Formatter seam (single owner: internal/search)
`internal/search` already owns formatter identity (`FormatVersion`, search.go:24), `ContentHash` (search.go:251), `Document.text()` (search.go:268) and BM25 (`internal/search/bm25.go:17`). All v1 text construction is duplicated at exactly three sites, which is the defect this design removes: BM25 via `Document.text()`, the embedder's raw concatenation (cmd/mcp-bridge/wiring.go:314), and `ContentHash` callers (internal/service/index.go:24, internal/service/tools.go snapshot, wiring.go:329). The v2 seam is one function in `internal/search`:

- `FormatIndexedText(rawName, description string, inputSchema json.RawMessage, maxChars int) string`
- `ContentHash(rawName, description string, inputSchema json.RawMessage, maxChars int) string` = hex SHA-256 of `FormatVersion + "\n" + FormatIndexedText(...)`, with `FormatVersion = "v2"`.
- `Document` gains `InputSchema json.RawMessage`; `Document.Description` remains the upstream description (results/wire use it, never the rendered text). BM25 renders via the formatter; the embedder renders via the formatter. No site concatenates name/description itself again.

### Rendering contract (deterministic, golden-testable)
Segments joined by `"\n"`: (1) raw name; (2) description if non-empty; (3) one line per top-level property, property names sorted ascending byte-wise: `name`, plus `" " + description` when the property's own `description` is a JSON string, plus `" " + scalar` per enum value in schema order. Enum scalars: JSON string unquoted, number literal as-is, bool `true`/`false`; null/object/array values are skipped; duplicates preserved. A non-object property value contributes its name only. Root decoding reads only `{properties: {name: {description, enum}}}`; failure at any level degrades that level (property with bad entry = name only; bad root/non-object `properties` = no schema surface). Rendering is rune-prefix truncated to the effective budget: segments are appended through a counting builder that stops writing once the budget is filled, so for budgets B1<B2 the B1 output is a rune prefix of the B2 output, and output rune count \u2264 budget always. No ellipsis/marker is added.

### Budget configuration
Constants in internal/search: `DefaultIndexedTextMaxChars = 4096`, `MinIndexedTextMaxChars = 256`, `MaxIndexedTextMaxChars = 16384`. `search.Config.IndexedTextMaxChars int`: 0 means default (existing `withDefaults` pattern, search.go:57 Config); after defaults, validate rejects \u003c256 or \u003e16384. Formatter treats `maxChars \u2264 0` as default and `\u003e 16384` as 16384, so every caller passing the raw configured value computes identical text/hash. YAML placement: `search.indexed_text_max_chars` (the existing search section, internal/config/config.go fields map "search" set; integerFields; bounds map in internal/config/bounds.go with `{256, 16384}`). It is OPTIONAL at load: absent \u2192 0 in `config.SearchSettings` (internal/config/command.go:51) \u2192 search-layer default. This deliberately differs from neighboring required search keys because making it required in `Command()` would reject every existing configuration that omits it. Present-but-invalid is rejected at Parse with a `bound_range` diagnostic keyed `search.indexed_text_max_chars` (existing bounds machinery), never clamped.

### Identity, invalidation, reuse lifecycle
`FormatVersion` flows into `ModelIdentity.FormatVersion` at wiring (cmd/mcp-bridge/wiring.go newEmbeddingProvider), hence into `ModelIdentity.Digest()`; bumping v1\u2192v2 changes both the model digest and every content hash. Consequences at each existing gate, no new gate code: (a) `ToolSurface.snapshot` (internal/service/tools.go:667) already drops stored vectors whose model digest differs \u2192 v1 vectors are never attached to a serving document; (b) `missingVectors` (internal/service/embedding.go:32) already treats digest/hash mismatch as missing \u2192 every tool is re-embedded on the first post-upgrade refresh (fillVectors), and `mergeVectors` refuses embedding rows whose content hash != the row's v2 `EmbeddingContentHash`; (c) `indexedToolRows` (internal/service/index.go:15) recomputes `EmbeddingContentHash` via the v2 `ContentHash` while `DefinitionHash` stays `core.DefinitionDigest` over the exact definition (internal/core/core.go:229) \u2192 R4: a schema change invisible to the renderer (e.g. nested property type change, property `type` change with same name/description/enum) moves `DefinitionHash` but not `EmbeddingContentHash`, so the vector is kept and the row identity still updates. Cold admission (startup, no embed pass) publishes v2 BM25 text immediately with vectors absent \u2192 existing keyword degradation. Changing the configured budget changes rendered text only where truncation bit, hence hashes move only for those tools (intended re-embed). Budget plumbing: `ReloadDeps` gains `IndexedTextMaxChars int` for `indexedToolRows`; the embedder closure gains the budget from settings; `ToolSurface.snapshot` uses its search config. All three consumers pass the same raw configured value into the same formatter functions \u2014 the shared-state invariant.

### Compatibility / security / failure behavior
No storage-format change: `storage.Tool.EmbeddingContentHash` and `storage.Embedding.FormatVersion` already exist; storage validation requires only a non-empty format_version (internal/storage/snapshot.go:407), so v2 rows load under the old binary too. Indexed text (now including schema terms) is sent to the already operator-configured embedding provider, the same trust boundary that already receives name+description; no indexed text or schema term is ever logged (no new log fields). Upstream schemas are untrusted input already admitted under catalog schema/description byte bounds; the formatter adds no recursion and no unbounded allocation (builder capped at budget; root decode failure tolerated, matching `canonicalSchema`'s nil-on-invalid tolerance, internal/core/core.go canonicalSchema). ToolSurface/search result shapes unchanged.

Alternatives rejected: storing pre-rendered text on `Document`/rows (duplicates state, risks drift between BM25 and embedder); byte budget instead of runes (ticket says character budget; byte truncation can split runes); required YAML key (breaks existing configs); resolving nested properties (ticket bounds scope to top-level, and nesting is precisely the pathological case R6 names).
<!-- specdd:design:end -->
<!-- specdd:tasks:start -->
## 6. TASK LEDGER

- T1 (implementation, blockedBy: []) Formatter + BM25. Files: `internal/search/search.go`, `internal/search/bm25.go`, `internal/search/formatter_test.go` (new), `internal/search/search_test.go` (only if retrieval tests belong there rather than formatter_test.go). Deliver `FormatIndexedText`, v2 `ContentHash` signature, `FormatVersion="v2"`, budget constants, `Config.IndexedTextMaxChars` default/validate, `Document.InputSchema`, BM25 over rendered text. RED first: new tests fail on v1 (schema terms absent; budget unenforced). ACs: AC1, AC2, AC7, AC8, AC9, AC10. Validation (exit 0): `go test ./internal/search/ -count=1 -run 'TestFormatIndexedText|TestSearchByPropertyNameOnlyV2|TestSearchByEnumValueOnlyV2|TestSearchResultDescriptorNotGrownV2'` then `go test ./internal/search/ -count=1`. Prohibited: ranking/weights changes, wire/result shape changes. Blocked reporting: if `Document` consumers outside search need the schema (service/cmd sites are T2/T3), report the exact call site; do not fabricate indexed text elsewhere.
- T2 (implementation, blockedBy: [T1]) Configuration plumbing. Files: `internal/config/config.go` (search fields set + integerFields), `internal/config/bounds.go` (bounds `{256,16384}`), `internal/config/command.go` (`SearchSettings.IndexedTextMaxChars`, absent-legal optional read), `internal/config/config_test.go` or `internal/config/bounds_edge_test.go` (new test), `cmd/mcp-bridge/wiring.go` (`searchSettings` mapping; embedder signature takes budget and renders via formatter + v2 hash), `cmd/mcp-bridge/serve.go` (call sites: embedder args, `ReloadDeps.IndexedTextMaxChars`). RED first: YAML key rejected as unknown / settings not propagated. ACs: AC3. Validation (exit 0): `go test ./internal/config/ -count=1 -run 'TestIndexedTextMaxCharsConfig'` then `go test ./internal/config/ ./cmd/mcp-bridge/ -count=1`. Failure mode: if optional read cannot reuse existing helpers without making the key required, report blocked with the helper anchor; absent-key configs must keep loading.
- T3 (implementation, blockedBy: [T1, T2]) Durable/service integration. Files: `internal/service/index.go` (budget param, v2 hash), `internal/service/embedding.go` (`missingVectors` documents carry `InputSchema` from stored rows), `internal/service/tools.go` (snapshot hash via formatter, `Document.InputSchema` set), `internal/service/reload.go` (`ReloadDeps.IndexedTextMaxChars` plumbing at the `indexedToolRows` call), plus test call-site updates in `internal/service/durable_test.go`, `internal/service/embedding_test.go`, `internal/service/tool_metadata_test.go` only where the signature/hash changed. RED first: v1 vector still attached / schema-only case re-embeds. ACs: AC4, AC5, AC6, AC11. Validation (exit 0): `go test ./internal/service/ -count=1 -run 'TestV1VectorsInvalidatedOnUpgrade|TestSchemaOnlyChangeReusesVectorV2|TestToolsListWireByteIdenticalV2|TestSearchDegradesVisibly'` then `go test ./internal/service/ ./cmd/mcp-bridge/ -count=1`. Sweep check: `grep -rn 'ContentHash(' internal cmd` shows no v1 two-argument callers and no raw `RawName + "\\n" +` embedder concatenation remains. Blocked reporting: any additional text-construction site found outside the listed files is reported, not silently absorbed.
- TR1 (research, blockedBy: []) CodeReviewer review of this exact candidate. Read-only; `agentRoles: [code-reviewer]`.
- TR2 (research, blockedBy: []) Critic review, sequence-gated on the recorded TR1 observation for this revision (never a `blockedBy` edge). Read-only; `agentRoles: [critic]`.

Successful termination for T1-T3 requires every listed validation command passing with exit code 0 (planned commands, not observed results). Blocked tasks are unsuccessful; no conversational substitution. Decision log: coordinator-owned decisions file for `[AUTO-DECISION]` entries from section 3.

```json
{
  "projectionVersion": 1,
  "requirements": [{"id": "R1"}, {"id": "R2"}, {"id": "R3"}, {"id": "R4"}, {"id": "R5"}, {"id": "R6"}, {"id": "R7"}, {"id": "R8"}],
  "acceptance": [
    {"id": "AC1", "requirementIds": ["R1"], "ownerTaskIds": ["T1"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC2", "requirementIds": ["R2"], "ownerTaskIds": ["T1"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC3", "requirementIds": ["R2"], "ownerTaskIds": ["T2"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC4", "requirementIds": ["R3"], "ownerTaskIds": ["T3"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC5", "requirementIds": ["R4"], "ownerTaskIds": ["T3"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC6", "requirementIds": ["R5"], "ownerTaskIds": ["T3"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC7", "requirementIds": ["R6"], "ownerTaskIds": ["T1"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC8", "requirementIds": ["R1", "R7"], "ownerTaskIds": ["T1"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC9", "requirementIds": ["R1", "R7"], "ownerTaskIds": ["T1"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC10", "requirementIds": ["R5", "R7"], "ownerTaskIds": ["T1"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC11", "requirementIds": ["R8"], "ownerTaskIds": ["T3"], "method": "test", "requiredEvidenceKinds": ["test"]}
  ],
  "tasks": [
    {"id": "T1", "stage": "implementation", "status": "pending", "blockedBy": [], "requires": [], "effects": {"kind": "write", "paths": ["internal/search/search.go", "internal/search/bm25.go", "internal/search/formatter_test.go", "internal/search/search_test.go"]}, "acceptanceIds": ["AC1", "AC2", "AC7", "AC8", "AC9", "AC10"], "evidenceIds": [], "agentRoles": ["engineer"]},
    {"id": "T2", "stage": "implementation", "status": "pending", "blockedBy": ["T1"], "requires": [{"kind": "evidence", "id": "T1"}], "effects": {"kind": "write", "paths": ["internal/config/config.go", "internal/config/bounds.go", "internal/config/command.go", "internal/config/config_test.go", "internal/config/bounds_edge_test.go", "cmd/mcp-bridge/wiring.go", "cmd/mcp-bridge/serve.go"]}, "acceptanceIds": ["AC3"], "evidenceIds": [], "agentRoles": ["engineer"]},
    {"id": "T3", "stage": "implementation", "status": "pending", "blockedBy": ["T1", "T2"], "requires": [{"kind": "evidence", "id": "T1"}, {"kind": "evidence", "id": "T2"}], "effects": {"kind": "write", "paths": ["internal/service/index.go", "internal/service/embedding.go", "internal/service/tools.go", "internal/service/reload.go", "internal/service/durable_test.go", "internal/service/embedding_test.go", "internal/service/tool_metadata_test.go"]}, "acceptanceIds": ["AC4", "AC5", "AC6", "AC11"], "evidenceIds": [], "agentRoles": ["engineer"]},
    {"id": "TR1", "stage": "research", "status": "pending", "blockedBy": [], "requires": [], "effects": {"kind": "read", "paths": ["."]}, "acceptanceIds": [], "evidenceIds": [], "agentRoles": ["code-reviewer"]},
    {"id": "TR2", "stage": "research", "status": "pending", "blockedBy": [], "requires": [], "effects": {"kind": "read", "paths": ["."]}, "acceptanceIds": [], "evidenceIds": [], "agentRoles": ["critic"]}
  ],
  "envelopeTaskIds": ["T1", "T2", "T3"]
}
```
<!-- specdd:tasks:end -->
<!-- specdd:envelope:start -->
**Write set.** `internal/search/search.go`, `internal/search/bm25.go`, `internal/search/formatter_test.go`, `internal/search/search_test.go`, `internal/config/config.go`, `internal/config/bounds.go`, `internal/config/command.go`, `internal/config/config_test.go`, `internal/config/bounds_edge_test.go`, `cmd/mcp-bridge/wiring.go`, `cmd/mcp-bridge/serve.go`, `internal/service/index.go`, `internal/service/embedding.go`, `internal/service/tools.go`, `internal/service/reload.go`, `internal/service/durable_test.go`, `internal/service/embedding_test.go`, `internal/service/tool_metadata_test.go`.

**Read set.** Repository root; the ticket and evidence under `.omp/artifacts/discovery14/`.

**Effects.** read, write, test. No network in tests (fake embedding provider), no publish/deploy/schedule/credentials/infrastructure effects in T1-T3.
<!-- specdd:envelope:end -->
<!-- specdd:status:start -->
# Spec discovery-enrichment GH-14 ticket 01 indexed-text-v2 (r1)
Spec id: discovery-enrichment-01 Revision: r1
- revision **r1** \u2014 DRAFT (bootstrap, first revision; planning only, no implementation performed, no checks run by the planner).
- Objective: search-only indexed text gains the input-schema surface under a configurable per-document character budget, with a v2 formatter identity that invalidates all v1 cached vectors before serving.
- Ticket binding: GH #14, staged ticket `.omp/artifacts/discovery14/tickets/01-indexed-text-v2.md`, content digest sha256 ef3241b0fcdb25d1a0f66e1cae5c1a0e5f0cf38a665027db4982d7402cbc8fef; snapshot `.omp/artifacts/discovery14/issue.json` sha256 aa0fde343a6ea84801bbae918af00ca861a26502086dacbcd4c82ab98037f29a; parent GH #135, milestone discovery-enrichment. Tickets 02-07 (#15-#20) excluded.
<!-- specdd:status:end -->
<!-- specdd:acceptance:start -->
## 5. ACCEPTANCE CRITERIA

- AC1 [R1] Golden formatter output for a fixture tool whose property names, enum values and property descriptions contain tokens absent from name+description: rendered text equals the exact expected string (name line, description line, sorted property lines). Oracle: `TestFormatIndexedTextIncludesSchemaSurface` (internal/search, T1). Fails on v1.
- AC2 [R2] For budgets 256 and 4096 and a schema larger than both: rune count \u2264 budget, output at 256 is a rune prefix of output at 4096, no split runes, no trailing marker. Oracle: `TestFormatIndexedTextRespectsCharacterBudget` (T1). Distinct fixture/assertions from AC7.
- AC3 [R2] Config: absent `search.indexed_text_max_chars` loads and yields effective 4096 through Settings\u2192`search.Config`; present 1024 propagates as 1024; present 255 and 16385 are rejected at Parse with a `bound_range` diagnostic keyed `search.indexed_text_max_chars`; an existing minimal config without the key still loads (no new required key). Oracle: `TestIndexedTextMaxCharsConfig` (internal/config, T2).
- AC4 [R3] A durable v1 embedding row (v1 digest source-compatible fixture) plus the same tool definition: the serving snapshot attaches no vector for it, `missingVectors` lists it, and the re-embedded row carries the v2 content hash and `format_version` v2. Oracle: `TestV1VectorsInvalidatedOnUpgrade` (internal/service, T3). Counterexample built in: a row whose content hash matches v1 text but whose model digest predates v2 is still not served.
- AC5 [R4] Schema-only change invisible to the renderer (nested property added / top-level property `type` string\u2192integer, same name/description/enum): `DefinitionDigest` changes, `EmbeddingContentHash` unchanged, snapshot keeps the existing vector and the embedder is not called for that tool. Oracle: `TestSchemaOnlyChangeReusesVectorV2` (T3).
- AC6 [R5] `tools/list` response bytes for a fixed multi-tool fixture (including an enriched-schema tool) equal the pre-change golden byte string exactly. Oracle: `TestToolsListWireByteIdenticalV2` (internal/service, T3).
- AC7 [R6] Pathological formatter inputs: 10k-deep nested object inside a property, 100k-value enum, invalid JSON, non-object root, non-object `properties`, numeric/bool/null/object enum entries \u2014 every case returns \u2264 budget runes, terminates without panic, nested-only tokens absent, malformed cases render name+description only. Oracle: `TestFormatIndexedTextPathologicalSchemasBounded` (T1).
- AC8 [R1,R7] Keyword search (no provider) for a token occurring ONLY as a top-level property name (e.g. `logql`) returns that tool; a control tool sharing the description does not outrank it. Oracle: `TestSearchByPropertyNameOnlyV2` (T1).
- AC9 [R1,R7] Keyword search for a token occurring ONLY as an enum value (absent from name, description, property names and descriptions) returns that tool. Oracle: `TestSearchByEnumValueOnlyV2` (T1), distinct fixture/query from AC8.
- AC10 [R5,R7] Search result for an enriched tool: marshaled result's `description` equals the upstream description byte-for-byte, result contains no property-name/enum tokens beyond it, and the `tools/list` descriptor field set for the tool is exactly the pre-change set. Oracle: `TestSearchResultDescriptorNotGrownV2` (T1) \u2014 distinct payload (search result + descriptor field set) and assertions from AC6's full-response golden bytes.
- AC11 [R8] Post-upgrade snapshot with v1 vectors only and a failing embedder: `search_tools` answers in keyword mode, `degraded_reasons` contains `vectors_absent`, the property-name-only query still hits via BM25, and the response is valid JSON with the unchanged envelope keys. Oracle: `TestSearchDegradesVisiblyWhenVectorsInvalidAndEmbedFails` (T3).

<!-- specdd:ticket-correspondence:start -->
AC1 => 01-indexed-text-v2.md#AC-1 [R1]
AC2 => 01-indexed-text-v2.md#AC-2 [R2]
AC3 => 01-indexed-text-v2.md#AC-3 [R2]
AC4 => 01-indexed-text-v2.md#AC-4 [R3]
AC5 => 01-indexed-text-v2.md#AC-5 [R4]
AC6 => 01-indexed-text-v2.md#AC-6 [R5]
AC7 => 01-indexed-text-v2.md#AC-7 [R6]
AC8 => 01-indexed-text-v2.md#AC-8 [R1]
AC9 => 01-indexed-text-v2.md#AC-9 [R1]
AC10 => 01-indexed-text-v2.md#AC-10 [R5]
AC11 => 01-indexed-text-v2.md#AC-11 [R8]
<!-- specdd:ticket-correspondence:end -->
<!-- specdd:acceptance:end -->
<!-- specdd:evidence:start -->
## 3. EVIDENCE AND UNCERTAINTY

VERIFIED facts (read this pass; planner ran no builds/tests):
- Ticket/staged body and refiner C1-C6 map: `.omp/artifacts/discovery14/tickets/01-indexed-text-v2.md` (6 unchecked items = spec R1-R7 sources), `.omp/artifacts/discovery14/refiner-assessment.md` (READY, wording only; budget/default and formatter seam explicitly planner decisions).
- Formatter-v1 identity today: `internal/search/search.go:24` `FormatVersion = "v1"`; `:251` `ContentHash(rawName, description)` hashes version+name+description only; `:268` `Document.text()` = rawName+"\\n"+description; BM25 consumes it at `internal/search/bm25.go:17`.
- Duplicated v1 construction: embedder inputs `document.RawName + "\\n" + document.Description` (cmd/mcp-bridge/wiring.go:314) and its row hash (wiring.go:329); durable row hash (internal/service/index.go:24); snapshot reuse hash (internal/service/tools.go:667 snapshot; hash computed per binding); `missingVectors` documents carry no schema today (internal/service/embedding.go:32) while stored rows already persist `InputSchema` (internal/storage/snapshot.go Tool.InputSchema) \u2014 the schema needed for durable-path rendering is already in the row.
- Existing gates that make R3/R4 work without new machinery: model-digest filter in snapshot, digest+hash equality in `missingVectors`, whole-pass refusal in `mergeVectors` on hash mismatch, `core.DefinitionDigest` over canonical whole definition incl. input schema (internal/core/core.go:229), storage validation requiring only non-empty `format_version` (internal/storage/snapshot.go:407).
- Config machinery: search section fields/integer sets (internal/config/config.go "search" fields map), bounds table keyed by bare key (internal/config/bounds.go bounds map incl. existing search keys), `SearchSettings` + required-read `Command()` (internal/config/command.go:51), `searchSettings` mapping (cmd/mcp-bridge/wiring.go), `search.Config.withDefaults/validate` (internal/search/search.go). Existing neighboring bounds for scale: max_schema_bytes 262144, max_description_bytes 32768 (bounds.go).

[AUTO-DECISION] AD1 Config placement/default: `search.indexed_text_max_chars`, optional, default 4096, range 256..16384. Why: search section is the existing home; absent-legal avoids rejecting every existing config under the required-read `Command()` pattern; 4096/16384 bound per-document index+embedding input growth (worst case is operator opt-in). Consequence: operators must set the key explicitly to change the bound; truncation is otherwise silent (see section 7 exception).
[AUTO-DECISION] AD2 Formatter seam: single functions in internal/search; `Document` carries `InputSchema`. Why: search already owns identity/BM25; one renderer removes the three-site duplication that would otherwise drift. Consequence: `ContentHash` signature changes; all callers updated in T3 sweep.
[AUTO-DECISION] AD3 Character = rune, prefix truncation, sorted properties, top-level only, scalar-only enums. Why: deterministic golden output and cross-budget prefix invariant; nesting is the named pathological case. Consequence: schema order in the file does not affect output; non-string enum objects are invisible to search.
[AUTO-DECISION] AD4 Bump `FormatVersion` v1\u2192v2 (changes content hash AND model digest). Why: belt-and-braces invalidation at both existing gates. Consequence: first post-upgrade refresh re-embeds the whole catalog once.

UNKNOWNs (non-blocking): embedding providers' tolerance for 4096-rune inputs \u2014 existing provider error path degrades to keyword mode (AC11), so no fact blocks planning. No machine-readable blockers.

W09E risk matrix (evidence/counterexample per surface): Lifecycle \u2014 cold admission publishes v2 BM25 with vectors absent (existing buildStartup skips embed), refresh re-embeds, restart with v1 durable rows hits digest mismatch; counterexample walked: embedder failure after upgrade \u2192 AC11 keyword+`vectors_absent`, never v1 vector served. Shared state \u2014 three renderer consumers (BM25, embedder inputs, row/snapshot hashes) must share formatter+budget; competing-site counterexample: embedder using default while rows use configured budget \u2192 `mergeVectors` refuses the pass whole (safe degradation) and AC4/AC5 boundary tests catch it. Contract \u2014 R1-R8 \u2192 AC1-AC11 \u2192 T1-T3/TR1-TR2, each AC a distinct named oracle; ticket items retained 1:1 (section 5 correspondence). Authority \u2014 additive optional config key only; no wire, scope or role change; existing configs unaffected (AC3 absent case). Observability \u2014 section 7 (AC3 diagnostic, AC11 degraded visibility; exceptions stated). Repair closure \u2014 not applicable (bootstrap r1, no supplied findings).
<!-- specdd:evidence:end -->
<!-- specdd:observability:start -->
## 7. OBSERVABILITY

Affected components: search snapshot/BM25 (internal/search), refresh embedding pass (internal/service/embedding.go, cmd/mcp-bridge/wiring.go embedder), config load (internal/config). Implementing tasks: T2 (config diagnostic surface), T3 (degraded visibility after invalidation); T1's formatter emits nothing.

- Logging: NO new log events, fields, or severities. Exception \u2014 reason: the change adds no new emission surface; lifecycle/failure visibility already exists as (a) typed config diagnostics at load and (b) search response `mode` + `degraded_reasons` (`vectors_absent`, `embed_provider_unavailable`, internal/search/search.go reason constants). Consequence: per-tool truncation by the budget is not logged; the effective budget is operator-visible in config, and truncation is deterministic from config+schema. No credentials, tokens, schema payloads, or indexed text are logged by this change (none are today on these paths).
- Loki: exception \u2014 reason: no new structured log stream; existing observe.Logger JSON shipping (fields: timestamp/level/service/environment/version/event/message + operation IDs) is unchanged. Consequence: none new; existing retention/ingestion-failure handling applies untouched.
- Prometheus: exception \u2014 reason: no new metrics; search/embedding failure is already client-visible via degraded reasons and existing operations surface is unchanged. Consequence: no new alertable signal for re-embed storms; the one-time full-catalog re-embed after upgrade is bounded by catalog size and visible as a refresh, not metric-alarmed. Adding a metric would be new scope.
- Dashboards/alerts/tracing/health: exception \u2014 reason: no new component, endpoint, or long-lived handler state; formatter runs at index-build/snapshot time, not in request handlers, so no request-ID/transport-context concern arises. Existing readiness/operations checks cover the process unchanged.
- Verification tied to ACs: AC3 (T2) proves valid typed diagnostic JSON-shaped records for out-of-range budget and absent-key loading. AC11 (T3) proves failure visibility end-to-end (valid JSON response, keyword mode, `vectors_absent`, BM25 hit) when invalidation meets embedder failure \u2014 this is the log-delivery/metric-scrape analogue for this change: the signal travels the existing response/log paths unchanged, and no new delivery path is introduced to verify.
<!-- specdd:observability:end -->
<!-- specdd:release:start -->
## 8. RELEASE AND RECOVERY

Deployment: single bridge binary; config key optional, so deploy order is binary-then-config (key may be added any time; absent = default 4096). First refresh after upgrade re-embeds every tool once (bounded by catalog size \u00d7 budget); operators should expect one full embedding pass and keyword-mode search until it completes (cold admission does not embed). No migration step, no irreversible step.

Per-phase failure modes and rollback criteria:
- T1: formatter panic/misrender on adversarial schema \u2192 AC7 fixtures must pass before merge; rollback = revert internal/search changes (no persistent state touched).
- T2: optional key accidentally required (existing configs rejected) \u2192 AC3 absent-case must pass; rollback = revert config/wiring changes; configs with the new key are ignored by the old binary's strict unknown-key rejection \u2014 remove the key when rolling back binary.
- T3: a missed v1 text-construction site \u2192 symptom is whole-pass embedder refusal / absent vectors with visible degraded reasons (AC11 shape), never wrong vectors served; rollback = revert service/wiring changes. Rolling back the binary over v2 durable rows is safe: storage validation needs only non-empty `format_version`, next refresh recomputes v1 hashes and re-embeds v1.
- Reviews TR1/TR2: a blocking finding stops implementation dispatch for the affected clause until a planner revision closes it; rollback = candidate superseded, no code state.

Rollback trigger examples: provider rejects 4096-rune inputs fleet-wide (mitigate first by lowering `search.indexed_text_max_chars`, no rollback needed); pathological CPU in formatter (AC7 bound makes this a defect \u2192 revert T1).
<!-- specdd:release:end -->
<!-- specdd:critic:start -->
## 9. CRITIC HANDOFF

Highest-risk assumptions/decisions for review:
1. Three-site v1 duplication (design section 4): BM25 `Document.text()`, embedder concatenation (wiring.go:314), hash callers (index.go:24, tools.go snapshot, wiring.go:329), plus `missingVectors` documents lacking schema today. Challenge completeness of the caller sweep \u2014 a missed site degrades safely (mergeVectors refusal) but silently loses vectors; AC4/AC5/AC11 are the oracles.
2. AD1 optional-config decision vs the required-read `Command()` pattern: verify no existing config/test breaks and that absent\u21920\u2192default is honored identically by snapshot, rows, and embedder (raw value passed everywhere). Counterexample: any consumer applying defaults twice differently still converges because the formatter normalizes \u22640 to default.
3. AD4 double invalidation (content hash + model digest via FormatVersion): confirm no other consumer pins v1 digest strings (storage fixtures with literal "v1" are storage-layer and intentionally untouched).
4. Cold-admission window: v2 BM25 serves immediately, vectors absent until first refresh \u2014 confirm this satisfies "re-embedded before it can be served again" reading (vector serving), critic target.
5. Enum scalar rendering vs tokenizer: numeric enums like `3.14` tokenize in pieces; golden pins behavior \u2014 acceptable per ticket (values present), challenge if misleading.
6. Property sort is byte-wise, ignoring schema order: deterministic but order-blind; challenge only if a reason emerges to preserve declaration order (Go map decode cannot reliably).

Missing coverage to probe: provider batch limits at max budget; budget change between restarts re-embedding only truncated tools (by construction \u2014 hash equality); rollback with the new YAML key present (strict unknown-key rejection on old binary \u2014 documented in section 8, not tested in ACs).
<!-- specdd:critic:end -->
<!-- specdd:ledger:start -->
- History ledger: .omp/plans/spec-history/discovery-enrichment-01.jsonl
<!-- specdd:ledger:end -->