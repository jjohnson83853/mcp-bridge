## Code Review Summary

**Mode:** specification, initial. Candidate: `.omp/artifacts/discovery16/spec-r1.md` (r1, sha256 `27954d4f…9907b`). Source verified against cited HEAD anchors in working tree (`b30c3222`); no tests/builds/git run (read-only review).

**Files Reviewed:** 8 (spec, ticket, refiner, search.go, tools.go, tool_metadata.go, catalog/schema.go, carrying tests)
**Verdict (PASS/REVISE/FAIL):** REVISE
**Total Issues:** 7

### By Severity
- CRITICAL: 0
- HIGH: 2
- MEDIUM: 3
- LOW: 2

### Issues

[HIGH][contract-completeness] Advertised `search_tools` schema omits new inputs
File: `internal/catalog/schema.go:35-61`, `internal/service/tools.go:309`; spec write set
ID: CR-S1
Confidence: HIGH
Issue: `SearchToolsInputSchema` declares `additionalProperties:false` with only `query/top_k/servers/read_only`. The spec adds `read_only_only`, `exclude_servers`, `kind` as wire inputs but its write set excludes `internal/catalog/schema.go` and `catalog_test.go`. Clients/LLMs using the advertised MCP tool schema cannot discover or validate the new fields.
Fix: Add `schema.go` + `catalog_test.go` to the write set; declare `read_only_only` (boolean), `exclude_servers`/`kind` (bounded string arrays, `ServerIDPattern`/enum), reconcile `uniqueItems` with duplicate tolerance. If description changes, include pinned tests `builtin_guidance_test.go:18,56,65` and `cmd/mcp-bridge/serve_hybrid_metadata_test.go:149,449,453,456`.

[HIGH][test-impact] Exact paging golden breaks outside write set
File: `internal/service/discovery_paging_test.go:109-118`; `internal/service/tools_test.go:1249`
ID: CR-S2
Confidence: HIGH
Issue: Adding required `kind` to each result changes the exact 4-field golden rows. Planned T2 validation `go test ./internal/service/ -count=1` will fail, and `discovery_paging_test.go` is not in the write set (so the engineer cannot fix it without exceeding scope).
Fix: Add `discovery_paging_test.go` to T2/write set; pin golden rows to include `"kind":"tool"`. Also name the `tools_test.go:1249` exact-field pin in T2 (it is in write set).

[MEDIUM][spec-contradiction] R5 "no unauthorized count" vs full-snapshot `servers[].tools`
File: spec R5 + Authorization reconciliation ("no unauthorized … count … becomes visible"; "counts exposed to the principal") vs Design "tools count keeps full-snapshot count"
ID: CR-S3
Confidence: HIGH
Issue: Under policy-enabled filtering, a visible server row (`tools.go:766-782`) still reports the snapshot `Tools` count including unauthorized tools, contradicting R5's no-unauthorized-count statement.
Fix: Qualify R5 to exclude pre-existing `servers[].tools` counts (consistent with AC-4 unchanged field meaning), or decide to suppress/recompute them and add an oracle; record the choice explicitly.

[MEDIUM][contract-ambiguity] Direct-Go non-nil empty `Kinds` unpinned
File: spec wire/eligibility/T1; `internal/search/search.go:203-247,699-731`
ID: CR-S4
Confidence: HIGH
Issue: Wire `kind:[]` normalizes to nil ("all kinds"), and `eligible` filters "when `Kinds` non-nil", so direct-Go `Request{Kinds: []string{}}` could mean empty set or all kinds. Spec pins non-nil-empty rejection for `ExcludeServers` (mirroring `Servers` in `admit`) but is silent for `Kinds`.
Fix: Pin `admit` behavior for non-nil-empty `Kinds` (e.g. `invalid_filter`, mirroring `Servers`) or normalize, and add an oracle.

[MEDIUM][test-coverage] AC1 oracle omits some R1 wrong-type rejections
File: spec R1/AC1; refiner missing-coverage watchpoints
ID: CR-S5
Confidence: HIGH
Issue: R1 requires wrong JSON types rejected as `invalid_arguments`; AC1 enumerates only scalar-`kind` type rejection. Non-bool `read_only_only` and wrong-type `exclude_servers` (non-array / non-string element) are not oracled.
Fix: Add decoder assertions for `"read_only_only":"true"`, `"exclude_servers":"alpha"`, `"exclude_servers":[1]`, and non-string `kind` element.

[LOW][evidence-accuracy] Second production `search.Document` construction site
File: `internal/service/embedding.go:45`; spec Evidence/T1
ID: CR-S6
Confidence: HIGH
Issue: Spec says production documents are built only in the service snapshot; `missingVectors` also builds `search.Document` (for embedding input). Benign (not indexed; `""` reads as tool) but T1's blocked-reporting premise is inaccurate.
Fix: Note `embedding.go:45` as non-indexed and needing no `Kind` stamp.

[LOW][determinism] Compound invalid `kind`/overlap precedence unpinned
File: spec wire contract / `admit`
ID: CR-S7
Confidence: MEDIUM
Issue: Bounds-before-overlap is pinned only for server lists; ordering of `kind` bound/value checks versus overlap/configured-name checks is unspecified, so error messages for multi-invalid requests can vary.
Fix: Pin full decoder and `admit` validation order with a compound-invalid oracle.

### Positive Observations
- Pointer/null/absent semantics, bounds rejection, and overlap-before-configured-name ordering mirror the existing strict decoder and `admit` cleanly.
- `read_only_only` tri-state conjunction avoids null-document ambiguity; `""`→`tool` default preserves existing fixtures; per-call authorization predicate avoids shared-searcher cross-principal leakage.

### Open Questions
- Whether `search_tools` guidance text should be updated is unresolved because it triggers multiple pinned-description tests outside the write set (see CR-S1).

### Recommendation
REQUEST CHANGES