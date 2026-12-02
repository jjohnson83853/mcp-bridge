# failure-path-structured-content — coordination ledger

Feature: `failure-path-structured-content` (GitHub issue #183)
Owner authority: owner directive "implement 183" (2026-11-30).
Canonical state: `.omp/plans/execution-state.json` (planning r0 after transition).

## Intake

- Ticket source: `.scratch/failure-path-structured-content/issues/01-failure-path-structured-content.md`
- GitHub issue #183 (OPEN, 2026-11-30T21:29:38Z), owner acceptance verbatim in ticket.
- Transition: `execution-state.mjs transition failure-path-structured-content` exit 0, archived outgoing
  `bridge-error-attribution-complete` state at `.omp/plans/bridge-error-attribution-complete/execution-state.json`.

## Issue refinement r0

- Invocation: `RefineIssue183FailurePath` (issue-refiner, managed T1, prepare-dispatch + check-dispatch exit 0).
- Status: **READY**. Assessment artifact: `.omp/artifacts/failure-path-structured-content/refinement-r0.json`.
- Binding: A1–A3 verbatim owner ACs; planner must distinguish r4 upstream pass-through errors from
  bridge-constructed failures; blanket outputSchema removal cannot satisfy A3.

## Root-cause trace

- Invocation: `Trace183` (read-only debugger, unmanaged research). Evidence: `.omp/artifacts/failure-path-structured-content/root-cause-r0.md`.

## Planning review budget

- Owner-set S15 budget: **10** completed CodeReviewer reviews (owner message "set budget to 10", 2026-11-30), replacing the default 5. Extensions: **+4** ("extend budget by 4") and **+2** ("extend budget by 2") → **16 total**. Consumed: 14.

## Review rounds

### Round 1 — CodeReviewer (spec r1, candidate `failure-path-structured-content-r1-lintfixed`)

- Invocation: `ReviewFailurePathStructuredContentV2`; verdict **REQUEST CHANGES** (spec mode, initial).
- Consumed: 1 unit. Remaining: 9.
- Findings: CR1-01 HIGH constructed-object conformance beyond required/type (additionalProperties/pattern/format/etc.); CR1-02 HIGH A2 authority redefinition (universal vs bridge-native-only); CR1-03 HIGH `rejectPinnedCall` direct failures still schema-invalid; CR1-04 MEDIUM R2b over-ceiling absent-S; CR1-05 MEDIUM AD5 substitute vs r9; CR1-06 MEDIUM `result` fill source ambiguity vs AC7 sentinel; CR1-07 MEDIUM wrap flag unused; CR1-08 MEDIUM depth-1 object fill gap; CR1-09 MEDIUM AC5 omission_reason fixture; LOWs (readPaths, AC6 enumeration, T1 GREEN cross-task test, AC4 key set, retryable, R1 wording).
- Disposition: planner repair requested (r2). Critic not dispatched (blocking findings).

### Round 2 — CodeReviewer (spec r2, candidate `failure-path-structured-content-r2`)

- Invocation: `ReviewFailurePathStructuredContentR2`; verdict **REQUEST CHANGES** (repair pass).
- Consumed: 1 unit (total 2/10). Remaining: 8.
- Findings: CR2-01 HIGH repairability predicate does not prove the fixed attribution key set validates; CR2-02 HIGH bounded fallback `result` unbounded vs 1536 preview ceiling; CR2-03 HIGH cross-task ownership/effects for `rejectPinnedCall` and AC3(b); CR2-04 HIGH `const`-unrepairable suppression breaks `progressive_projection_test.go` pins and the file is not writable; CR2-05 MEDIUM AC3(c) vs AD4; CR2-06 MEDIUM verbatim-member claims vs fallback; CR2-07 MEDIUM `format` ignored by validator; CR2-08 MEDIUM bounded-success residual (#1 root-cause branch).
- Closures verified: CR1-05, CR1-08, CR1-09, all LOWs; CR1-01/02/03/06/07 partial.
- Disposition: planner repair requested (r3). Critic still held.

### Round 3 — CodeReviewer (spec r3, candidate `failure-path-structured-content-r3`)

- Invocation: `ReviewFailurePathStructuredContentR3`; verdict **REQUEST CHANGES** (repair pass).
- Consumed: 1 unit (total 3/10). Remaining: 7.
- Findings: CR3-01 HIGH sample proof cannot guarantee free-text members; CR3-02 HIGH proof misses conditional keys; CR3-03 HIGH publication proof lacks server id (projection.go out of envelope); CR3-04 HIGH AC7(iii) expects `backend_busy` instead of `backend_unavailable`; CR3-05 MEDIUM bounded fallback lacks required-member fills; CR3-06 MEDIUM oracle bounds not production; CR3-07 MEDIUM escaping fixture not worst case; CR3-08 MEDIUM AC5 fixture A wrong; CR3-09 LOW citation.
- Open question: A2 suppression vs r9 Option 2 → owner decided.

### Owner decision — targeted suppression (2026-11-30)

- The owner explicitly authorized targeted non-advertisement of unrepairable `outputSchema`s as A2 delivery, a narrow exception to the r9/#174 rejection of un-advertising. Stored definitions and `catalog_revision` unchanged; attribution stays in text.
- This is the authority recorded for r4; no blocker.

- Disposition: planner repair requested (r4).

### Round 4 — CodeReviewer (spec r4, candidate `failure-path-structured-content-r4`)

- Invocation: `ReviewFailurePathStructuredContentR4`; verdict **REQUEST CHANGES** (repair pass).
- Consumed: 1 unit (total 4/10). Remaining: 6.
- Closed: CR3-02/03/04/07/08/09.
- Findings: R4-1 HIGH AC4(vii) reinstates value sampling vs AD3; R4-2 HIGH size-unbounded fixed fills can make an advertised tool text-only (A2 false); R4-3 MEDIUM name construction proof≠delivery and AC4(vi) fixture impossible; R4-4 MEDIUM R1(b) unconditional vs AC2B fallback.
- Disposition: planner repair requested (r5).

### Round 5 — CodeReviewer (spec r5, candidate `failure-path-structured-content-r5`)

- Invocation: `ReviewFailurePathStructuredContentR5`; verdict **REQUEST CHANGES** (repair pass).
- Consumed: 1 unit (total 5/10). Remaining: 5.
- Closed: CR4-01, CR4-03, CR4-04 (R1b); CR4-02 partial.
- Findings: CR5-01 HIGH unexported config bounds accessor → proof cannot compile; CR5-02 HIGH AD3 clause 1 suppresses `const` schemas (regression vs pins); CR5-03 MEDIUM proof ignores duplicate/terminal sizing; CR5-04 MEDIUM proof tool_name lane mismatch (wire name vs published name); CR5-05 MEDIUM AC1 body==message vs 256 cap; CR5-06 MEDIUM strict-rule keywords under-oracled; LOWs (guardEmptyBoundedFrame residual, R1(e), payload decode cost).
- Disposition: planner repair requested (r6).

### Round 6 — CodeReviewer (spec r6, candidate `failure-path-structured-content-r6`)

- Invocation: `ReviewFailurePathStructuredContentR6`; verdict **REQUEST CHANGES** (repair pass).
- Consumed: 1 unit (total 6/10). Remaining: 4.
- Closed: CR5-01, CR5-03, CR5-05, CR5-07, CR5-08, CR5-09; CR5-02 and CR5-04 partial.
- Findings: CR6-01 HIGH const exemption unscoped vs runtime members; CR6-02 HIGH pinned-rejection name (effective wire) vs published name proof; CR6-03 MEDIUM AC8(viii) inverted; CR6-04 MEDIUM proof on success hot path; CR6-05 MEDIUM R1(c) unconditional vs fallback; LOW AC9 weak oracle, AC8 function split; open question upstream_tool_error label guard.
- Disposition: planner repair requested (r7).

### Round 7 — CodeReviewer (spec r7, candidate `failure-path-structured-content-r7`)

- Invocation: `ReviewFailurePathStructuredContentR7`; verdict **REQUEST CHANGES** (repair pass).
- Consumed: 1 unit (total 7/10). Remaining: 3.
- Closed: CR6-02 (text), CR6-03/04/05/06/07; CR6-01 partial.
- Findings: HIGH uncapped payload-derived `code` breaks the size proof; MEDIUM conditional required members sentinel/fabrication; MEDIUM duplicated terminal/duplicate sizing metadata; MEDIUM const-rule oracle gap; LOWs (AC8(ix) citation, T3 inventory, AC9 wording, AD3 cl.2 vs AC4(vi), AD8 key, R5 residual class).
- Disposition: planner repair requested (r8).

### Round 8 — CodeReviewer (spec r8, candidate `failure-path-structured-content-r8`)

- Invocation: `ReviewFailurePathStructuredContentR8`; verdict **REQUEST CHANGES** (repair pass).
- Consumed: 1 unit (total 8/10). Remaining: 2.
- Findings: HIGH size guarantee arithmetically infeasible (256+256+512+reservation > 1536); MEDIUM proof widths unpinned; MEDIUM AC9 builder misdescription; MEDIUM AC8(i) missing `result` rows; MEDIUM fallback flagless `result` sentinel; MEDIUM const on `tool_name`/`server` over-suppresses; LOWs (cross-references, dead name cap, store-bounds divergence).
- Disposition: planner repair requested (r9). One review unit remains after the next review; last admitted cycle will be completed.

### Round 9 — CodeReviewer (spec r9, candidate `failure-path-structured-content-r9`)

- Invocation: `ReviewFailurePathStructuredContentR9`; verdict **REQUEST CHANGES** (repair pass).
- Consumed: 1 unit (total 9/10). Remaining: 1.
- Closed: CR8-01 (independent re-derivation: 174/104 → budget 746, margin 102), CR8-02 (except F4 seed), CR8-03/04/06/07; CR8-05 partial.
- Findings: F1 HIGH proof candidate not a superset (missing `property_path` family with `additionalProperties:false`); F2 MEDIUM flagless sentinel only on fallback; F3 MEDIUM descriptor churn lacks reload-level oracle; F4 MEDIUM duplicate seed `is_error:true` vs builder `false`; F5 LOW cache bypass; F6 LOW measured widths.
- Disposition: final admitted repair (r10); the r10 review will be the 10th and last admitted unit. If it still blocks, the budget is exhausted and the planning branch stops with findings preserved.

### Round 10 — CodeReviewer (spec r10, candidate `failure-path-structured-content-r10`)

- Invocation: `ReviewFailurePathStructuredContentR10`; verdict **REQUEST CHANGES** (0 HIGH, 2 MEDIUM, 4 LOW).
- Consumed: 1 unit (total 10/10). Remaining: 0. **BUDGET EXHAUSTED.**
- Closed: CR9-01, CR9-02, CR9-03, CR9-04, CR9-05; CR9-06 partial.
- Findings: CR10-01 MEDIUM typed conditional representatives (optional non-string `property_path` etc.); CR10-02 MEDIUM `retryable`/`tool_name`/`server` const/pattern disposition unstated; CR10-03 LOW duplicate metadata 175 B → budget 640, margin 96; CR10-04 LOW seed `isError` unstated; CR10-05 LOW `MaximalTerminalMetadata()` unused; CR10-06 LOW primary `result` long-body fill unpinned; open question multi-block message source.
- Planning branch stopped per S15. No Critic dispatch (CodeReviewer still blocking), no milestone authorization, no engineer dispatch, no implementation. Owner decision required to extend the review budget or accept r10 as-is.

### Round 11 — CodeReviewer (spec r11, candidate `failure-path-structured-content-r11`)

- Owner extension +4 → budget 14. Consumed: 11. Remaining: 3.
- Invocation: `ReviewFailurePathStructuredContentR11`; verdict **REQUEST CHANGES** (2 HIGH, 2 MEDIUM).
- Closed: CR10-01, CR10-02, CR10-04, CR10-05, CR10-06; CR10-03 partial.
- Findings: CR11-01 HIGH shared-oracle 512 pin breaks `TestSubstitutionLogFields`/`reference_fits_preview`; CR11-02 HIGH AC7(v) mixes T3 behavior into T1; CR11-03 MEDIUM superset-vs-fit 54 B; CR11-04 MEDIUM residual direction inverted. Open questions on optional-member constraints and AC1(ii) wording.
- Disposition: planner repair requested (r12).

### Round 12 — CodeReviewer (spec r12, candidate `failure-path-structured-content-r12`)

- Consumed: 1 unit (total 12/14). Remaining: 2.
- Verdict **REQUEST CHANGES** (2 HIGH, 4 MEDIUM, 2 LOW).
- Closed: CR11-01, CR11-02 (ownership split), CR11-03 (with caveat), CR11-04.
- Findings: F1 HIGH R3 unconditional vs gate-failing r4 fallback on bounded frames; F2 HIGH long-name fixtures lack `required:["tool_name"]`; F3 MEDIUM R2 sentinel vs AD3 fills; F4 MEDIUM validation candidate over-approximates; F5 MEDIUM AC4 bounds unpinned; F6 MEDIUM bounded message/result not value-checked; F7 LOW R4(d) qualifier; F8 LOW AC9 preview pin/self-reference; open questions (required object member classification, terminal 151 vs 150, §8 direction).
- Disposition: planner repair requested (r13).

### Round 13 — CodeReviewer (spec r13, candidate `failure-path-structured-content-r13`)

- Consumed: 1 unit (total 13/14). Remaining: 1.
- Verdict **REQUEST CHANGES** (1 HIGH, 3 MEDIUM).
- Closed: F2, F3, F4, F5, F6, F7, F8; F1 not soundly closed.
- Findings: HIGH optional-member rule still leaves a gate-fail-on-advertised hole (`properties.message.maxLength`); MEDIUM AC4(ix) green pre-change; MEDIUM `boundedPayloadTextDecode` truncated-payload semantics; MEDIUM AC7(v) publication lane.
- Disposition: final repair (r14) with the strict bridge-populated member rule; the r14 review will be the 14th and last unit.

### Round 14 — CodeReviewer (spec r14, candidate `failure-path-structured-content-r14`)

- Consumed: 1 unit (total 14/14). Remaining: 0. **BUDGET EXHAUSTED.**
- Verdict **REQUEST CHANGES** (1 HIGH, 2 MEDIUM, 2 LOW).
- Closed: CR13-02, CR13-04, CR13-05; CR13-01/03 partial.
- Findings: CR14-01 HIGH type-only `tool_name` contradiction (AC8(vi) suppressed vs rule 1/AC8(x) admitted); CR14-02 MEDIUM seven-key fallback fit-checked not validate-pinned; CR14-03 MEDIUM fit candidate fixed caps vs real names; CR14-04 LOW AC4(x) RED narrative pre-green; CR14-05 LOW finding-ID tracing.
- Planning branch stopped per S15. No Critic dispatch (blocking), no milestone authorization, no engineer dispatch, no implementation. Owner decision required to extend again or accept r14 with recorded debt.

### Owner extension +2 (2026-11-30)

- Owner message "extend budget by 2" → total 16. Consumed after round 15: 15. Remaining: 1.

### Round 15 — CodeReviewer (spec r15, candidate `failure-path-structured-content-r15`)

- Consumed: 1 unit (total 15/16). Remaining: 1.
- Verdict **REQUEST CHANGES** (2 HIGH, 4 MEDIUM, 2 LOW).
- Closed: CR14-01, CR14-03, CR14-04, CR14-05; CR14-02 partial (AC8(xi)).
- Findings: F1 HIGH gate-failed unfit entries take step 3 (text-only while advertised, A2 conflict); F2 HIGH gate-failed signal carrier in result_handle.go outside envelope; F3 MEDIUM AC8(xi) non-discriminating; F4 MEDIUM wrong-type rejection rows missing; F5 MEDIUM composed-schema keywords unseen; F6 LOW sentinel condition; F7/F8 LOW arithmetic and anchor drift.
- Disposition: final repair (r16); the r16 review is the 16th and last unit.

### Round 16 — CodeReviewer (spec r16, candidate `failure-path-structured-content-r16`)

- Consumed: 1 unit (total 16/16). Remaining: 0. **BUDGET EXHAUSTED.**
- Verdict **REQUEST CHANGES** (2 HIGH, 3 MEDIUM).
- Closed: CR15-F1, F2, F4, F5, F7 (delegated), F8 partial; CR15-F3 open.
- Findings: CR16-01 HIGH AC8(xi) non-discriminating/counter-row unsatisfiable; CR16-02 HIGH fallback `result` undefined for wrap+optional+no-text (would go text-only); CR16-03 MEDIUM nil-binding pinned rejection undeclared; CR16-04 MEDIUM `gateFailed` inert (no branch reads it); CR16-05 MEDIUM allow-list suppresses inert annotations (`description`/`title`/`default`).
- Planning branch stopped per S15. No Critic, no authorization, no implementation. Owner decision required.

### Owner authorization — one bounded repair + one review (2026-12-01)

- Owner message "go ahead" after the recommendation: planner r17 fixes exactly CR16-01..05 and the open question; one review checks the repairs and regressions. If that review blocks, stop and reassess rather than repeat.
- Review accounting: the r17 review is admitted as unit 17 under this explicit authorization.

### Round 17 — CodeReviewer (spec r17, candidate `failure-path-structured-content-r17`)

- Consumed: 1 unit (authorized unit 17). Verdict **REQUEST CHANGES** (1 HIGH, 5 MEDIUM, LOWs).
- Closed: CR16-01, CR16-02, CR16-04, CR16-05 (top level); CR16-03 unsupported.
- Findings: (1) HIGH `callPinnedTool` lacks `registeredDescriptor`; in-scope `registration.descriptor` (`projection.go:64,497-499`); `:305` passes `emptyContract()` despite a reachable descriptor. (2) MEDIUM AD5 decode-resume claim false. (3) MEDIUM property-level annotations (`properties.result.title`) over-suppress. (4) MEDIUM **A1 tension:** message capped at 144 escaped bytes truncates the body; full body only in `content`. (5) MEDIUM AC5 event assertion mismatched to preview vs terminal. (6) LOW rendered-name width oracle.
- Per the owner's bounded authorization, no further repair/review was dispatched. Planning stops for reassessment.

## Reassessment (2026-12-01)

- Design is settled; 17 rounds have reduced findings to one anchor fix plus oracle/scope items.
- One finding is owner-acceptance, not spec mechanics: **A1 "upstream error body preserved in the message"** vs the 144-escaped cap (full body preserved in `content`). This needs an owner interpretation before implementation.
- Property-level inert annotations should be admitted (mechanical, no authority change).
- 512/1536 budget arithmetic re-derived independently twice and holds.

### Owner A1 amendment — bounded body preservation (2026-12-01)

- Owner message: "Also accept a1."
- A1 is accepted as: the complete upstream error body is preserved unchanged in the upstream `content[]` blocks, and `message` carries a bounded, attributable prefix of that body (144 escaped bytes at default bounds) with the existing truncation marker semantics. This is the recorded interpretation of the ticket's "preserved in the message rather than swallowed": not swallowed, fully preserved in `content`, attributable in `message`.
- This supersedes the r17 review's open finding 4 (A1 tension). It grants no review unit by itself.

### Harness defect filed (2026-12-01)

- Confirmed `spec-lint` advisory false positive on package-qualified Go symbols, reproduced with a minimal fixture; filed as `spec-lint-bind/issues/05-spec-lint-symbol-drift-false-positives-on-package-qualified-.md` via the supported cross-root intake (index updated).
- The 17-round loop is not a new harness defect: `harness-stability/issues/05-editorial-drift-review-loop.md` already owns this class and records a prior 16-round occurrence. No duplicate filed; appending our occurrence requires separate authorization.
- `prepare-dispatch` nonzero exit with payload is documented by design and already covered by `gate-reliability/19`; not refiled.

### Owner authorization — final cycle (2026-12-01)

- Owner message "authorize one final cycle": planner r18 fixes exactly CR17-01..06 plus the recorded A1 amendment; one CodeReviewer review; on PASS proceed to Critic and implementation, on block stop without repeating.
- Review accounting: the r18 review is admitted as the final authorized unit.

### Round 18 — CodeReviewer (spec r18, candidate `failure-path-structured-content-r18`) — final cycle

- Consumed: final authorized unit. Verdict **REQUEST CHANGES** (1 HIGH, 2 MEDIUM, LOWs).
- Closed: CR17-02, CR17-03, CR17-04, CR17-05; CR17-01 reopened; CR17-06 vacuous.
- HIGH: the claimed in-scope handles do not exist — `registration` is declared inside the `default:` case (`tools.go:325`) while `rejectPinnedCall` is at `:354`; `:305` precedes the coordinator read (`:308`); `registration.descriptor` lacks serverID/rawName (on `unionTool.target`, `projection.go:64`). Fix: hoist `var registration *unionTool`, assign in `default:`, derive `publishedToolName`/`server`/cache key from `registration.target`; hoist the union read before `:305` or make `:305` `emptyContract()` and restate AC7(iii-c).
- MEDIUM: the >128-byte rendered-name rule is vacuous (`PublicToolNamePattern` caps at 128; fallback is a 54-char hash), so the AC9 oracle is unconstructible.
- MEDIUM: "gains four contract fields" vs "NO new field (CR16-04)" contradiction; reword to "no gate-failed flag beyond the four listed fields".
- LOW: unoracled property annotations; measured widths asserted not reproducible.
- Per the final-cycle authorization, no further repair/review dispatched. Planning stops.

### Owner authorization — surgical cycle (2026-12-01)

- Owner message "surgical": planner r19 edits only the reachability fix, the vacuous width rule, the contract-field contradiction and the LOW annotation/width cleanup; one CodeReviewer review. No other prose churn.
- Review accounting: the r19 review is admitted under this explicit authorization.

### Round 19 — CodeReviewer (spec r19, surgical candidate) — review blocked

- Verdict **REQUEST CHANGES** (1 HIGH, 1 MEDIUM, 2 LOW).
- Closed: CR18-03, CR18-04 annotations; CR18-01/02 partial.
- HIGH: AC7(iii-b) expects `backend_unavailable` for a nil-binding draining rejection, but the reachable path yields `unknown_tool` (nil binding + registration → `codeUnknownTool` at tools.go:332; `backend_unavailable` is only in the nested `default:` with a non-nil binding). Fix: assert `unknown_tool` and keep the target-derived `tool_name`/validator assertions.
- MEDIUM: AC9(d)'s over-bound omission half is unconstructible (`publishedToolName` hashes non-conforming names); define the helper or pin only the inclusive-128 boundary.
- LOW: `:311` should be `:312` (`var projected`); widths 107/175/102 remain in AD3/R3/§7/T1 despite the claim.
- Per the surgical authorization (one review; park if blocked), no further repair dispatched. This finding is a test-expectation error, not an architectural one.

### Owner authorization — micro-fix + one review (2026-12-01)

- Owner message "micro-fix, one review": planner r20 corrects exactly the four r19 findings; one CodeReviewer review. On PASS proceed to Critic; on block park.
- Review accounting: the r20 review is admitted under this explicit authorization.

### Round 20 — CodeReviewer APPROVE + Critic REVISE (final authorized pair)

- CodeReviewer: **APPROVE** (0 HIGH, 1 MEDIUM CR20-M1, 3 LOW citations). Recorded as seq 164, source `reviews/r20-code-reviewer.json`.
- Critic (`CritiqueFailurePathStructuredContentR20`): **REVISE**, findings C1/C2 (both MAJOR).
  - C1: the pre-`default:` rejection arms (`tools.go:314-333`) reach `:354` without consulting the live union registration, so an advertised repairable tool can receive a schema-invalid r4 envelope. Reopens CR18-01/CR20-M1. Minimal fix: hoist the union lookup after the coordinator read (before `:314`) and specify contract selection + deterministic rejection tests for those arms; `:305` remains the declared pre-auth residual.
  - C2: §7's Loki selector `{event="mcp_complete"}` treats a JSON field as a label, contradicting `docs/logging-contract.md:661-678`; timestamp/environment/version are collector-owned, not `observe.Entry`. Correct the query and ownership, and bind delivery/scrape verification to evidence or declare the external dependency.
- Critic observation could not be recorded: the run records no prose source path/digest (`E_CRITIC_SOURCE_DIGEST_MISMATCH`); this is the known critic-lifecycle gap, not a spec defect.
- To reach Critic admission for the code review, our just-written markdown round was removed and re-recorded against a JSON observation packet built from the real reviewer output and the real run invocation (backup: `.omp/plans/backup-r20-20261201T122446Z`). No verdict, finding or provenance was invented.
- Result: 1 PASS + 1 REVISE = not two passing reviews. Implementation remains blocked.

### Owner budget — 2 remaining (2026-12-01)

- Owner messages "set budget to 2" / "set remaining budget to 2": two CodeReviewer units remain.
- Cycle: planner r21 (Critic C1/C2) → CodeReviewer → Critic. If r21 review blocks, one unit remains for a second attempt; otherwise stop.

### Round 21 — CodeReviewer APPROVE + Critic REVISE (C3)

- CodeReviewer: **APPROVE** (0 HIGH, 1 MEDIUM absent-schema coverage gap, 3 LOW), recorded seq 165, source `reviews/r21-code-reviewer.json`.
- Critic: **REVISE**, C3 MAJOR — during the publication handoff (`projection.go:1009-1043`, demonstrated by `progressive_projection_test.go:382-408`) the union/new projection is committed before the handler swap; stale-handler rejections were repaired with the **new** contract, violating the still-advertised old schema (const old/new counterexample). Fix: bind the repair contract/attribution to the registered handler tuple and validate against the descriptor actually returned by `tools/list`; extend AC7 and T1/W09E.
- Closed by r21: C1, C2. Budget remaining after this review: 1.
- Disposition: planner r22 for C3; then the last CodeReviewer unit + Critic.

### Round 22 — CodeReviewer REQUEST CHANGES (last unit; budget now 0)

- Recorded seq 166, source `reviews/r22-code-reviewer.json`.
- C3 core counterexample repaired (handler-bound tuple; AC7(vi) discriminating), but the delta introduced:
  - H1: tuple `tool_name` uses `publishedToolName` (wire form) on the interest lane, where the served descriptor uses `effectiveWireName` (hash for >64-byte names); must use `registeredDescriptor.Name` and add a long-name interest oracle.
  - H2: threading `(serverID, rawName)` into `pinnedToolHandler`/`callPinnedTool` breaks out-of-envelope callers (`pinned_tool_benchmark_test.go:98,113`; `progressive_direct_execution_test.go:842,863`) so the suite cannot compile; needs a compatibility constructor or an envelope/consumer enumeration.
  - M1: AD8 tuple-key equivalence false for suppressed schemas (registered descriptor has nil OutputSchema while the publication key hashed schema bytes); absent/empty schema must be `repairable=false`.
  - M2: `registryDelta.add` type change has unlisted consumers (`projection.go:441`, add-site `:770-790`, `session_exposure.go:219-226`).
  - L1: tuple-absent fallback staging contradiction.
- Budget after this review: 0. No Critic. Implementation not started.
- Reassessment: 22 rounds, 189 KB spec, 0 implementation. The tuple design is correct but the change surface keeps growing; remaining items are five concrete edits.

### Owner authorization — surgical r23 + one review (2026-12-01)

- Owner message "surgical": planner r23 fixes exactly H1/H2/M1/M2/L1; one CodeReviewer review; then Critic if PASS.
- Review accounting: the r23 review admitted and consumed.

### Round 23 — CodeReviewer REQUEST CHANGES (1 HIGH, 3 MEDIUM, 1 LOW)

- Recorded seq 167.
- H1: zero-tuple fallback contradicts the unmodified `progressive_direct_execution_test.go:863` pin — the fallback must keep binding-only attribution (`:351-353`, `server` absent) and source only the schema; AC7(iii-d-α must assert that, or move the row to the tuple class.
- M1: `tools.go:334-335` (target mismatch) is unclassified; add to the stale-handler class and stage a re-pin.
- M2: `validateProjectionDescriptors` has three callers (`:427`, `:441`, `:964`), not one; keep the `[]*mcp.Tool` signature or enumerate all.
- M3: AC7(iii-d-α)/(iii-b) name no constructible rejection; name the arm-inducing state.
- L1: stale anchors (`:1038-1039`, `:733-758`, `:674`).
- Closed: CR22-01, CR22-03, CR22-02 compile (not behavior), CR22-04 partial.
- Budget after: 0. No Critic, no implementation.

### Owner decision — SCOPE-CUT (2026-12-01)

- Owner message "scope-cut": include the core advertised-schema failure path (the #183 pinned/proxied case), prune the hot-reload handoff/tuple machinery to a declared residual, one engineer task.
- Planner r24 produces the pruned spec; one CodeReviewer + Critic, then milestone authorization is still required before implementation.

### Scoped rounds — r24, r25

- r24 (pruned spec, 61 KB): CodeReviewer REQUEST CHANGES seq 168 — 2 HIGH (rejection arms bypass the fill; AC2 RED is identity), 3 MEDIUM, 3 LOW. Prune fidelity confirmed.
- r25 (surgical fix of those): CodeReviewer REQUEST CHANGES seq 169 — 2 HIGH: (CR25-01) #183's live branch may be the **non-error** wrapped-error reference-loss class, which no AC covers; (CR25-02) residuals (c)/(d)/(e) lack owner acknowledgement, and (c) permits the forbidden symptom. 5 MEDIUM, 1 LOW; CR24-02..07 closed.
- Evidence action: `Env5BranchEvidence` + `Repro183Wire` (telemetry-scout) — result: env5/env6 both succeed with structuredContent; every upstream Docker error is `isError:true` with S absent; bridge rejections are a distinct shape. The non-error class is a non-goal by evidence.
- Owner question cancelled; defaulted to the strict option: bridge caps win, every failure emits schema-valid S, full body in content[]. Residual (c) removed; only (d) tiny-ceiling remains.
- r26 dispatched.

### Scoped plan rounds r26–r28 (review budget exhausted)

- r26 CodeReviewer seq 170: 2 HIGH, 7 MEDIUM — publication verdict validated a different object than delivered; verdict/cost seam absent.
- r27 CodeReviewer seq 171: 4 HIGH — bounds absent at advertisement site; maxObject membership; no verdict carrier; AC exec-state vs fallback.
- r28 CodeReviewer seq 172: 5 HIGH — AC3(iii) cannot suppress; served-name regressed to publishedToolName; residual (d) guard does not convert preview drops; descriptor recomputes the verdict; outer catalog_changed arms reach :354 with zero projectedTool.
- Review budget for this planning task: 5 used (r24–r28). No Critic. No implementation. State: r28 canonical, `pending`, spec `c0dc47e6…292b`.
- Assessment corrected: r28's findings are spec-encodable (nine concrete edits); the blocker was budget, not capability.
- Owner decision (2026-12-01): extend the budget by 3. r29 fixes the nine edits; review unit 1 of 3.

## State snapshot (r10 halt — superseded by the owner extension)

- At the r10 halt: revision r10, `status: blocked` (authorization/reviews/frontier absent).
- Spec: `.scratch/failure-path-structured-content/spec-r10.md` sha256 `4801422a…af30` (superseded by r11/r12).
- Artifacts: `planner-spec-r1..r11-raw.md`, seeds/payloads r1..r11, bootstrap seeds r1..r11.
- No source/test edits; git tree unchanged by this planning work.

### Rounds 29–30 (extended budget)

- r29 (review unit 1 of 3): CodeReviewer seq 173, 4 HIGH / 4 MEDIUM / 3 LOW. Floor shape contradictory; no maxObject storage; impossible AC2(c) mutations; AC4 pin broken by the 3-arg descriptor. Fixes applied in r30.
- r30 (review unit 2 of 3): CodeReviewer seq 174, 2 HIGH / 5 MEDIUM / 2 LOW. Open: an S-less residual-(d) constructor is unnamed; AC1(i) fixture inverted (needs wire 65–128, short server, long rawName). Closed: H3/H4/M1/L2. Counts: 12 → 12 → 11 → 9 findings; HIGH 4 → 2.
- r31: final review unit (3 of 3).

- r31 (review unit 3 of 3): CodeReviewer seq 175, **0 HIGH** / 3 MEDIUM / 2 LOW. Closed CR30-H1/H2 and M1–M5, L1; remaining: missing AC2 oracles for rows `:39`/`:55-56`/`:118-119`; describe interest-lane 65–128 fallback untested; floor `execution_state` carrier unnamed; two anchor/ambiguity LOWs.
- Extended budget exhausted (5 + 3). No Critic. No implementation.

### Owner decision — set remaining budget to 3 (2026-12-01)

- r32 (unit 1 of 3) fixes the five r31 findings (0 HIGH): AC2 oracles for :39/:55-56/:118-119, describe fallback subtest, floor execution_state carrier, anchors, caller-scope ambiguity.

- r32 (unit 1 of 3): seq 176, 3 MEDIUM / 2 LOW — unnamed fixture publication seam, `server` source on union-only paths, adapter fields.
- r33 (unit 2 of 3): seq 177, 1 HIGH / 2 MEDIUM / 3 LOW — describe gate reads `coordinator.union` without the barrier (data race); property_path source ambiguity; AC1 constructor unparameterized; anchors/symbol/wording.
- r34: final review unit (3 of 3).

- r34 (unit 3 of 3): planner output chunked twice and lost; cancelled the redundant patch run.
- r35 (minimal rewrite, 77 KB, supersedes r22–r34): two reviewers ran because the revive-message did not start the first run; both verdicts **REQUEST CHANGES**.
  - Primary (recorded): 12 issues — 1 HIGH (the delivered real object is never validated; only maxObject is), 5 MEDIUM (member-set/property_path consistency, delivery-time validity path, missing oracles, row-5 gating, describe over-suppression), 6 LOW.
  - Duplicate (-2, same unit): agrees on real-object validation and property_path; adds the outer-arm hoist question.
- Budget 3/3 exhausted. No Critic. No implementation.
- Recommendation: narrow ACs to the observed #183 class (upstream `isError` + suppression) and defer rejection/describe/delivery-internal arms to a follow-up issue.

### Narrowed plan (new task, default 5)

- r36 (review 1): seq 179, 2 HIGH — suppression breaks projection pins; describe lookup keys. Fixed in r37.
- r37 (review 2): seq 180, 1 HIGH (AC1 seam cannot publish schema-bearing deps/names), 4 MEDIUM (suppressed-arm oracle, real-object const fill, executionState provenance, catalog-only oracle), 2 LOW. Closed CR36-H1/H2 and M1/M2/M4. Counts: 10 → 7.

### Narrowed plan rounds r38–r40 (budget exhausted)

- **Owner "narrow" (2026-12-01), verbatim:** "narrow" in response to: include the upstream isError failure delivery + suppression (the observed #183 class); defer rejection/describe/delivery-internal/union-barrier work. Not the same wording as the earlier SCOPE-CUT; the packet's "include the core advertised-schema failure path … prune the hot-reload handoff/tuple machinery" is the closest recorded earlier text; the packet's AC1–AC4 is superseded by this directive.
- r38 (review 3): seq 181, 2 HIGH (seam config; residual (c) re-entered against the strict-precedence default), 3 MEDIUM, 2 LOW.
- r39 (review 4): seq 182, 1 HIGH (no isError discriminator in the over-ceiling resolver), 3 MEDIUM (seam cannot enter paging; undeclared S-less ladder; seam step contradicts AC1(d)), 2 LOW.
- r40 (review 5): seq 183, 2 HIGH (R1 vs AD3 differ on merge-failure; duplicate deliveries change under-ceiling), 6 MEDIUM (shallow-copy alias invariant; AD3 sequencing; describe fallback violates A2; AC2(vi) mislabeled; AC2-drop provenance; priorRevision unresolvable + decisions empty), 4 LOW.
- Review budget: 5/5 for the narrowed task. No Critic. No implementation.
- Process corrections applied: ledger rounds recorded; packet↔candidate AC mapping recorded in §6 of the spec; state decisions remain empty because no AUTO-DECISION was recorded during these rounds (defect noted).
- Assessment: HIGH count across the narrowed task: 2,1,1,2 — not converging. Each fix exposes a new code-level contradiction (duplicate-frame identity, merge fallback, describe fallback) that only execution can settle.

### Owner decision — bounded engineer SPIKE (2026-12-01)

- Owner message "spike": implement the two narrowed behaviors against the working tree, uncommitted, and report the facts that settle the three open contradictions (merge-failure fallback, duplicate-frame S, describe with no union entry).
- This deviates from the spec-then-implement gate by explicit owner authorization; no delivery until the spike facts are folded into a reviewable spec.

### r41 round and provenance (review 1 of 2, 2026-12-01)

- Planner r41 spec: `.scratch/failure-path-structured-content/spec-r41.md`, sha256 `d3852d49a75a6bcf998801f23081a7041a27da59629e4bd3ec885d8f04102814`; prior r40 spec `.scratch/failure-path-structured-content/spec-r40.md` sha256 `270a77ab2ed0bc87999e89561012732157289ef4a307f7ce9ae7d8844c3b6158`.
- State recovery: r40 state archived verbatim at `.omp/artifacts/failure-path-structured-content/execution-state-r40-archived.json` sha256 `4cb21173df82c843af5ac0f9d8ce7671978b1fb90dbdf2fc469d83276f00c19f`; r41 state bootstrapped with `selectedBranchId: null` (packet `4a2d1a07d8620e8f734c3ea4f5628aa0a88e5f67a5637e2a501ac6f786134fbc`), so `record-authorization` can bind owner consent later.
- CodeReviewer r41: REVISE (1 HIGH R41-1 both-fail precedence; 2 MEDIUM R41-2 terminal site, R41-3 catalog-only describe; 4 LOW R41-4..R41-7). 9 of 12 CR40 findings closed.

### T1 attempt 1 — blocked (2026-12-02)

- Authorization `owner-authorization:98f4dba7…`; both review checkpoints waived (legacy, owner receipt) and bound; marker refreshed to the derived gate marker; state `ready`.
- Engineer `ImplementFailurePathStructuredContentR42` dispatched via managed T1 payload (preflight ok). Blocked: hashline edit parser rejected production replacements at `bounded_delivery.go:294-301` and `direct_execution.go:81-102`; `record-failure` recorded attempt 1, blocker `failure:T1`.
- Landed: test-only edits in `progressive_direct_execution_test.go` (helper ~105, tests ~205-365), `progressive_session_test.go` ~248-320, `tool_metadata_test.go` ~182, `tools_test.go` ~714. Production untouched. Latest focused RED exited 1 on the expected behavior assertions.
- Next: one read-only debugger pass for the parser rule and exact anchors, then one surgical redispatch (P03).
