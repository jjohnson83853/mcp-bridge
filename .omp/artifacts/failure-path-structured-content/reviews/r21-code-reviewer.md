## Code Review Summary

**Mode:** specification · **Pass:** repair (r21)
**Candidate:** `failure-path-structured-content-r21`, spec sha256 `364dea4f…` (as supplied; not recomputed — no shell).
**Reviewed inputs:** spec-r21, ticket 01 (A1–A3), refinement-r0, r21 repair prompt/ledger; live bytes: `tools.go`, `projection.go`, `session_exposure.go`, `direct_execution.go`, `error_attribution.go`, `bounded_delivery.go`, `tool_metadata.go`, `tool_metadata_test.go`, `bounded_delivery_test.go`, `tools_test.go`, `docs/logging-contract.md`, `internal/catalog/{schema,validate}.go`, `internal/config/config.go`.
**Files Reviewed:** 14 · **Total Issues:** 4 (CRITICAL 0 / HIGH 0 / MEDIUM 1 / LOW 3)

### Closure evidence
- **C1 closed.** Hoist matches real anchors: Lock `:309`, Load `:310`, `var projection` `:311`, `var projected` `:312`, switch `:315`, arms `:316-321`, union `:325`, `:333` unknown_tool, `:344` backend_busy, `:354` call, `rejectPinnedCall` `:412`. `:305` is correctly pinned to `emptyContract()` before the coordinator read. AD7/R5/AC7 no longer equate `registration == nil` with "lookup not performed"; new AC7(iii-e/f/g) are constructible (union persists; `accept` is the only writer of `runtime.current`/`acceptedGeneration`, both under the barrier). Post-unlock reads of the captured entry are safe today: published union entries are copy-on-write staging (`projection.go:497-503`) swapped wholesale (`:1014-1016`); the live in-place mutators (`session_exposure.go:221`, `projection.go:885`) pass only nil/empty projections.
- **C2 closed.** Selector is bounded stream labels + `| json` field filters; `operation_id`/`outcome` are emitted fields (`direct_execution.go:171,185`; `envelope.go` allows `operation_id`); `timestamp`/`environment`/`version` are collector-owned per `docs/logging-contract.md:660-671`; collector delivery declared external; no shipping/scrape claim remains anywhere.
- **Rest carried:** §7/T1/R1/AD7/AC7 spot-compared with r20 — delta-only. No full byte diff (no shell); stated as a limit.

### Issues
**[MEDIUM][coverage-gap] No verdict defined for an absent `OutputSchema`**
Anchor: AD3 clause 1 / §4 data contract; R4(a); AD5 gate; `direct_execution.go:94` (unconditional `outputSchemaContract(…, Def.OutputSchema)`).
Confidence: MEDIUM. The proof passes vacuously on empty schema bytes (no top-level keyword, no `required`, no wrap flag), so `repairable` would be `true` for every schema-less tool. T2's ladder is gated on `repairable` alone, so bounded **error** frames of schema-less tools would switch from r9 omission+event to the step-2 attribution object (upstream members dropped) — contrary to R4(a) "byte-for-byte" — and no listed AC discriminates (AC5(C)/AC3(a) are under-ceiling pass-through; existing error-frame pins use `emptyContract()` via builtins). Pre-existing, not introduced by C1/C2.
Fix: state that absent/empty schema ⇒ `repairable=false` (or gate the ladder on non-empty `schema`), and add one oracle: over-ceiling schema-less error frame keeps the r4 S and the `budget` substitution event.

**[LOW][spec-inconsistency] AD7 sentinel condition conflicts with CR16-02**
Anchor: AD7 §3 text vs AD3/AD4/AD5 and AC4(viii-c). Confidence: HIGH.
Issue: AD7 says the sentinel fills `result` "when … `result` is required", while the normative rule is "required OR wrap-flagged". Both variants validate, so conforming output is unaffected; only implementation choices diverge.
Fix: reuse the uniform "required or wrap-flagged" clause in AD7.

**[LOW][verification-honesty] Pinned range contains a required edit**
Anchor: packet/spec "tool_metadata_test.go:170-178 must pass unmodified" vs T3 "call sites `:37,:65,:75,:173` update" (`:173` lies inside 170-178). Confidence: HIGH.
Fix: say "body unchanged except the `sdkToolDescriptor` call at `:173`", as T3 already does.

**[LOW][reachability] AC7(iii-e)/(iii-g) are harness-only states**
Anchor: `projection.go:160-176` (`accept` writes `current` and `acceptedGeneration` together under the barrier); §3 evidence admits this only for (iii-e). Confidence: HIGH.
Issue: the C1 repair governs defensive arms; AC text should not be read as production coverage for assembly-nil/ generation-mismatch.
Fix: one sentence scoping both subtests to harness-constructed states.

### Open Questions
[MEDIUM] Registration-sourced schema provenance: the pre-`default:` arms bypass `sameToolDescriptorKey`, validating S against the current union descriptor rather than the handler's registered one. The union conflict guard (`projection.go:686-698`) forces equal descriptor keys across live owners, and I found no concrete counterexample — confidence LOW. Optional fix: take schema bytes from the registered descriptor and use `registration.target` only for names/key.

### Positive Observations
- C1 was repaired at the root (single hoist) rather than per-arm, with the `:305`/`registration==nil` residuals named rather than glossed.
- C2 replaced a fabricated label selector with a query whose fields I verified are actually emitted; ownership and the external dependency are stated instead of claimed.
- Width rules check out: `serverIDPattern` caps server at 32, `PublicToolNamePattern` caps published names at exactly 128, so the 32/128 fit bounds are sound upper bounds.

**Review limits:** RED/GREEN, `spec-lint`, `assemble/verify-revision`, and digest recomputation were not run (planner had no shell; reviewer has no shell/git/LSP). Source-anchor verification is by read only.

### Recommendation
APPROVE
