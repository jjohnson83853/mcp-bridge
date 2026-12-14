## Code Review Summary
**Mode:** specification, repair pass. Candidate `.omp/artifacts/discovery-enrichment-spec-r2.md` (r2), staged ticket, refiner, prior CR. Read-only; no shell/tests/LSP. No r2 `spec-review-scope` packet exists, so all changed sections were reviewed.

**CR-R1-01..07 closure:** 01—statement fixed and the 45-byte/33+`...` literal verified against `tools.go:1742-1820`, but its oracle is misplaced (CR-R2-03). 02—BM25 pin verified (`bm25.go:17`, `search.go:403`, AC2), embedder-side oracle gap (CR-R2-04). 03—accessor+AC3(b) verified; AC3(a) propagation oracle gap (CR-R2-05). 04—closed (`serve_oauth_test.go:1381,1386,1391`; `embedding_env_durable_test.go:51`). 05—closed (`MaxIndexedSchemaBytes` cap + AC7; `max_schema_bytes` has only config/test consumers). 06—closed (single rule; see LOW note). 07—closed (`reconcile.go:147-149`; unconditional call `reload.go:865`; startup skips fillVectors `reload.go:904-907`). Anchors verified: `search.go:24/71/122/251/268/403`, `wiring.go:307/314/329/376`, `serve.go:186/307`, `index.go:24`, `embedding.go:32`, `tools.go:683`, `command.go:51`, `config.go:698/992`, `bounds.go:122`, `snapshot.go:407-408`.

### Issues
[HIGH][task-graph] T1 signature change breaks service; T2 validation cannot pass
File: spec tasks T1/T2; `internal/service/index.go:24`, `tools.go:683`, `cmd/mcp-bridge/serve.go` (T2 validation builds `./cmd/mcp-bridge/`).
ID: CR-R2-01 Confidence: HIGH
Issue: T1 makes `ContentHash` 4-arg, but its service callers are owned by T3. T2's `go test ./cmd/mcp-bridge/` compiles `internal/service` with 2-arg calls → exit ≠ 0; T1's search-only validation hides it.
Fix: add `index.go`/`tools.go` (with budget plumbing) to T1 or T2 write set, or merge/reorder tasks; add `go build ./...` to T1/T2 validation.

[HIGH][task-graph] `ReloadDeps.IndexedTextMaxChars` ownership crosses T2/T3
File: spec T2 prose (`serve.go`; `ReloadDeps.IndexedTextMaxChars`); `internal/service/reload.go:24`.
ID: CR-R2-02 Confidence: HIGH
Issue: T2 populates the field in `serve.go:300-318`, but the struct is declared in `reload.go` (T3 write set); T3 does not own `serve.go`. No ordering compiles in-envelope.
Fix: move the `reload.go` field to T2's write set, or move the `serve.go` plumbing to T3.

[HIGH][verifiability] AC10 oracle cannot run at its owner task
File: spec AC10/T1; `internal/service/tools.go:1747,1776,1807-1820`.
ID: CR-R2-03 Confidence: HIGH
Issue: AC10's named oracle `TestSearchResultDescriptorNotGrownV2` is in `internal/search` (T1), but `boundSearchDescription`/`normalizeSearchDescription` and the `tools/list` descriptor live in `internal/service`; `search` cannot import `service`, and T1's write set has no service files. No task runs AC10's oracle.
Fix: split AC10 into search-layer (`Result.Description` stays upstream, no schema leak) and service-layer (marshaled description literal + descriptor field set); assign the service half to T3 and add `internal/service/tools_test.go` to its write set/envelope.

[MEDIUM][coverage-gap] AC5 never asserts mergeVectors acceptance / production embedder budget
File: spec AC5 (budget clause), W09E shared-state row; `internal/service/embedding.go:66-80`; `cmd/mcp-bridge/wiring.go:307`.
ID: CR-R2-04 Confidence: HIGH
Issue: AC5 asserts only "embedder called for it". Service tests use a fake embedder; the production closure (T2) is never tested at a non-default budget, so a wiring-vs-row budget divergence refuses the pass silently (`mergeVectors`) while AC5 stays green. W09E's claim that AC4/AC5 catch it is unsupported.
Fix: assert the merged snapshot carries a vector whose `ContentHash` equals the 256-budget row hash, plus a cmd-level test passing 256 through `searchSettings` into `embedder` and comparing to `search.ContentHash`.

[MEDIUM][verifiability] AC3(a) propagation clause unobservable at its oracle
File: spec AC3(a)/T2; `cmd/mcp-bridge/wiring.go:376`.
ID: CR-R2-05 Confidence: HIGH
Issue: `TestIndexedTextMaxCharsConfig` is in `internal/config`, which cannot see package-main `searchSettings`, yet AC3(a) asserts Settings→`search.Config` propagation.
Fix: split the oracle (config raw-value test + cmd mapping test) or drop the propagation clause.

[MEDIUM][coverage-gap] Numeric enum "literal as-is" has no exact-output oracle
File: spec design rendering contract; AC1/AC7.
ID: CR-R2-06 Confidence: MEDIUM
Issue: AC1's fixture does not pin a precision-sensitive number; a `float64` round-trip would silently change spelling and all named ACs still pass.
Fix: include e.g. `9007199254740993` in AC1's golden fixture.

### Open Questions
- [LOW] AC11 names `vectors_absent` (`search.go` branch requires non-nil Provider; nil yields `embed_provider_unavailable`) — pin non-nil Provider in the fixture.
- [LOW] Section 8 "ignored by the old binary's strict unknown-key rejection" contradicts itself; old binary rejects the document (`config.go:699`).
- [LOW] Ticket AC-10 wording vs spec AC10's bounded-projection correspondence should note the interpreted reading.
- [LOW] T3 write set omits `tools_test.go`, the natural home for AC6/AC10 (see CR-R2-03).
- [LOW] `EffectiveIndexedTextMaxChars` clamps 1..255 up to 256, so output may exceed a raw caller value; production config bars it but R2 wording could name the effective budget explicitly.

### Positive Observations
- Three-site v1 construction inventory is complete; `Document` construction sites and all `ContentHash` callers were re-verified against HEAD.
- BM25 budget source, rune-prefix determinism, and Reconcile/startup invalidation lifecycle are accurately anchored and internally consistent.

### Recommendation
REQUEST CHANGES