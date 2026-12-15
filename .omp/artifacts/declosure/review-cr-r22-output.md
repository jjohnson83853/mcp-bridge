## Code Review Summary

**Subject mode:** Specification review
**Pass:** Repair (candidate `discovery-enrichment-closure-r22`, revision r22)
**Reviewed inputs:** `.omp/artifacts/declosure/spec-r22.md` (supplied sha256 `5ac2b312…87f8`), tickets `gh15.md`, `gh17.md`, `gh18.md`, `gh20.md`, `refiner-assessment.md`, `owner-decision.txt`, `owner-decision-c1.txt` (`cc611e4e…3ba34`), plus bounded seam reads (`internal/storage/store.go:245-285`, `internal/storage/snapshot.go:1-43`, `internal/service/tools.go` boundary declarations, `internal/config/tool_metadata.go:20`).

**Files Reviewed:** 11
**Total Issues:** 0 blocking findings

### By Severity
- CRITICAL: 0
- HIGH: 0
- MEDIUM: 0
- LOW: 0

### Stage 1 — Spec compliance / closure evidence (DC-54)

- **DC-54 repair (CT r21 C10) — verified closed.** R6 (spec-r22.md:20), R8 (:24), Design persistence discipline (:64), Design Alternatives (:83), T2 (:94), AC11 (:164), Observability failure visibility (:304), alert counters (:294-295), Release data/failure clauses (:314-316), Evidence (:236), and the DC-54 ledger entry (:264) all state one rule: a post-rename directory-sync failure retains the candidate increment in an **uncertain set** disjoint from the **acked search-visible snapshot**; no search in any session receives a boost attributable to it until a successful reopen/reload or next full-ack persist (reloading disk state first) reconciles — persisted ⇒ eligible thereafter, absent ⇒ discarded. The superseded "retained/applied in memory" clause appears only as a rejected alternative (:83) and as historical diagnosis (:136, :242); no live rule applies it.
- **gh17 AC5 restored, not narrowed.** AC11 (spec-r22.md:164) binds gh17 AC5 with both pre-rename rollback and post-rename suppression branches, and includes the deterministic two-session oracle required by the review-target list (:328(a)). No gh17 owner amendment is claimed; C1 (:241, :335) is cited only for gh18 AC3/AC4, matching `owner-decision-c1.txt` verbatim scope.
- **DC-52/DC-53 retained.** Cross-resource normalized retention (DC-52) remains intact at R13/AC20/AC22/T3 (:72, :182, :186, :96). Self-identity and projection symmetry (DC-53) are carried at line 257; both CR1/CT1 projections (:109, :216) bind `.omp/artifacts/declosure/spec-r22.md`, and the only concrete spec filename literal in the assembled file is `spec-r22.md`, with prior revisions referenced in words only (:4, :136).
- **Bounds not weakened vs tickets.** Checked AC1–AC22 against the four ticket anchors: gh15 AC1-6 (AC1–AC6) preserve validation atomics, patch-wins/SIGHUP ingress per owner decision A, BM25+production-embedder retrieval, no vocabulary leakage, and scoped invalidation; gh17 AC1-6 (AC7–AC12) preserve canonical-key recording, caps (100/32/1024/8 MiB), bounded boost ≤CAP, failure exclusion, AC5 failure hygiene, and test obligations; gh18 AC1-5 (AC13–AC17) match ticket wording with only the owner-confirmed C1 narrowing (AC15/AC16 `without boost inputs` conditional, recorded DC-42, GH#203 noted); gh20 AC1-5 (AC18–AC22) preserve presentation-only byte identity, passthrough, cycle/oversize fallback-to-original, and test coverage.
- **Feasibility checks against seam files.** `publishFile` (store.go:253-277) does rename-then-`syncDirectory`, confirming the DC-40/DC-54 mechanism; snapshot schema v2 is documented frozen (snapshot.go:24-30), supporting the separate `transitions.json` decision; the two recording boundaries named in DC-4/AC7 exist at tools.go:514, :642, :1500; `ToolMetadataConfig` exists at tool_metadata.go:20 as the owner-decision-A patch ingress.

### Stage 2 — Quality assessment
No logic, error-path, security, or maintainability defects in the proposed behavior. Error paths are explicitly enumerated (absent silent cold, corrupt/oversized unusable_file, read error, pre-rename write error with rollback, post-rename sync failure with truthful uncertain-commit reporting). Failure semantics distinguish disk state from ranking eligibility cleanly without claiming rollback or disk outcome. No secrets or trust-boundary issues introduced.

### Open Questions (low-confidence findings — surfaced, not blocking)
[LOW] Reload-then-persist transactional boundary
File: `.omp/artifacts/declosure/spec-r22.md:64`
Confidence: LOW
Issue: The spec states "the next successful full-ack persist first reloads the on-disk state, then applies its own increment" and requires the Store publish mutex to serialize sequence allocation (`publish` + `publishFile`, DC-35), but does not state that as a single mutual-exclusion scope. If two `ToolSurface` instances ever shared one `*storage.Store` concurrently (AC7 only specifies a second surface *loading*), another publisher could interleave between the reload and the persist. In the specified production topology (single surface per store, serve.go construction), this cannot occur.
Fix (optional): When T2 implements `internal/storage/transitions.go`, hold the store publish mutex across the reload+apply+publish (or document single-owner-per-store as the invariant). Not required to alter r22.

### Positive Observations
- DC-54 separates persistence truthfulness from ranking eligibility instead of choosing between a false rollback claim and an unauthorized exposure — satisfying both gh17 AC5 and the DC-40 diagnosis.
- AC11's deterministic two-session oracle directly falsifies the superseded apply-in-memory behavior, and T2's RED list repeats it.
- Design Alternatives explicitly records why apply-in-memory was rejected and why C1 cannot authorize gh17 narrowing.
- Self-identity discipline is consistent across all projection copies and the envelope; no stale prior-revision filename literal remains.

### Verification limits
- No shell tool was available, so I could not independently recompute the supplied sha256 digests for spec-r22.md or owner-decision-c1.txt; I relied on the supplied digest and the spec's own self-citation, and verified terminology/scope against `owner-decision-c1.txt` and ticket files directly.
- No implementation diagnostics or tests were run (specification-mode review; implementation does not exist yet).

### Recommendation
APPROVE