## Code Review Summary

**Mode:** specification · **Pass:** repair (r22) · **Candidate:** `failure-path-structured-content-r22` (sha256 4393e…, as supplied; not recomputed).
**Reviewed:** spec-r22, ticket A1–A3, refinement-r0, ledger, r21 review (APPROVE + Critic C3); live: `tools.go`, `projection.go`, `session_exposure.go`, `direct_execution.go`, `error_attribution.go`, `bounded_delivery.go`, `tool_metadata.go`, name/metadata/bounded/pinned tests, `catalog/validate.go` + `schema_validation_test.go`.
**Total Issues:** 5 (HIGH 2 / MEDIUM 2 / LOW 1)

### Closure evidence
C3's core counterexample is repaired: the tuple captured at the `:1042` `AddTool` seam is the descriptor the SDK serves; during the pause (`projection.go:463` union commit precedes the `testBeforeRegistryAdd` swap; `progressive_projection_test.go:382-408`) the stale handler reaches the key-mismatch arm (`tools.go:336-337`) and repairs from the old descriptor. AC7(vi) is genuinely discriminating: `catalog.ValidateSchema` enforces `const` (`schema_validation_test.go:185`), so an `"new"` fill fails the served-old-schema assertion; zero-upstream and post-release rows are feasible. Guard-consistent identity holds (`marshalToolDescriptor` includes `OutputSchema`). C1 hoist and `:305` exclusion preserved. "Rest byte-carried" spot-checked only.

### Issues
**[HIGH][contract-violation] Tuple `tool_name` is wrong on the interest lane.**
Anchor: AD7 (`spec-r22.md:74`), R1 (`:16`); `projection.go:311-313` vs `:335-341`; `tools.go:1210-1241`; `name_grammar_test.go:317-324`.
Confidence HIGH. `tool_name = publishedToolName(tuple.serverID, tuple.rawName)` is claimed to match the served descriptor's Name. Interest-lane registrations use `effectiveWireName`: a 61-byte name yields the `t_` hash, while `publishedToolName` yields the 65–128-byte wire name. Any stale rejection (`:316-321`, `:330-333`, `:336-337`) for such a repairable tool names a tool the caller never invoked, regressing today's invoked-name (`:303`) behavior. AC7(v) cannot catch it (unrepairable fixture); AC7(vi) is pinned-lane.
Fix: derive `tool_name` from `registeredDescriptor.Name`; add an AC7 row asserting the delivered `tool_name` equals the `tools/list` Name for a repairable long-name interest fixture.

**[HIGH][feasibility] Tuple threading breaks out-of-envelope test files.**
Anchor: AD7 (`:74`), T1 (`:123`); `pinned_tool_benchmark_test.go:98,113`; `progressive_direct_execution_test.go:842,863`; envelope `writePaths`.
Confidence HIGH. Giving `pinnedToolHandler` `(serverID, rawName)` and `callPinnedTool` a tuple parameter breaks the benchmark file, which no task may write (absent from the envelope), plus two unlisted direct `callPinnedTool` calls. `go test ./...` / `go vet ./...` cannot compile.
Fix: keep a 2-arg compatibility constructor (zero tuple), or add the benchmark file to the envelope and enumerate all call sites.

**[MEDIUM][contract-violation] AD8 tuple-key equivalence is false for suppressed schemas; absent-schema rule still missing.**
Anchor: AD7/AD8 (`:74/:76`), T3 gate (`tool_metadata.go:31-33` planned); carried r21 MEDIUM.
Confidence HIGH. After suppression the registered descriptor has `OutputSchema` nil while the publication key used `def.OutputSchema` bytes, so the tuple key misses and the nil-schema proof is vacuously repairable (no AD3 absent-schema clause). A suppressed (non-repairable) tool's stale rejection then takes the repair path, diverging from R4(a) and the guard-consistent arms; AD8's "no recompute / no disagreement" is unsubstantiated.
Fix: add "absent/empty OutputSchema ⇒ repairable=false" to AD3; scope AD8 equivalence to advertised descriptors (or carry raw schema bytes in the tuple).

**[MEDIUM][feasibility] `registryDelta` type change has unlisted consumers.**
Anchor: AD7 / §4 item 5 (`:89`); `projection.go:441` (`validateProjectionDescriptors(staged.delta.add)`), `projection.go:770-790` (non-empty `added` return at `:785`, not an "empty-delta" return); `session_exposure.go:219-226`.
Confidence HIGH. Changing `add` to `[]registeredTool` breaks `:441` and requires populating `serverID/rawName` at the `:770-790` add site; otherwise production handlers get empty tuples, contradicting "fallback unreachable through the production seam".
Fix: enumerate the `:441` extraction and both tuple-population sites.

**[LOW][spec-precision] Tuple-absent fallback stageability is contradictory.**
AD7 calls it unreachable/not stageable; AC7(iii-d) asserts it at delivery level; the removal window cannot be staged via `testBeforeRegistryAdd` (RemoveTools precedes the hook; hook fires only for non-empty `delta.add`). Fix: stage via a zero-tuple direct call, or declare blocked-with-seam.

### Open Questions
[HIGH, confidence LOW] SDK `AddTool` atomicity of descriptor publication vs handler install: the tuple is correct only if callers cannot observe new-descriptor/old-handler split. The handoff test proves old/old and new/new only. Not inspected — review limit.

### Positive Observations
- C3 repaired at the root (single captured tuple) rather than per-arm; handoff oracle is production-path built and falsifiable.
- Guard-consistent identity argument verified against `marshalToolDescriptor`; C1 hoist preserved.

**Review limits:** RED/GREEN, spec-lint, assemble/verify, digest recomputation not run (no shell); no full r21↔r22 byte diff.

### Recommendation
REQUEST CHANGES
