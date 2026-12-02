# Ready-to-dispatch planner repair — failure-path-structured-content r11

Status: NOT DISPATCHED. Blocked by S15 budget exhaustion (10/10 CodeReviewer units).
Dispatch only after owner authorization (extend budget) or equivalent explicit instruction.
Target spec: r11. Base: `.scratch/failure-path-structured-content/spec-r10.md` (sha256 4801422a…af30).
Review unit accounting after dispatch: r11 review would be unit 11 of an explicitly extended budget.

---

Round 10 CodeReviewer (candidate r10) returned REQUEST CHANGES with 0 HIGH, 2 MEDIUM, 4 LOW.
Produce the complete corrected specification as r11 (STATUS says r11), resolving all findings.
Keep the owner's targeted-suppression authorization and A1–A3. No new owner decision is needed.

## Findings

- CR10-01 [MEDIUM] Typed conditional representatives. Clause 2 forbids constraints beyond type, but type
  is a constraint: an optional `properties.property_path: {"type":"integer"}` passes the representative
  (fixed representative must then be an integer) while runtime invalid-args delivers a string
  (`FirstInvalidPropertyPath`), gate-fails, and r4 emits schema-invalid S. Fix: pin representatives to
  the delivered runtime types (strings) for `property_path`/`lookup_miss`/`miss_segment`, so any
  non-string-typed requirement on them is unrepairable/suppressed; add the AC8 row.

- CR10-02 [MEDIUM] `retryable`/`tool_name`/`server` disposition. `retryable` is classed fixed
  (`retryable:false`) and omitted from the open-varying suppression list/AC8(i), but the primary path
  preserves upstream `retryable` verbatim (`error_attribution.go:86-116`; AC2-A asserts `true`). A
  `required:["retryable"], const:false` schema is advertised while `retryable:true` deliveries gate-fail.
  Same class for `tool_name`/`server` const/pattern (AC1(ii) preserves upstream `tool_name`; AC8(vi)
  advertises server patterns). Fix: state the bridge-supplied scope in AD3/R5 explicitly (preserved
  upstream values are not bridge-supplied) and add the AC8 row, or extend the suppression class.

- CR10-03 [LOW] Arithmetic. Duplicate sizing metadata is 175 bytes (not 174); terminal 151 is right;
  wrapper 107; six+result scaffolding 102. Budget = 640, margin = 96, not "≥100". Fix the figures;
  caps 544 still fit and `resultReferenceFits` remains authoritative.

- CR10-04 [LOW] Seed `isError`. Pin `isError=true` for all three seed shape checks; the metadata's
  `is_error:false` is a different field (`omitempty`).

- CR10-05 [LOW] `config.MaximalTerminalMetadata()` is unused. Either use it as the terminal seed or drop
  it; assert equality with `terminalSizingMetadata` in AC9(b).

- CR10-06 [LOW] Primary `result` long-body fill is unpinned (only `message` asserted). Assert `result`
  explicitly in AC1(iv).

- Open question: AC1 pins one text block; define the message source for multi-block or non-text upstream
  error content.

## Constraints
Deterministic, one engineer, exact files/lines, RED/GREEN specified but unrun. No value sampling. State
envelope changes explicitly. Return the COMPLETE r11 spec in `specification` and a short `handoff`.
