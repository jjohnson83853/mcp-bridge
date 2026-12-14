## Code Review Summary

Mode: **specification**; pass: **repair** (candidate `oauth-groups-claim-repair2`, revision r3, author planner). Reviewed the full artifact plus bounded HEAD source. `git://status` at HEAD `0034448`: only `.omp` artifacts/plans dirty — source tree unmodified, so anchors are HEAD bytes.

**Files Reviewed:** 8 (read-set, targeted ranges)

### By Severity
- CRITICAL: 0 — HIGH: 0 — MEDIUM: 0 — LOW: 2

### Disposition verification (CT2/CR2)
- **CT2-F1 CLOSED.** R1 (spec:5), AC1 (spec:89) and AD3 (spec:27) now agree: array elements verbatim, empty-string elements dropped, all-empty → nil; oracle rows `AC1-array-mixed-empty` / `AC1-array-all-empty` pinned at spec:47 (item f).
- **CR2-F1 CLOSED.** `testConfig` at middleware_test.go:19-24 and helpers :26-47 match pinned anchors.
- **CR2-F2 CLOSED.** `slices` absent from middleware_test.go imports (:3-17 confirmed); addition pinned in item (f) spec:46.
- **CR2-F3 CLOSED.** Rows `nil-groups-ops`/`nil-groups-empty` pinned spec:44, referenced by AC4/AC6 (spec:92,94).

Independently re-verified: `parseScopes` middleware.go:102-126, `fmt.Sprint` :118, config.go:8-13/17-22/27-34/39-50, `Claims` :10-19 (brace :20), claims literal :449-459, `scopeSatisfied`/`scopeAcceptedState` :472-489, `policy.go:61`, `policy_test.go:132-133`, README table :85-90, go.mod go 1.25 (stdlib `slices` OK). Envelope write set equals item (a)-(g) exactly; T1 maps AC1–AC8; §7/§8/§9 sections present and coherent.

### Issues
[LOW][fail-closed-asymmetry] Whitespace-only array element retained
File: spec:27 (AD3) vs spec:26 (AD2)
Confidence: HIGH
Issue: `[" "]` → `[" "]`, while string `" "` → nil; token form decides whether a whitespace-named group surfaces. Exact `HasGroup` makes this non-granting, but it is un-pinned by any row and diverges from AD2's "drop empty fields".
Fix: drop elements that are empty after trim, or add a row `AC1-array-whitespace-nil` asserting nil.

[LOW][oracle-precision] `AC2-string-empty-fields-dropped` lacks pinned input/expectation
File: spec:46
Confidence: HIGH
Issue: other rows fix input+want; this one names only the row, leaving the RED/GREEN oracle to the implementer (bounds given by the AD2 example, spec:26).
Fix: state concretely, e.g. `",,ops,,dev,,"` → `[ops dev]`.

### Open Questions (low-confidence, non-blocking)
[LOW] AC3 "env unset" row (spec:42, item e) is not expressible with `t.Setenv`; empty-env yields the identical result through `envOr` (config.go:39-44), so no behavioral gap.
[LOW] Anchor ranges `Claims :10-19` / `Config :8-13` omit the closing braces (:20/:14); field-insertion anchors (`Scopes` :16, `SystemScope` :13) are exact, so editorial only.

Review limits: candidate sha256 not recomputed (read-only toolset lacks hashing); no tests executed — specification pass, planned oracles only.

### Positive Observations
- AD5 carve-out consistent across R3/AC3/AD5 with explicit oracle rows; nil is the sole no-group representation; mixed arrays reject the whole claim (no partial grant, no `fmt.Sprint`); `HasGroup` nil-receiver/empty-name rules pinned; strict `== nil` oracles replace `TestParseScopes` length-only style.

### Recommendation
APPROVE