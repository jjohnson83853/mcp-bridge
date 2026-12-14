## Code Review Summary

**Mode:** specification, repair pass. **Candidate:** `search-readonly-hint-r33` r1 = `.omp/artifacts/search-readonly-hint-r32-spec-r1.md` sha256 `d654dadf…` (bound by `candidate-request-r33.json:13-16`), prior `e2307848…`, delta `delta-r32-completed.json`.
**Files Reviewed:** 17
**Total Issues:** 3 (0 blocking: 0 CRITICAL / 0 HIGH / 1 MEDIUM / 2 LOW)

### Closure verification — T4-LOGGING-BOUND: CLOSED
All four required surfaces now name `cmd/mcp-bridge/serve_logging_test.go`:
- T4 projection effects (`…-r32-spec-r1.md:74`); prior projection is identical minus exactly this path, matching the delta.
- Envelope addition enumeration is now 18 paths and distinct from the prior 17 only by this file (`:84`); 18-count verified.
- AC12 T4-owned enumeration states file, `:158`, category, and `go test ./cmd/mcp-bridge/` (`:106`).
- No-weaken exception lists `4096 -> 8192` (`:85`); `:46` task text repeats the byte-bound rationale.
Bound confirmed: `serve_logging_test.go:156-159` (`maxResponseBytes = 4096` for SessionBinding). `4679` is consistent with supplied evidence (`issue166/planner-repair16-prepare.json`: baseline ~4019 + sixth descriptor ~660B); the post-T3 baseline fitting 4096 is corroborated by `t3-completion.json` (`./cmd/mcp-bridge/` exit 0). The response-size bucket (`serve_logging_test.go:193-203`) maps both 4019 and 4679 to `le_16k`, so the bound is the only needed edit. A repo sweep found no other response-size bound (only `serve_oauth_diagnostics_test.go` record limits and a request-length fixture, both independent).

### Issues
[MEDIUM][ledger-state-drift][pre-existing, not repair-introduced] Envelope phrasing now double-counts
File: `.omp/artifacts/search-readonly-hint-r32-spec-r1.md:84`
ID: CR33-1
Confidence: HIGH
Issue: "replace canonical `writePaths` with the prior list plus exactly these 18 paths" — canonical already contains all 17 prior additions (`.omp/plans/execution-state.json:106-151`, incl. `internal/observe/envelope.go`), so the literal delta is one path. `envelope-amendment-r32.json` correctly encodes the full 45-path replacement; the prose does not. Non-blocking because the authoritative artifact is consistent and the prior revision carried the same construction when canonical already held its 17.
Fix: "the prior list plus `cmd/mcp-bridge/serve_logging_test.go`", or enumerate the full 45-path list.

[LOW][rationale] 8192 magnitude unargued
File: `…-r32-spec-r1.md:106`
ID: CR33-2
Confidence: HIGH
Issue: The clause proves 4096 is insufficient but not why 8192 (≈75% headroom over 4679); it weakly guards future descriptor growth.
Fix: State the chosen margin, or use the nearest sufficient value.

### Open Questions (low-confidence findings — surfaced, not blocking)
[LOW] Falsifiable-negative sweep omits two inspected assertions
File: `cmd/mcp-bridge/serve_hybrid_coexistence_test.go:189-192`, `cmd/mcp-bridge/prompts_pagesize_serve_test.go:100-145`
Confidence: LOW
Issue: The sweep claims exact completeness over "search-description pins"/builtin-count categories, yet the coexistence guidance check (substring) and the pagesize core-tool subset are unnamed. Both were inspected and pass unchanged with six builtins (no exact count/description pin), so the T4 effect set remains complete; only the "any further pin refutes" wording is overbroad.
Fix: Add both to the no-edit negatives or soften the enumeration claim.

### Positive Observations
- Correct category distinction: response-size-bound fallout, explicitly separated from count/name pins.
- Four-place consistency (task effects, envelope, AC12, exception clause) means the failed T4 dispatch is now fully authorized.
- No requirement/AC semantic change; AC12 names owner, anchor, category, and verifying command.

### Review limits
Read-only, no shell or Go execution: byte counts and test outcomes are taken from supplied evidence and consistency-checked against source, not re-executed; section sha256 values were not independently recomputed.

### Recommendation
APPROVE