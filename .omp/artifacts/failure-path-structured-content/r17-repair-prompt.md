# Ready-to-dispatch planner repair — failure-path-structured-content r17

Status: NOT DISPATCHED. Blocked by S15 budget exhaustion (16/16 CodeReviewer units).
Dispatch only after owner authorization (extend budget) or equivalent explicit instruction.
Target spec: r17. Base: `.scratch/failure-path-structured-content/spec-r16.md` (sha256 f7628a2f…e5a4).
Review accounting after dispatch: the r17 review is unit 17 of an explicitly extended budget.

---

Round 16 CodeReviewer (candidate r16) returned REQUEST CHANGES (2 HIGH, 3 MEDIUM).
Produce the complete corrected specification as r17 (STATUS says r17), resolving all findings.
Keep the owner's targeted-suppression authorization and A1–A3.

## Findings

- **CR16-01 [HIGH] AC8(xi) is non-discriminating; its counter-row is unsatisfiable.**
  AD3's static rule already suppresses any `required:["property_path"]`, so (xi)'s fixture never
  reaches the fit-validate clause, and its "without `additionalProperties:false` → advertised" row is
  suppressed too (contradicts AC8(ii)). Fix: drop the unconditional required-`property_path` clause and
  let (xi) guard it, or rebuild (xi) with a compliant fixture that actually discriminates.

- **CR16-02 [HIGH] fallback `result` undefined for wrap + optional + no-text.**
  AD3 puts `result` in the fit candidate whenever the wrap flag is set; AD5 defines only text-fill,
  required→sentinel, or neither→omit. Omission diverges from the proof candidate, the gate rejects it,
  step 3 fires → text-only on an advertised tool. Fix: add wrap+no-text→sentinel (matching AD4) and pin it.

- **CR16-03 [MEDIUM] nil-binding pinned rejection is undeclared.**
  At `tools.go:354` `projected.binding` may be nil, so AD7 passes no contract and the r4 envelope lacks
  schema-required members for an advertised tool. R5 scopes residuals to upstream-populated members;
  AD7 declares only `:305`. Fix: declare both sites or take the schema from
  `registeredDescriptor.OutputSchema`.

- **CR16-04 [MEDIUM] `gateFailed` is inert.** Routing already follows `entry.isError` +
  `resultReferenceFits`, and a gate-failed reference IS the r4 shape, so no branch reads the flag;
  AC4(ix) is green pre-change and AC4(x) builds the entry white-box. Fix: delete the flag, or add a
  production-path oracle plus a branch that needs it.

- **CR16-05 [MEDIUM] the allow-list suppresses inert annotations.** Top-level
  `description`/`title`/`default` fall outside `{type, properties, required, additionalProperties,
  x-fastmcp-wrap-result}`, so ubiquitous FastMCP annotations lose advertisement although nothing
  constrains validation — beyond "cannot guarantee" and AD6's "never blanket". Fix: admit inert
  annotations as no-ops, or record the wider scope as an owner decision.

## Open question
- `json.Decoder.Token()` cannot recover a mid-token-cut string; AC9(d)'s truncated-prefix capture needs
  an explicit parser, and its "default applies" conflicts with `entry.upstreamCode` precedence.

## Constraints
Deterministic, one engineer, exact files/lines, RED/GREEN specified but unrun. No value sampling.
State envelope changes explicitly. Return the COMPLETE r17 specification in `specification` and a short
`handoff`.
