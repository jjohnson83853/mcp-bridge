## Code Review Summary

**Mode:** Specification review — repair pass (candidate `discovery-enrichment-closure-r21fix`, revision r21)
**Reviewed inputs:** `.omp/artifacts/declosure/spec-r21.md` (sha256 claimed in assignment), `tickets/gh15.md|gh17.md|gh18.md|gh20.md`, `refiner-assessment.md`, `owner-decision.txt`, `owner-decision-c1.txt`; seam/source reads `internal/search/search.go`, `internal/service/index.go`, `internal/service/tools.go`, `internal/config/tool_metadata.go`, `internal/storage/snapshot.go`, `internal/service/tool_metadata.go`, `internal/catalog/schema_validation_test.go`; `workflow-policy/development-workflow.md` (W09/W09D/W09E).
**Files Reviewed:** 16
**Total Issues:** 1

### By Severity
- CRITICAL: 0
- HIGH: 0
- MEDIUM: 0
- LOW: 1

### Closure Evidence
- **DC-52 — CLOSED.** R11 (`spec-r21.md:30`), Design (`:106`, `:108`), reason mapping (`:114`), T3 (`:164`), AC20/AC22 (`:253`, `:257`), and T3 envelope/projection now distinguish genuinely external (non-embedded) resources from embedded cross-resource references. Embedded cross-resource targets are retained transitively under resource-qualified identity or whole-schema fallback with reason `error`; unrelated same-named defs in other resources remain prunable; genuinely external refs stay passthrough with no retention/fallback. The `:176` oracle shape matches the live fixture at `internal/catalog/schema_validation_test.go:176` exactly (root `$id` + root `$defs.n`, nested `$id` `https://example.test/sub` ref `https://example.test/root#/$defs/n`). W09E repair-closure invariant holds across R11→AC20/AC22→T3 and has no contradictory "resolved base differs ⇒ external" clause remaining.
- **DC-53 — CLOSED.** Both projection copies (lines 180 and 288) are byte-identical and fully symmetric: AC4 `ownerTaskIds` is `[T1,T4]`, T4 `acceptanceIds` includes AC4, and T4 narrative owns the AC4 confirmation. Evidence self-identity is r21/`spec-r21.md`; grep over `spec-r1[0-9].md|spec-r20.md|spec-r22.md` returns no matches, and the only concrete revision filename literal is `spec-r21.md`.
- **Retained DC-49..51, 34..48 — preserved.** Same-resource URI/anchor retention-or-fallback, owner C1 narrowing recorded at R10/AC15/AC16/non-goals, owner decision A (config `tool_metadata` ingress, no endpoint), and prior bounds/decisions remain intact.
- **Ticket correspondence/seams/W09E.** All 22 ACs map correctly to GH#15 AC1-6, GH#17 AC1-6, GH#18 AC1-5, GH#20 AC1-5. Write-path and acceptance symmetry checked across all four tasks. Seam facts verified against current source (`supportedMetadataPatchMembers` lacks tags/aliases today; `sdkToolDescriptor`/`describeTool` are the presentation sites; `indexedToolRows`/`Document` are the indexing carrier seams; snapshot remains v2).

### Issues
[LOW][contract-wording] `spec-r21.md:207` says "the `schema_validation_test.go:176` fixture extended as the falsifiable oracle", which can read as authorizing an edit to `internal/catalog/schema_validation_test.go`, though no task write path includes `internal/catalog/**`; T3/AC22 place the new tests in `internal/service/schemanormalize_test.go` using the `:176` **shape**.
Confidence: MEDIUM
Issue: Non-normative evidence wording risks implying an unauthorized path; normative scope is unambiguous and limiting, so no behavioral contradiction exists.
Fix: Reword to "the `:176` fixture shape exercised as the falsifiable oracle in `internal/service/schemanormalize_test.go`".

### Positive Observations
- DC-52 extends the retention closure explicitly across cross-resource chains in both directions and states resource-qualified identity and pruning independence.
- DC-53 restoration verified on both projection copies and the evidence oracle; no stale revision filename literals remain.

### Review Limits
- No shell/hash/git/LSP tool available in this read-only lane; I could not independently recompute artifact sha256 digests or run `spec-lint`. Verification is static specification/source inspection.

### Recommendation
APPROVE