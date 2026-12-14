## Code Review Summary

**Candidate:** `.omp/artifacts/issue166/spec-r1.md` (search-readonly-hint-r1b, r1, author planner)
**Mode/Pass:** specification / initial · **Files inspected:** 14 (spec, ticket, refiner, 11 Go files + go-sdk v1.8.0)

### Issues

[CRITICAL][spec-blast-radius] Authorized effects omit tests that pin the exact changed surfaces — Confidence: HIGH
File: internal/service/progressive_concurrency_lifecycle_test.go:697 (also :731,:741); internal/service/discovery_paging_test.go:116-123
Issue: `len(builtinTools) != 5` and traversal totals `1055` are hard-pinned, and the search paging golden spells each result as exactly `{"description","score","tool_name"}`. Adding the sixth builtin and a per-result `read_only` breaks both. Neither file appears in T4/T5 effects (spec-r1.md:40-41).
Consequence: T5/T6 `go test ./...` fails, or the engineer must write outside the envelope (S17 violation).
Fix: add both paths to T4/T5 effects and extend AC12 with the six-builtin count/total expectations.

[HIGH][contract-contradiction] AC3 "patch value of JSON null yields null" is unachievable — Confidence: HIGH
File: spec-r1.md:90; internal/config/tool_metadata.go:105-138,:172-189; internal/core/tool_metadata.go:88-107
Issue: config shape gates and `ToolMetadata.Validate` both reject non-boolean annotation hints, so `readOnlyHint: null` never loads; `deriveToolMetadata` cannot produce it, and describe then falls back to source (tools.go:955-968), yielding the source value, not null.
Fix: delete the patch-null clause or scope it to a fixture bypassing config validation and state the source-fallback expectation.

[HIGH][semantics] R1's wire-null clause contradicts AD2's presence-only capture — Confidence: HIGH
File: spec-r1.md:6 vs :22; go-sdk mcp/protocol.go:1955-2013
Issue: `readOnlyHint` is a bare `bool` with no `UnmarshalJSON`; wire `null` decodes to `false`. AD2 records only key presence, so a present-but-null key survives correction as `false`, violating R1 and R3's "no hop synthesizes false". No AC exercises it.
Fix: capture the raw value kind and delete on null, or remove the null clause from R1.

[HIGH][lifecycle] Capture facts are not scoped to one discovery — Confidence: HIGH
File: internal/upstream/runtime.go:131-163; internal/upstream/dedicated.go:79-165; spec-r1.md:22,:28
Issue: the capture map lives on `ServerClient` and `Discover` is reused across refreshes; AD2 defines no reset/epoch. On overflow/miss the promised "legacy fallback" instead reuses a prior discovery's facts for the same tool name, applying stale presence to current bytes/revision.
Fix: reset or epoch-tag facts per `Discover`; consult only facts recorded in the current attempt.

[MEDIUM][testability] Chunk-wise capture parsing is unsound and unenforced — Confidence: MEDIUM
File: spec-r1.md:22,:124
Issue: AD2 parses "after each read chunk", yet `Discover` corrects inline after `ListTools` returns; incremental parse can publish partial per-response facts. T1 only requires the fixture to exercise the framing it returns, so single-Read fakes leave chunk-boundary bugs GREEN.
Fix: specify per-response parse at EOF over the accumulated buffer, and require the fixture to split JSON and SSE bodies across reads.

[MEDIUM][rationale-accuracy] AD4's "only accessible raw seam" justification is overstated — Confidence: HIGH
File: spec-r1.md:18,:26; go-sdk mcp/client.go:1135-1152; mcp/shared.go:115
Issue: public `AddReceivingMiddleware(MethodHandler)` with `MethodHandler(ctx, method, req) (Result, error)` and public `*mcp.ListToolsResult` are nameable from bridge code. The tee is still justified (middleware sees decoded structs), but the stated reason is false for a load-bearing decision.
Fix: reword to "middleware preserves presence-loss; only the transport exposes raw bytes".

[MEDIUM][testability] AC9 does not name its describe_tool oracle — Confidence: MEDIUM
File: spec-r1.md:96
Issue: describe_tool emits no flat `read_only`; AC9 must pin `metadata.annotations.readOnlyHint` vs `upstream_metadata` precedence or the test risks re-deriving with the same helper (tautology).
Fix: name the oracle field and the case where neither block is emitted (null).

[LOW][editorial] AC6 "search/dashboard-free effective value" is ambiguous/typo (spec-r1.md:93).

### Positive Observations
- AD2's delete-from-struct-marshal correction preserves unknown-key tolerance where verbatim raw storage would regress discovery.
- `eligible()` insertion point is correct: filtering at search.go:505-560 precedes fuse/limit and `match_count = len(fused)`, so AC5's oracle genuinely fails post-limit implementations.
- Precedence list matches describe_tool exactly (tools.go:947-968), including derive-error source fallback; T1's BLOCKED-not-collapse rule is sound.

### Limits
Read-only toolset granted: I could not run `go test`, `spec-lint`, or Git; SDK claims were verified by direct module-source reads.

### Recommendation
REQUEST CHANGES