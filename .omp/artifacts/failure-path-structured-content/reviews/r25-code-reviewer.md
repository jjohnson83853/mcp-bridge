## Code Review Summary

Mode: specification, initial pass. Candidate `failure-path-structured-content-r25` (`spec-r25.md`), reviewed against ticket A1–A3, ledger incl. seq168 r24 review, refinement-r0, root-cause-r0, and live bytes.

**Files Reviewed:** 21 (6 artifacts + 15 source/test files)
**Total Issues:** 8 — HIGH 2, MEDIUM 5, LOW 1

### Issues

[CR25-01][HIGH][evidence/acceptance] AC1–AC4 can all pass while the owner's #183 symptom persists. `spec-r25.md` §1(e) + §3 UNKNOWN + `root-cause-r0.md` hypothesis #1 (non-error wrapped-error bounded-reference loss, "low for the live branch"). No AC exercises the non-error class.
Fix: capture the env-5 raw result before implementation, or record an owner decision that A1 is satisfied on the failure branch only; the runbook/ticket comment must not claim #183 closed.

[CR25-02][HIGH][authority] §1 labels residuals (c)/(d)/(e) "owner-scoped", but the recorded 2026-12-01 decision names two residuals ((a)/(b)); (c) still lets an advertised tool emit the same caller-side output-validation error A1 forbids, and no owner record accepts that carve-out.
Fix: obtain/record an explicit owner decision for (c)/(d)/(e); label them planner-declared pending acknowledgement.

[CR25-03][MEDIUM][contract-contradiction] R1 "**every** failure delivery … carries (a)–(e)" is contradicted by §4 rows 5/6 (`tools.go:305`, `:314-337`): no-binding rejections keep the r4 map, which lacks the wrap fixture's required `result` and therefore fails R1(b) validation; R4/(b) declares it.
Fix: qualify R1 to the constructor-covered arms (rows 1–4, 7–9).

[CR25-04][MEDIUM][contract-contradiction] R1(c) (message = bounded 144-escaped prefix) vs R1(d)/AD4(1) "deep-copy upstream members verbatim, add only absent": an upstream-supplied `message`/`code` survives uncapped and is not fit-checked; on AD4(2) the bounded object would overwrite it. Untested (AC1 bodies never carry a `message` member).
Fix: state precedence (bridge caps win on failure frames of repairable tools) or declare a residual with an oracle.

[CR25-05][MEDIUM][contract-contradiction] R1(e) "no non-required member is added" vs AD3(1)/AD4 wrap-gated `result` fill, which adds `result` for `x-fastmcp-wrap-result` schemas even when not required. AC1's fixture requires `result`, so the divergence is invisible.
Fix: qualify R1(e) with the wrap exception, or restrict the fill to required members.

[CR25-06][MEDIUM][incomplete-coverage] The disposition table claims "every failure return on the scoped path" but omits delivery-internal bridge errors: `bounded_delivery.go:52` (encode failure), `:119` (retained result unavailable), `:269` (`guardEmptyBoundedFrame`). All emit r4 maps (missing required `result`) on advertised tools; `:52`/`:119` have the contract in scope. CR24-01 is therefore only partially closed.
Fix: add rows and route them through the constructor; `:269` needs contract threading or a declared residual.

[CR25-07][MEDIUM][feasibility] AD3(2) fit-checks "the duplicate-reference metadata" via `resultReferenceFits`, but (i) the function is `bounded_delivery.go:248`, not `:251`; (ii) no config accessor exists for the duplicate seed (§3/T1 list only three: `:365`, `:388`, `:223`); (iii) production measures duplicates with `duplicateResultPrefix` (`:307-350`), not `resultReferenceFits`, with handle/`MaxUint64` seeds. If the publication check under-covers, AC1(d)'s duplicate frame silently drops the reference at default bounds → text-only failure while advertised (residual (d) is scoped to shrunk ceilings/unfit fallback only).
Fix: name the duplicate-seed builder (service-local) and pin byte equality in AC1(d).

[CR25-08][LOW][stale-anchor] `direct_execution.go:44`/`:51` are the `property_path` assignment and `backendCallID`; the returns are `:39`/`:47` (§3's ":39-51" → ":36-48"). Nested `default:` is `tools.go:340`, not `:344`. AC3(v)'s "optional-integer fixture `tools_test.go:717`" is the rejection-loop line, not a fixture.
Fix: rebind to grep-verified lines.

### Open Questions
- `x-fastmcp-wrap-result` tolerance in jsonschema-go is unverified; AC1(f) is the declared tripwire. Confidence: LOW.
- AC3(vii) ("no `catalog_changed`") needs a post-republish steady-state precondition, else the declared handoff-window (a) makes it flaky. Confidence: LOW.
- AC1's "fixture variant of `newDirectExecutionFixture`" builder is unnamed; it is only feasible if added in-envelope (`progressive_session_test.go`/`progressive_projection_test.go` are not in writePaths). Confidence: LOW.

### Positive Observations
Prune fidelity verified: no tuple/`registeredTool`, no `registryDelta`/`unionTool` change, no handoff AC, no stale-handler special-casing, no fallback row, no caller-enumeration claim. Single T1, write set matches. No out-of-envelope signature break: `sdkToolDescriptor` has exactly one production caller (`projection.go:257`) and four test sites (37/65/75/173, all in envelope); `rejectPinnedCall` has exactly `:305`/`:354`; `outputSchemaContract`'s signature is unchanged so `result_handle_test.go:712` compiles; contract literals are keyed and confined to `bounded_delivery.go`. Preservation pins are genuinely repairable (`{"type":"object"}`, rows/integer, content/string, const fixture) and the base direct fixture carries no `OutputSchema`, so the r4 suite really passes unmodified. AC2's RED is genuine (`errorResultWithAttribution` emits no `result`). AD5 is feasible; served name is reachable via `registeredName` (`tools.go:282`/`projection.go:1042`) without a tuple. R3(c)'s grep claim verified (no sentinel/wrap handling in current bytes). Config helpers are unexported at `:223/:365/:388`.

### Closure Evidence
CR24-02/03/04/05/06/07 closed. CR24-01 partial (→CR25-06). CR24-08 partial: `:325` and the accessors are corrected, but new drift was introduced (CR25-08).

### Limits
No shell/compile/test/LSP: RED/GREEN are specified, not run; the candidate sha256 was not recomputed.

### Recommendation
REQUEST CHANGES
