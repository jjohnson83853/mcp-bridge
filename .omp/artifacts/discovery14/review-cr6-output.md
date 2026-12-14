## Code Review Summary

**Mode:** specification · **Pass:** repair (5) · **Candidate:** `discovery-enrichment-r6` (r6) · **Files Reviewed:** 12 (candidate all sections; 11 HEAD sources at decisive anchors)

**Total Issues:** 2 (LOW, advisory)

### By Severity
- CRITICAL: 0 · HIGH: 0 · MEDIUM: 0 · LOW: 2

### Closure evidence
**CT-C1 CLOSED.** AC3(a1) now adds a valid-YAML `Parse`→`Command` subcase asserting `settings.Search.IndexedTextMaxChars == 1024` (candidate line 104), owned by T2 (line 50). Feasibility verified at HEAD: `Command()` command.go:79; required reads fail `setting_missing` command.go:171,177; sole optional reader `readOptionalSequence` command.go:227; `searchSettings` is a pure field copy wiring.go:376-389; `Config.Search` is `map[string]any` config.go:75; leaf-keyed bounds lookup bounds.go:176-181. The oracle is discriminating: omitting the `readOptionalSetting` invocation leaves 1024→0 (caught), effective-value mapping is caught by the absent→0 clause, and a dotted bounds-map spelling is caught because Parse rejects 255 with the diagnostic keyed from the YAML path.

**CT-C2 / CR-R5-01 CLOSED.** Release line 204 correctly separates T3-only rollback (v2 identity retained) from complete pre-change rollback (v1), corroborated at HEAD: storage validates only non-empty `format_version` snapshot.go:405-407; `Reconcile` drops digest-mismatched embeddings reconcile.go:146-151; old binaries reject the new key via `yaml_key_unknown` config.go:840-846.

### Issues
[LOW][statement-contradiction] T3-only rollback overstates re-embedding
File: .omp/artifacts/discovery-enrichment-r6-spec-r6.md:204 (evidence: :49, :50, :106)
Confidence: HIGH
Issue: After a T3-only rollback, row/snapshot hash sites revert to T1's interim `search.DefaultIndexedTextMaxChars` (4096), while the T2 embedder still hashes at the configured budget (`serve.go:307`). At any non-default configured budget where rendering truncates differently (the AC5 budget-change case), hashes diverge and `mergeVectors` (internal/service/embedding.go:60-71) refuses the whole pass — so "re-embeds at v2" is false; vectors stay absent. Safe (no wrong vectors) but misleading.
Fix: state that a T3-only rollback at a non-default budget leaves search keyword-only with visible degraded reasons (AC11 shape) until the key is unset/restored to 4096.

[LOW][statement-contradiction] Test-file alternative cannot host the reader subcases
File: .omp/artifacts/discovery-enrichment-r6-spec-r6.md:50
Confidence: HIGH
Issue: T2 offers `internal/config/config_test.go` **or** `bounds_edge_test.go`, but `config_test.go:1` is `package config_test`; the unexported `readOptionalSetting` subcases required by AC3(a1) cannot compile there. Only `bounds_edge_test.go` (line 1 `package config`) supports the full oracle.
Fix: pin `TestIndexedTextMaxCharsConfig` to `bounds_edge_test.go`, or split the exported Parse→Command subcase out.

### Open Questions
None (no low-confidence findings).

### Positive Observations
- Repair is strictly local; no AC renumbering, no scope creep beyond ticket 01.
- Oracle lives in the package that owns the asserted mapping; AC3's (a1)/(a2)/(b) split preserved.
- v1/v2 rollback distinction is now factually aligned with the three HEAD invalidation gates.

### Review limits
Specification mode: no implementation exists, so no build/test was run or claimed. Anchors inside the r6 delta were independently verified at HEAD; unchanged citations outside the delta (e.g., wiring.go:314/329/350) were spot-checked against the r5-approved evidence and not re-derived exhaustively.

### Recommendation
APPROVE