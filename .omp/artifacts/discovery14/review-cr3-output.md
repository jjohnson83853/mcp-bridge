## Code Review Summary
**Mode:** specification, repair pass 2. Candidate: `.omp/artifacts/discovery-enrichment-r3-spec-r3.md` (r3, digest bound by `review-scope-r3.json` next.sha256 `367f5df…`). The dispatched path `.omp/artifacts/discovery-enrichment-spec-r3.md` does not exist; I reviewed the bound artifact and all changed regions. Read-only; no builds/LSP.
**Files reviewed:** candidate r3, ticket 01, CR-R2 ledger, HEAD `search.go`, `bm25.go`, `index.go`, `tools.go`, `reload.go`, `embedding.go`, `serve.go`, `wiring.go`, `config.go`, `bounds.go`, `command.go`, `reconcile.go`, `snapshot.go`, `core.go`.
**Total issues:** 3 (CRITICAL 0, HIGH 0, MEDIUM 2, LOW 1)

**CR-R2-01..10 closure:** 01 closed — non-test `ContentHash` callers are exactly `index.go:24`, `tools.go:683`, `wiring.go:329`; all in T1 write set plus `go build ./...` at T1/T2. 02 structurally closed — `reload.go:24`, `serve.go:300-313`, `reload.go:899` pass-through all T3 (see CR-R3-02/03). 03 closed — `Result.Description` exists (`search.go:298-302`); `tools/list` is built in `internal/service/inbound.go:1502`, so `tools_test.go` (T3) can serve AC10(b)/AC6. 04 partially — AC5 cmd half and merged-hash assertions are feasible (`embedding.go:60`), but see CR-R3-01. 05 closed — `searchSettings` (`wiring.go:376`) is cmd-observable; AC3 (a1)/(a2)/(b) split valid. 06 closed — AC1 pins `9007199254740993`; RawMessage rendering feasible. 07 closed — `search.go:453-458` branch semantics verified. 08 closed — section 8 now states the old binary rejects the whole config while the key is present. 09 closed — correspondence note present; AC-10 text matches ticket. 10 closed — R2/AC3(b) name the effective budget and clamp-up.

### Issues
[MEDIUM][r-ac-coverage-gap] ReloadDeps budget population has no oracle
File: spec T3/AC5; `cmd/mcp-bridge/serve.go:300-313`; `internal/service/reload.go:899`
ID: CR-R3-01 (residual of CR-R2-04) — Confidence: HIGH
Issue: AC5's T3 oracle injects `deps.IndexedTextMaxChars` directly and AC5's cmd half calls `embedder()` directly; AC3(a2) only covers `searchSettings`. Nothing observes `serve.go` populating the new `ReloadDeps` field. If omitted, rows hash at the 4096 default while snapshot/embedder use the configured budget → `mergeVectors` refuses the whole pass → permanently vector-less keyword search at any non-default budget, with no AC failing. The design's "no ordering leaves a field undeclared or unpopulated" overclaims.
Fix: add a cmd-level oracle over a refresh (or an extracted `ReloadDeps` constructor) asserting `deps.IndexedTextMaxChars == settings.Search.IndexedTextMaxChars`, or make AC5's cmd half assert a 256-budget vector is published.

[MEDIUM][statement-contradiction] T2 serve.go scope contradicts itself
File: spec T2; `cmd/mcp-bridge/serve.go:307` (inside literal 300-313)
ID: CR-R3-02 — Confidence: HIGH
Issue: T2 must edit "serve.go:307 ONLY" yet "must not touch the serve.go ReloadDeps literal"; line 307 (`Embed: embedder(...)`) is inside that literal.
Fix: reword to "T2 may change only the `Embed:` argument expression at serve.go:307; add/remove/reorder no ReloadDeps fields".

[LOW][stale-citation] Two anchors off
File: spec design/T3/evidence — ID: CR-R3-03 — Confidence: HIGH
Issue: `serve.go:300-318` — literal ends 313 (314 is `LoopOptions.Interval`); "withDefaults applied at `search.go:368`" — call is 367, 368 is `validate()`.
Fix: correct ranges/lines.

### Open Questions (low-confidence, non-blocking)
[HIGH mechanics] T1/T2 interim state: `indexedToolRows` hashes `def.InputSchema` while `missingVectors` supplies `InputSchema` only in T3, so every refresh between T1 and T3 is refused whole. Gates still pass (T2's durable fixture schema `{"type":"object"}` has no `properties`; no cmd test asserts vectors/mode). Disclosed as safe degradation; consider moving the one-line `embedding.go` change into T1.
Confidence: LOW that the two-task window is acceptable.

### Positive Observations
- Non-test caller sweep is complete; every migrated line is in T1/T2/T3 write sets and envelopes.
- AC5 merged-row hash and AC10 45-byte/33-byte-prefix+marker arithmetic verified against `tools.go:1740-1790`.
- Gate-0 reconcile lifecycle and AC11 non-nil Provider branch are accurately anchored.

### Recommendation
REQUEST CHANGES