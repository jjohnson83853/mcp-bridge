## Code Review Summary

**Mode/pass:** specification, repair (CR1/unit 3). **Candidate:** `.omp/artifacts/issue166/spec-r1.md` (147 lines; prior `…64c0277d.md` sha256 64c0277d…). **Files inspected:** candidate artifact; ticket; `delta-r18-completed.json`; `review-cr3-output.md`; HEAD ca20b67: `cmd/mcp-bridge/serve_test.go`, `cmd/mcp-bridge/serve_oauth_test.go`, `cmd/mcp-bridge/serve_hybrid_{exposure,reload,progressive_reveal,progressive_reveal_lifecycle,metadata}_test.go`, `internal/service/{session_exposure.go,tool_metadata_test.go,progressive_concurrency_lifecycle_test.go,name_grammar_test.go,builtin_guidance_test.go,discovery_paging_test.go}`, `internal/observe/httpdiagnostics.go`, `internal/catalog/schema.go`, `internal/service/tools.go`.

**Total Issues:** 3 — CRITICAL 0 · HIGH 2 · MEDIUM 0 · LOW 1.

### Issues

[HIGH][ledger-state-drift — reopens CR3-F1 / CR2-F1] Fourth exact-inventory pin unowned: `serve_test.go`
File: `cmd/mcp-bridge/serve_test.go:618-619`
ID: CR3-F1-a
Confidence: HIGH
Issue: `TestServeCompositionRootServesCatalogAndSurvivesReload` asserts `if len(listed.Tools) != 5 { t.Fatalf("advertised %d tools; want exactly 5") }`. Its config (`writeBridgeConfig(... {{id:"alpha"}})`, `serve_test.go:552-570`) has no pins, so `tools/list` is the five builtin descriptors (`internal/service/session_exposure.go:336-337` appends `builtinTools`). T4 registers `list_catalog` as the sixth builtin, so this assertion becomes 6≠5. `cmd/mcp-bridge/serve_test.go` appears in **no** task effect line — T4 owns only four `cmd/mcp-bridge` files (`.omp/artifacts/issue166/spec-r1.md:74`), T5 owns none (`:75`). Consequence: T4's declared validate `go test … ./cmd/mcp-bridge/ -count=1` (`:46`) and T5's `go test ./... -count=1` (`:47`) both fail inside the authorized envelope; the envelope claim "named here in full" (`:84`) and AC12's "every pin file named under exactly one owning task" (`:105`) are false.
Fix: add `cmd/mcp-bridge/serve_test.go` to T4 effects (five→six count), name it in T4 prose, AC12's T4-owned list and the envelope enumeration.

[HIGH][ledger-state-drift — reopens CR3-F1 / CR2-F1] Fifth pin unowned: `exposed_tools == 5` in `serve_oauth_test.go`
File: `cmd/mcp-bridge/serve_oauth_test.go:449-450, 500-501`
ID: CR3-F1-b
Confidence: HIGH
Issue: `TestInboundObservabilityWire` (uses `startOAuthHarness(t,"alpha","beta","gamma")`, no pins, `:388`) asserts `openAIRecord["exposed_tools"] == 5` and `recoveryRecord["exposed_tools"] == 5`. That value is `len(result.Tools)` of `tools/list` (`internal/observe/httpdiagnostics.go:384-399` ← `internal/service/session_exposure.go:139`). Sixth builtin ⇒ 6, both assertions fail (`t.Errorf`). File is unowned by every task. Same consequence as CR3-F1-a.
Fix: add `cmd/mcp-bridge/serve_oauth_test.go` to T4 effects with the 5→6 diagnostic-count expectation; name it in T4 prose/AC12/envelope.

[LOW][statement-contradiction] "Single owning task per pin file" contradicted by effect grants
File: `.omp/artifacts/issue166/spec-r1.md:75,84,105`
ID: CR3-F1-c
Confidence: HIGH
Issue: AC12 (`:105`) says every pin file is named "under exactly one owning task"; T5 prose (`:47`) says those files are verify-only, "no T5 edit". Yet T5's write effects (`:75`) grant `builtin_guidance_test.go`, `tools_test.go`, `tools_publish_atomic_test.go`, `progressive_session_test.go`, `tool_metadata_test.go`, `progressive_concurrency_lifecycle_test.go`, `discovery_paging_test.go`; T4 (`:74`) also grants `discovery_paging_test.go` (T3-owned). Overlapping grants are permissive, so no check fails, but a one-writer-per-pin audit would flag T5, and the prose's "silently absorbed here" prohibition is unenforced by the envelope.
Fix: trim T5's effect list to `README.md` + `receipt_T5.json` (or restate the claim as "one editing task per pin, read/verify access allowed"), and drop `discovery_paging_test.go` from T4.

### Closure evidence
- **CR3-F2 CLOSED** (`:12`): refiner digest now `017817cbbcb83ccebeca5957cf57e7a2a2cd3661c5ade7a46aa627bd679cd829`, matching the bound digest. Digest value itself unverified (no hashing tool).
- **CR3-F1 NOT CLOSED**: the five CR3-named files are now owned (T3 `serve_hybrid_metadata_test.go` at `:73`; T4 `tool_metadata_test.go` + four `cmd/mcp-bridge` files at `:74`), but the sweep finds two further unowned six-builtin pins (CR3-F1-a/-b), which refutes the delta's "named here in full".
- CR3's third LOW (T5 claiming T3 work) CLOSED: `:47` now marks the paging golden "verify only … no T5 edit".
- CR3 F-a `receive`/F-b: T3/T4 prose matches effects; `requires:[]`/`evidenceIds:[]` intact in all six tasks (`:71-76`); all six receipt paths preserved; validate commands include `./cmd/mcp-bridge/` at T3/T4 and `./...` at T5.
- Search-description pins: only `serve_hybrid_metadata_test.go:149,449,453,456` and `internal/service/builtin_guidance_test.go:17,55,65`; both T3-owned. `name_grammar_test.go:153-164` cuts at the pinned clause rather than pinning whole text, so AD3's "insert before the pinned clause, do not edit this file" holds.
- Search-result shape pins: only `discovery_paging_test.go:116` and `tools_test.go` compact-hit, both T3-owned; `serve_oauth_test.go:1723-1756` selects named tools without an exact property/count assertion, so T2's schema change is safe there.

### Open Questions
[HIGH] Do any *other* assertions derive from `exposed_tools`/advertised-count indirectly?
File: `internal/observe/httpdiagnostics_test.go:650,677,748`
Confidence: LOW
Issue: those instances pass literal counts to `ContributeExposedTools`, so they are unit-level and safe; flagged only because the same metric surfaces in `logging_contract_test.go`. Worth a one-line confirmation during T4.
Fix: none required if literals are local.

### Positive Observations
- AD5 exception remains threaded coherently; AC9/AC12 wording is now specific enough to test.
- T4's explicit per-file ownership of the four hybrid pins plus `tool_metadata_test.go:108,114` and `progressive_concurrency_lifecycle_test.go:697` is accurate against HEAD and fixes most of CR3-F1.
- T5 prose now correctly defers all pin edits and names `./...` as covering `cmd/mcp-bridge`.

### Limits
Read-only toolset: no shell, no hashing, no `go test`; digests taken from the dispatch list; no runtime diagnostics claimed. Sweep covered all `*_test.go` under `cmd/mcp-bridge` and `internal` for builtin-count, tool-name-map, `exposed_tools`, exact-search-result-shape and description-string pins.

### Recommendation
REQUEST CHANGES