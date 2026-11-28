# Ticket 06 review ledger

Budget: owner-set. Default S15 budget 5; the owner added 7 during this run ("add 7 to budget") for an explicit total of 12 completed CodeReviewer reviews. Counted units are actual completed substantive CodeReviewer observations.

| Unit | Candidate | Revision | Dispatch | Verdict | Source | Findings |
|---|---|---|---|---|---|---|
| 1 | token-efficient-tool-responses-ticket06-spec-r1 | r1 | ReviewTicket120SpecR1 | REQUEST CHANGES | `.omp/artifacts/token-eff06/review-cr-r1-source-bcf4c2f5-20261128T130118Z.txt` | F1-F12 |
| 2 | token-efficient-tool-responses-ticket06-spec-r2 | r2 | ReviewTicket120SpecR2 | REQUEST CHANGES | `.omp/artifacts/token-eff06/review-cr-r2-source-0e5a6d6e-20261128T131714Z.txt` | H1-H2, L1-L4; F1/F2/F5-F12 closed |
| 3 | token-efficient-tool-responses-ticket06-spec-r3 | r3 | ReviewTicket120SpecR3 | REQUEST CHANGES | `.omp/artifacts/token-eff06/review-cr-r3-source-5ea9a4c4-20261128T133045Z.txt` | M1, L5-L6; H1-H2/L1-L4 closed |
| 4 | token-efficient-tool-responses-ticket06-spec-r4 | r4 | ReviewTicket120SpecR4 | APPROVE | `.omp/artifacts/token-eff06/review-cr-r4-source-050ef05e-20261128T134002Z.txt` | L5 (MEDIUM, reopened) + L7 (LOW); M1/L6 closed |
| 5 | token-efficient-tool-responses-ticket06-spec-r5 | r5 | ReviewTicket120SpecR5 | APPROVE | `.omp/artifacts/token-eff06/review-cr-r5-source-8fea61b8-20261128T134639Z.txt` | M2-M3 (MEDIUM, citation-only); L5/L7 closed |
| 6 | token-efficient-tool-responses-ticket06-spec-r6 | r6 | ReviewTicket120SpecR6 | APPROVE | `.omp/artifacts/token-eff06/review-cr-r6-source-0ecfe266-20261128T140204Z.txt` | C1-C3 closed; M4-M5, L8-L9 |

Consumed: 6. Remaining: 6 of 12.

Critic on r5 (candidate r5): REVISE with C1-C3 (`.omp/artifacts/token-eff06/review-ct-r5-source-08c6f6f3-20261128T135126Z.txt`); repaired in r6 and re-reviewed at unit 6. Critic consumes no CodeReviewer budget unit.

Residual non-blocking: M2 (history bullet misnames r4's prior path) and M3 (logPagingEvent definition location) are provenance-text defects only; no R/AC/T, design or task grant is affected. Recorded for a final editorial pass; they do not alter the reviewed contract. CodeReviewer verdict on the exact r5 candidate: APPROVE.

## Findings (round r1)

| ID | Class | Severity | Root invariant | Current disposition |
|---|---|---|---|---|
| F1 | contract-contradiction | HIGH | Duplicate-preview sizing must be satisfiable at every config admitted by ticket-01 feasibility. | Open - r2 repair in progress. |
| F2 | retention-regression | HIGH | Small-result retention must not silently destroy ticket-01 large-entry retrievability without an explicit accepted rule and oracle. | Open - r2 repair in progress. |
| F3 | task-ledger | MEDIUM | Each task's declared file grant must permit its validation command to compile and pass at its boundary. | Open - r2 repair in progress. |
| F4 | performance | MEDIUM | Identity lookup on the delivery hot path must not sweep the whole store per invocation. | Open - r2 repair in progress. |
| F5 | identity | MEDIUM | A duplicate reference must not disclose a projection decision belonging to a different request. | Open - r2 repair in progress. |
| F6 | oracle-defect | MEDIUM | AC3's store-leg assertion must be true of the committed state it describes. | Open - r2 repair in progress. |
| F7 | coverage-gap | LOW | Every surface claimed in scope must have an AC. | Open - r2 repair in progress. |
| F8 | normative-order-drift | LOW | Exactly one normative identity component order. | Open - r2 repair in progress. |
| F9 | undefined-log-value | LOW | A logged operation value must be pinned and registered. | Open - r2 repair in progress. |
| F10 | ambiguous-oracle | LOW | AC1's total_bytes assertion must name its byte domain. | Open - r2 repair in progress. |
| F11 | coverage-gap | LOW | AC13's bullet count and identity-bearing pass-through subtest must be correct. | Open - r2 repair in progress. |
| F12 | oracle-defect | LOW | Aggregate-refusal oracle must saturate the bound with foreign namespaces, not self-evict. | Open - r2 repair in progress. |

## Owner scope change (2026-11-28)

Owner answer `scope=exclude-discovery`: bridge-generated discovery surfaces (search_tools/describe_tool/expose_tools) are excluded from duplicate reuse; file backlog issues as needed. Artifact `.omp/artifacts/token-eff06/owner-scope-decision-r8-20261128T151500Z.txt`. Spec r8 retires AC15.

Full-gate evidence: `go test ./...` failed in cmd/mcp-bridge — TestPromptPassThroughCT07 (`search payload revision = <nil>`) and TestBridgeRebindsServerEndpointOnRestartAndReload (`catalog_revision = <nil>`) because a second search_tools call returned a duplicate reference without catalog_revision.

| Unit | Candidate | Revision | Dispatch | Verdict | Source |
|---|---|---|---|---|---|
| 9 | token-efficient-tool-responses-ticket06-spec-r8 | r8 | ReviewTicket120SpecR8 | REQUEST CHANGES (T4-state HIGH, oracle vacuity MEDIUM, 2 LOW) | `.omp/artifacts/token-eff06/review-cr-r8-source-raw.txt` |

Consumed: 9. Remaining: 3 of 12.
