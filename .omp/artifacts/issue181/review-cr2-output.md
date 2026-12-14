## Code Review Summary

**Mode:** specification, repair pass. Candidate `.omp/artifacts/oauth-groups-claim-repair1-spec-r2.md` (candidateId `oauth-groups-claim-repair1`, r2). Reviewed inputs: ticket `.omp/artifacts/issue181/tickets/01-oauth-groups-claim.md` (AC-1..AC-8), `.omp/artifacts/issue181/refiner-assessment.md`, HEAD `0034448`, `internal/auth/{claims,config,middleware}.go`, `{claims,middleware,config}_test.go`, `policy.go`, `policy_test.go`, `README.md`.
**Files Reviewed:** 8  **Total Issues:** 3

### By Severity
- CRITICAL: 0 · HIGH: 0 · MEDIUM: 0 · LOW: 3

### Stage 1 — spec conformance (verified at HEAD 0034448; only `.omp` paths dirty, sources untouched)
`claims.go:10-19` (import `:3-8`, no Groups/HasGroup/slices); `middleware.go` parseScopes comment `:102-103`, func `:104-126`, `fmt.Sprint` `:118`, kid comment `:128-133`, claims literal `:449-459`, scopeSatisfied `:467-489`, session admission `:230-290`; `config.go` type `:8`, fields `:9-13`, consts `:17-22`, `NewConfigFromEnv` `:27-34`, envOr `:39-44`; `config_test.go:5`; `claims_test.go:8-26`; `TestParseScopes :242-288`; mustSignToken `:27`, mustBuildToken `:39`; `policy_test.go:133`; `policy.go:61`; README env table `:86-91`. `go.mod` = `go 1.25.0`, so stdlib `slices` is legal. AC-1..AC-8 each map to a falsifiable T1 oracle; AC-8 `inspection` is a valid method (repo precedent) and its rubric discharges ticket AC-8. AD2 comma/space equivalence matches ticket AC-2; AD3 no-`fmt.Sprint` matches AC-5; AD4 nil-only matches AC-4; AD6 exact membership matches AC-6; envelope write set is exact and `parseScopes`/`scopeSatisfied` are frozen.

CR1 dispositions: **F1 closed** (R3:7, AC3:91, AD5:29 and rows :46 agree on the scope/scp carve-out). **F2 closed** (:46 middleware 42/`[ops,42]` rows: handler reached + `Groups` nil + `HasGroup` false + stated decision-neutrality limit). **F3 closed** (:96 rubric; projection AC8 `inspection` :66). **F4 partial** — CR2-F1. **F5 closed** for claims.go :22/:42; analogous test-file import missing — CR2-F2. **F6 closed** (all `TestParseGroups` rows AC-prefixed, no shared rows).

### Issues
[LOW][anchor-accuracy] Stale `testConfig`/helper anchors
File: `.omp/artifacts/oauth-groups-claim-repair1-spec-r2.md:25` and `:111`; actual `internal/auth/middleware_test.go:19-24`
Confidence: HIGH
Issue: cited `testConfig` `:18-22` is blank-line .. closing brace; literal is `:20-24` and is *not* zero-value (populated Issuer/ResourceURL/MCPRequiredScope). Helper span `:24-52` is loose (mustSignToken `:27-35`, mustBuildToken `:39-47`). CR1-F4's "anchors corrected" is therefore not fully true.
Fix: cite `middleware_test.go:19-24` ("manually built, new field empty") and `:26-47`.

[LOW][spec-completeness] `slices` import missing from middleware_test.go instruction
File: `.omp/artifacts/oauth-groups-claim-repair1-spec-r2.md:46` (item f); `internal/auth/middleware_test.go:3-17`
Confidence: HIGH
Issue: rows must "assert `slices.Equal`", but that file imports no `slices`, and (f) says "no existing test edited" and — unlike (b) for claims.go — never pins the new import. RED then also fails `undefined: slices`, outside the expected failure list.
Fix: add stdlib `slices` import to item (f) (or permit `reflect.DeepEqual`).

[LOW][coverage-ambiguity] AC4 `HasGroup` on nil-Groups claims under-specified
File: `.omp/artifacts/oauth-groups-claim-repair1-spec-r2.md:44,92`
Confidence: MEDIUM
Issue: AC4 requires `HasGroup` false for every name on nil-group claims; item (d) names "empty-group" while "nil-receiver" covers only nil `*Claims`. A non-nil `Claims{Groups:nil}.HasGroup(...)` case is not unambiguously pinned.
Fix: add explicit `Claims{Groups:nil}.HasGroup("ops")`/`("")` false rows.

### Open Questions (non-blocking)
[LOW confidence] Dispatch-supplied candidate sha256 `75d648e3…` equals the digest the candidate itself names as prior r1 (`:84`); no hashing tool in this read-only profile, so candidate-hash binding is unverified and may be mis-bound.
[LOW] AD5 `scope`/`scp` carve-out exceeds ticket AC-3 text; fail-closed/documented/pinned, so acceptable — but with the §7 no-signal exception a mis-set name silently yields nil `Groups`.

### Positive Observations
- Nil oracles strengthened to `== nil` instead of `TestParseScopes`' length-only style (:46).
- Reject-whole malformed semantics and no-`fmt.Sprint` pinned at both parser and middleware level.
- Write set exact; scope admission explicitly frozen and regression-tied (AC7).
- Most anchors verified exactly; AC-1..AC-8 all falsifiable for T1.

### Recommendation
APPROVE