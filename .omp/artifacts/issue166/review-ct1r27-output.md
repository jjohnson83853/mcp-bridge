### Verdict
REVISE

Spec ID: search-readonly-hint-r27
Revision: r1
Findings by ID: C1 (CT1R25-C1 reopened)

**C1 — MAJOR · HIGH confidence — the 13-path amendment repairs completion containment, but not write authorization.**

**Source:** `.omp/artifacts/search-readonly-hint-r26-spec-r1.md:84` requires the prior canonical `writePaths` plus “exactly these 13 paths.”

Three additional projection write effects remain absent:
- T3: `internal/service/discovery_paging_test.go`
- T3: `internal/config/tool_metadata_test.go`
- T4: `internal/service/progressive_concurrency_lifecycle_test.go`

These effects appear at candidate `:73-74` and canonical `.omp/plans/execution-state.json:280-281,318`, but not in canonical `writePaths` (`:106-135`) or the proposed replacement `.omp/artifacts/issue166/envelope-amendment-r25.json:7-47`.

**Failed invariant:** every declared write effect must be authorized by a canonical **write** root. Completion capture accepts read **or** write roots (`/home/opencode/.omp/agent/workflow-policy/execution-completion.mjs:141-168`), explaining the 13-path calculation. Dispatch instead checks write effects exclusively against `writePaths` (`execution-contract-binding.mjs:454-468`), invoked by task eligibility and dispatch validation (`execution-contract.mjs:344,601-603`).

**Consequence:** successful T1/T2 completion cannot establish T3/T4 feasibility. After the proposed amendment, T3 and T4 remain subject to `E_EFFECT_OUTSIDE_ENVELOPE`; directory read grants do not authorize their missing writes.

**Minimal amendment:** add these three exact paths alongside the thirteen already named—sixteen additions to the current 27-path list. Update the amendment artifact and verify every T1–T6 projection write effect against canonical write roots, separately from completion-input containment. Preserve task ownership and ACs; obtain applicable owner authorization rather than treating this review as consent.

**Verified closure portions:** adoption really preserves the live envelope (`execution-revision-adoption.mjs:1538-1542`); explicit envelope amendments support full-list replacement (`execution-amendment.mjs:104-164`) and retain authority checks (`:360-364`). Thus the mechanism correction is sound, but missing-set completeness is not closed. This reopens the same containment finding. Newly inspected dispatch validation exposes the distinction missed by the completion-only calculation; the earlier miss’s cause is otherwise unknown.

**Coverage/limits:** reviewed the changed envelope through the bound scope packet, projection and canonical consumers; reused prior review coverage for unchanged contracts. §7/rollback remain unchanged; no dependency is introduced. Read-only static review: no commands, mutations, hash recomputation or runtime checks. CR8’s complete-closure claim must be reconsidered; execution checkpoints remain binding.