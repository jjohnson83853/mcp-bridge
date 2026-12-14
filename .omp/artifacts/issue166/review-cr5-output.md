## Code Review Summary

**Mode/pass:** specification, repair. **Candidate:** `.omp/artifacts/search-readonly-hint-r20-spec-r1.md` (input sha256 `4298…2951`), candidateId `search-readonly-hint-r21` r1, author planner. **Binding:** prior retained `8d34…99c2`, ticket `d993…06ba`, CR4 output `a3b0…a2e`, `delta-r20-completed.json`.
**Files inspected:** candidate artifact; delta; CR4 output; HEAD-ca20b67 sweep of `cmd/mcp-bridge/*_test.go` and `internal/**/*_test.go` (serve_test, serve_oauth, hybrid reload/exposure/reveal/lifecycle, prompts_pagesize, endpoint_rebind, upstream_restart, authorization, result_paging, tools_test, progressive_session, tools_publish_atomic, tool_metadata, progressive_concurrency_lifecycle, builtin_guidance, name_grammar, discovery_paging, observe/httpdiagnostics).

**Total Issues:** 0 — CRITICAL 0 · HIGH 0 · MEDIUM 0 · LOW 0.

### Closure Evidence (independently verified)
- **CR4-F1-a closed.** `cmd/mcp-bridge/serve_test.go` is in T4 effects (line 74), T4 prose with test name and `len(listed.Tools) != 5` at `:618-619` (line 46), AC12 T4-owned list (line 105), envelope (line 84). HEAD confirms the pin at `serve_test.go:618`; its config has one server and no pins, so six builtins is the sole change.
- **CR4-F1-b closed.** `serve_oauth_test.go` in the same four places; HEAD confirms `record["exposed_tools"] != float64(5)` at `:449-450` and `:500-501`; `:1723-1756` only checks three schemas (no count pin), so no unlisted break.
- **CR4-F1-c closed.** T5 effects are exactly `README.md` + `receipt_T5.json` (line 75), prose agrees (line 47), and `discovery_paging_test.go` is absent from T4 effects/prose/envelope while present under T3 (lines 74, 46, 84, 105). AC12 states the two stage-distinct `tools_test.go` assertions (compact-hit T3 vs schema-map T4), so the file is not double-owned per pin edit. Envelope union matches the T1–T6 projection; `requires: []` / `evidenceIds: []` intact for all tasks.

### Sweep Result (falsifiability check)
- Exact search-shape pin: only `tools_test.go:1204` (`len(row) != 3`, T3).
- Exact builtin name/map sets: `progressive_reveal_test.go:399-403,438-443,498`, `lifecycle:279-296`, `tools_test.go:514-532`, `tool_metadata_test.go:108,114`, `tools_publish_atomic_test.go:50,56`, `progressive_session_test.go:180`, `progressive_concurrency_lifecycle_test.go:662,697,714`, `serve_hybrid_reload_test.go` counts 6/7/6 — all T4.
- Description pins: `builtin_guidance_test.go:17,55-58` and `serve_hybrid_metadata_test.go:149-151,453,456` — T3.
- Unlisted-but-safe: `prompts_pagesize_serve_test.go:101-151` asserts only that core tools are present (subset); `authorization_test.go:276`, `serve_upstream_restart_test.go:115`, `serve_endpoint_rebind_test.go:30-70`, `result_paging_integration_test.go:538` are name/presence checks; `name_grammar_test.go:144-168` Cut-splits around the pinned clause, so the inserted `read_only` clause cannot break it.
- `httpdiagnostics_test.go:642/:650,:748/:763` are unit-level literal `ContributeExposedTools(...,5)` inputs, correctly declared untouched — no derived tools/list count.
- No further unowned exact-inventory pin found in any category.

### Open Questions
None requiring a decision.

### Limits
Read-only toolset: no shell, no hashing, no `go test`; packet sha256 values were not recomputed, only consumed from the dispatch/inputs. Line anchors are from HEAD ca20b67 as read; implementation HEAD may advance. Static inspection only; no runtime diagnostics claimed.

### Positive Observations
- The third repair converged: the pin ledger is now falsifiably enumerated and every exact-inventory pin has a named stage owner.
- Correctly distinguishes derived-from-`tools/list` counts (must move to six) from unit-level literal contributions (must not), avoiding an over-broad write grant.
- T5 is genuinely narrowed to README + receipt, eliminating the prior double-ownership ambiguity.

### Recommendation
APPROVE