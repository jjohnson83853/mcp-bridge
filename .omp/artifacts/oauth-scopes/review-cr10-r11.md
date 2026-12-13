## Code Review Summary

**Mode:** Specification · **Pass:** Repair (CR9 F1–F3, r11)
**Candidate:** `.omp/artifacts/oauth-scopes-spec-r3fix4-spec-r11.md` (sha256 `1ed7979...`, matches review-scope-r11 and assembly registry)
**Files Reviewed:** 10 (candidate, packet, state, 7 source seams)
**Total Issues:** 1 open (LOW), 0 new

### By Severity
- CRITICAL: 0
- HIGH: 0
- MEDIUM: 0
- LOW: 1

### Closure evidence (supplied F1–F3)
- **F1 CLOSED** (statement-contradiction). T8 (:88) limits the hide set to search/tools-list/prompts-list and puts `describe_tool` in the explicit-denial set; Observability (:205) keeps describe non-silent. T4 (:84) asserts describe denial = exactly one record + one increment, and each silent route = zero records + zero increments (matching `session_exposure.go:175`). Consistent with AC10/AC16.
- **F2 CLOSED** (stale-citation). Evidence (:193) retains the checkable invariant (directRequestOwner citations = `tools.go:393-402`, incl. typed-nil guard) and removes the self-referential literal. Repo grep finds no superseded citation; `tools.go:393-402` verified.
- **F3 OPEN** (ledger-state-drift, LOW). Status (:103) discloses the pending coordinator amendment, but `.omp/plans/execution-state.json:207` still omits `internal/service/projection.go`, `name_grammar_test.go`, `docs/logging-contract.md`, `reload.go`, `reload_test.go`. Spec Envelope already names the correct union; until the state rebind, T4/T6/T7 dispatch would raise `E_EFFECT_OUTSIDE_ENVELOPE`.

### Issue
[LOW][ledger-state-drift] State envelope lags the spec Envelope
File: `.omp/plans/execution-state.json:207`
ID: r11-F3
Confidence: HIGH
Issue: `writePaths` omits the five paths the candidate Envelope authorizes. Not a spec-normative defect and explicitly disclosed, but implementation dispatch is blocked while it stands.
Fix: Coordinator updates `envelope.writePaths` to the five-path union and rebinds the packet digest per Status, before T4/T6/T7 dispatch.

### CR-1..CR-8 retention
Verified in unchanged normative sections: session-record-first with branch(0) only on empty id (Design :24/:28), `MCP_SESSION_ADMISSION_ENABLED` gate (:52), pinned-enumeration omission/AC7, exposure-is-not-authorization and formatter-only logging (:58), duplicate-id/value rejection scoped to Enabled (R4/:48), canonical `authorizationDigest` (T1 :81), bind/renewal-relative `authDeadline` (:54/:56), search post-ranking filter + prompts denial pair (T5 :85). No regression from the tasks/status/evidence delta.

### Projection and feasibility
AC↔task symmetry holds manually for AC1–AC17; dependencies are acyclic (T1↔T2 direction matches state: T1 blockedBy T2); Envelope equals T1–T8 effects union; state task projection matches the candidate. Seams are implementable: `tools.go:282/393-402/420-423`, `session_exposure.go:29/175`, `prompts.go:23/52/130`, `middleware.go:240/247/402/410`, `metrics.Handler`, inbound binding gate `:527-534`.

### Security
The delta changes no secret handling. F1's assertions do not weaken session-record-first resolution, static-credential binding, or the no-token/hash/payload logging invariants. No new credential or session-isolation exposure found.

### Review limits
Read-only inspection; no tests, lint, spec-lint, or independent sha256 computation (no shell). Digests are taken from the assembly registry and packet; CR-1..CR-8 closure is retained-section inspection, not re-execution.

### Positive Observations
The F1 repair is precise across T4/T8/Observability; F2 removes the self-defeating citation while keeping the falsifiable invariant; Status is transparent about the one remaining coordinator action.

### Recommendation
APPROVE
