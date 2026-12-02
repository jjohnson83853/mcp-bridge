## Code Review Summary

**Mode:** Implementation-supporting **specification mode**, **repair pass** (W09D)
**Candidate:** `failure-path-structured-content-r20`, revision r20 (planner); reviewed against r19 bytes and current repo source.
**Files reviewed:** 12 (candidate spec + r19 spec + ticket + refinement-r0 + root-cause-r0 + ledger; source: `tools.go`, `tool_metadata.go`, `tool_metadata_test.go`, `bounded_delivery.go`, `error_attribution.go`, `direct_execution.go`, `projection.go`, `config/bounds.go`, `config/config.go`, `catalog/schema.go`, `catalog/validate.go`, `bounded_delivery_test.go`).
**Total Issues:** 4 (0 CRITICAL, 0 HIGH, 1 MEDIUM, 3 LOW)

### Closure evidence (independently verified against current bytes)

- **CR19-01 — CLOSED.** AC7(iii-b) now asserts `code=="unknown_tool"`. `tools.go:332` is the case `registration == nil || projected.binding == nil || !hasProjectionReference(...)`; its arm at `tools.go:333` sets `codeUnknownTool`. `codeBackendUnavailable`/`backend_busy` occurs only in the nested `default:` arm (`tools.go:343-344`, `assembly.Acquire(projected.binding.ServerID)`, non-nil binding), and AC7(iii) still pins `backend_unavailable` there. `:305` is the `!ownerOK` `rejectPinnedCall` (`tools.go:305`); `:354` the post-switch rejection. No new `code` value anywhere.
- **CR19-02 — CLOSED.** Helper domain is now defined over rendered names, so AC9(d)(2)'s fabricated 129-byte rendered input is a legitimate unit-level totality pin, and AC9(d)(1)'s inclusive-128 boundary is constructible through `publishedToolName`: `catalog.PublicToolNamePattern` (`internal/catalog/schema.go:19`) admits `[a-z][a-z0-9-]{0,31}__[a-zA-Z0-9_-]{1,94}` = 32+2+94 = 128, `config.WireToolName` = `serverID+"__"+toolName` (`config.go:1278`), and `publishedToolName` (`tools.go:1233-1241`) returns the wire form when the pattern matches. No rendered-`publishedToolName` over-bound claim remains; r19's `<`-laden raw-name construction is gone.
- **CR19-03 — CLOSED.** `tools.go:311` is `var projection *toolProjection`; `:312` is `var projected projectedTool`; `:325` is `registration := coordinator.union[toolName]`. Every `:311` mention in the spec names it only as the contrast; no hoist claim at `:311` remains.
- **CR19-04 — CLOSED for the four claimed sections.** r19 carried the 107/175/102 arithmetic in AD3 clause 3, "Alternatives rejected", the §7 runbook paragraph and the T1 runbook paragraph; r20 has removed them there (only the historical status/alternatives mentions remain). The operational budget definition is now `resultReferenceFits` under the AC9(b) byte-equality seeds, and AC9(b) is feasible: `previewSizingMetadata` hardcodes `is_error:false` and reads `entry.upstreamCode` (`bounded_delivery.go:485-495`), byte-equal to `config.MaximalPreviewMetadata()` (`bounds.go:365`) for handle `"h"×43`, `upstream_code:""`; `terminalSizingMetadata` (`:512`) equals `maximalTerminalMetadata()` (`bounds.go:388`); the duplicate sizing map (`:273-290`, `is_error:false` al…
- **Byte-carry:** differences between r19 and r20 are confined to the four declared points (§1 disposition/status wording, AC7(iii-b), AC9(d), AD7 `:311`→`:312`, the AD3/R3/§7/T1 arithmetic removal). No other divergence found in the sampled sections; a full byte-diff was not run (no shell) — see Limits.

### Issues

**[MEDIUM][undefined-term] `registration == nil` residual gloss misstates reachability of the pre-`default:` rejection arms**
File: `.scratch/failure-path-structured-content/spec-r20.md` AD7 (line 70) and R5 residual set (§2 R5); code anchors `internal/service/tools.go:317,:319,:321,:325`
ID: CR20-M1 (carried from CR18-01; not a regression of the r20 delta)
Confidence: HIGH
Issue: AD7 states "when `registration` is nil (**no binding and no registration**), `:354` passes `emptyContract()`", and R5 claims "no advertised tool's pinned-call rejection is text-only **whenever a registration exists**". `registration` is assigned only in the `default:` arm (`tools.go:325`). The `assembly == nil` (`:317`), `toolName != registeredName` (`:319`) and `acceptedGeneration` mismatch (`:321`) arms set `failureCode` and fall to `:354` with the union never consulted, so `registration` is nil there **even when a live union entry exists** — verified by reading `tools.go:314-333`. Consequence: for a tool currently advertising `outputSchema`, a `catalog_changed` rejection during a generation swap still delivers the r4 envelope (attribution S, not sc…
Fix: in AD7 and R5 replace "(no binding and no registration)" with the explicit precondition "the `default:` arm was reached", and add the three pre-`default:` arms (`tools.go:317/:319/:321`) to the named residual list (or hoist the union read only if the owner re-authorizes the rejected pre-`:305` read).

**[LOW][stale-citation] `resultReferenceFits` cited at `:251`; the function begins at `:248`**
File: `.scratch/failure-path-structured-content/spec-r20.md` §3 (line 28), AD3 clause 3 (line 61), DESIGN production change #3 (line 79); code `internal/service/bounded_delivery.go:248`
ID: CR20-L1 (carried from r19)
Confidence: HIGH
Issue: `func resultReferenceFits(...)` is at `bounded_delivery.go:248` (`:251` is its first `return false`). All three citations say "`:251`", contradicting §1's claim that r9–r19 anchors were re-confirmed against current bytes. Sibling anchors on the same line (`:164-172`, `:175-199`, `:207`, `:259-269`, `:272`) are exact, so this is an isolated wrong citation, not file drift.
Fix: change the three `:251` occurrences to `:248`.

**[LOW][stale-citation] §3 cites reason `"backend_busy"` at `tools.go:348-351`; it is at `:344`**
File: `.scratch/failure-path-structured-content/spec-r20.md` §3 (line 35); code `internal/service/tools.go:344`
ID: CR20-L2 (carried from r19; sits inside the CR19-01-amended sentence)
Confidence: HIGH
Issue: `:348` is `coordinator.barrier.Unlock()`, `:350` `if failureCode != ""`, `:351` `if projected.binding != nil`; the `"backend_busy"` literal is at `:344`. The rest of the rewritten sentence (`:332` → `codeUnknownTool`, `:344` for the pair) is exact.
Fix: change `(:348-351)` to `(:344)`.

**[LOW][stale-citation] §3 says `lookupMiss`/`missSegment` are set "only in the multiplexed attribution path (`tools.go:787`)"**
File: `.scratch/failure-path-structured-content/spec-r20.md` §3 (line 27); code `internal/service/tools.go:633` (`describeTool`), `:787`, `:958` (`callTool`)
ID: CR20-L3 (carried from r19)
Confidence: HIGH
Issue: the assignments also occur at `tools.go:633` (inside `describeTool`, `:588`) and `:958` (inside `callTool`, `:908`). The AD1 exclusion basis is unaffected — all three sites are built-in handlers, and the direct path sets only `property_path` (`direct_execution.go:43`, `FirstInvalidPropertyPath`), so the derived-superset candidate correctly excludes `lookup_miss`/`miss_segment`.
Fix: cite all three sites (or say "the built-in handler paths") while keeping the AD1 conclusion.

**Regression scan of the r20 delta (new write paths `tool_metadata.go`, `tools.go`, `tool_metadata_test.go`):** none found. `sdkToolDescriptor` remains two-parameter at `tool_metadata.go:21` with test call sites exactly `tool_metadata_test.go:37,:65,:75,:173` and the sole production caller `projection.go:257`; both publication lanes flow through one `sdkToolDescriptor` call (`projection.go:315-337` → `prepareProjectionWithBuiltinTools`), so the suppression gate covers `tools/list` (both lanes) and, per T3, `describe_tool` (`tools.go:685-687`); `emptyContract()`/`errorResultWithAttribution` are unchanged for non-repairable and residual paths; the contract type's four added fields do not collide with the existing `server`/`tool`/`requiredProperties`; no envelo…
**R1–R5 → AC1–AC9 → T1–T3 trace:** every R id appears in an AC; AC→task tags match the ledger `acceptanceIds` (T1: AC1/AC2/AC3/AC7/AC9; T2: AC4/AC5; T3: AC6/AC8); oracles are distinct test functions; T2's `newSchemaDeliveryOracleWithBounds` addition leaves `newSchemaDeliveryOracle :71` and its 24-byte `MaxUpstreamCodeBytes = 24` reservation (`bounded_delivery_test.go:32`) byte-unmodified (`TestSubstitutionLogFields :1590`, `reference_fits_preview :416` retained).

### Open Questions (low-confidence, non-blocking)
- **AC9 carries no `R*` id** (`R→AC` map line calls it "bounds plumbing: AC9"). Carried convention across r1–r19; the taxonomy's `r-ac-coverage-gap` check ("every AC cites an R id") is arguably not met. Left unraised as a finding because AC9 is explicitly mapped and serves R1/R3 bound plumbing.
- **Revision-delta `unchanged: []`** alongside "every other section is carried byte-for-byte" is tension in the coordinator-lane metadata; identical to r19. Could not re-read the truncated field text via grep, so not asserted as a finding.

### Positive Observations
- The CR19-01 correction is exact at arm granularity (`:332` case → `:333` code; `backend_unavailable` confined to `:344`), and AC7(iii-b)/(iii-c)/(iii-d) now pin three distinct reachable behaviors without inventing vocabulary.
- CR19-02's fix is genuinely constructible rather than a reworded vacuity: the rendered-name domain, the fabricated-129 unit pin, and the pattern-bounded inclusive-128 render are all achievable against `catalog.PublicToolNamePattern`/`WireToolName`/`publishedToolName`.
- The bulk of the load-bearing anchors are exact against current bytes (`error_attribution.go:25/47/82/86`, `tools.go:305/311/312/325/332/344/354/686/787/115`, `bounded_delivery.go:164/175/207/259/272/450/485/512`, `config/bounds.go:223/314-316/348/365/388`, `catalog/validate.go:21/40`), and the AC9(b) byte-equality pins are satisfiable by the real builders.

### Review Limits
- Read-only, no shell: `spec-lint.mjs`, `assemble-revision`/`verify-revision`, `gofmt`/`go vet`/`go test` were **not run** and are reported unrun (spec mode; T1–T3 RED/GREEN remains specified-not-run per §1/§9.6).
- No byte-for-byte diff of r19→r20 could be executed; byte-carry was verified at the four declared delta regions plus a section-by-section anchor spot-check. This is a weaker guarantee than a diff and is the main coverage limit of this pass.

### Recommendation
APPROVE
