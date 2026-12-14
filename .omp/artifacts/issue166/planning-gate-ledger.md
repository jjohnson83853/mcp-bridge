
## Ledger
- CR1 REQUEST CHANGES (unit 1/20): CRITICAL blast-radius effects missing 2 pinning tests; HIGH AC3 patch-null, wire-null vs AD2, capture scoping; MEDIUM chunk parse, AD4 rationale, AC9 oracle; LOW AC6 wording. Budget note moved here: 
Owner budget 2026-12-14: +15 (cap 20). Candidate r1b registered (r1a dead: missing core/tool_metadata.go + observe/metrics.go inputs). CR1 dispatched, preflights exit 0. Canonical transitioned: oauth-scopes suspended beneath search-readonly-hint r0.

- CR1 REQUEST CHANGES bound (unit 1/20, invocation d2b36d40). Findings F1 CRITICAL + F2-F8.
- Repairs: r2 (F1-F8) -> r3 (citations) -> r4 (receipt paths) assembled; sequential adoption impossible (r2 projection lacks receipts/requires/evidenceIds) -> combined deltas vs spec-r1: r5 (requires missing), r7 (+requires), r9 (+evidenceIds []) adopted r1 (candidate r10, packet 0d61cb13) after owner authorize-bounded + record-authorization (T1-T6).
- Adoption overwrote spec-r1.md (state spec path) breaking scope-packet prior binding; retained prior restored to spec-r1-retained-1d925eea.md (sha 1d925eea...), combined delta r14 vs retained prior, scope-r14 prior path intact.
- Review candidate r15 registered (full inputs); CR2 prepared+checked exit 0, dispatched.
- CR2 REQUEST CHANGES bound (unit 2/20, ReviewSearchReadonlyR15): F1 HIGH effect sets, F2 R4 pin-view, F3 R1 miss exception, F4 ticket binding, F5 core.Validate, F6 AD5 undefined, F7 T5 prose. F2-F8 of CR1 closed; F1 reopened-expanded.
- Ticket restaged AC-3 (sha d993269a, 3338B). Adopted spec retained at spec-r1-r1-retained-12218a47.md. Repair8 dispatched vs retained prior.
- Repair8 delta-r16 assembled (64c0277d), lint 0, adopted into state r1 via retained prior (candidate r17). CR3 prepared+checked exit 0.
- CR3 REQUEST CHANGES (unit 3/20, ReviewSearchReadonlyR17): CR2 F1 reopened-expanded (tool_metadata_test + 4 cmd pins -> T4; serve_hybrid_metadata -> T3; AC12/envelope/validate restate), LOW refiner digest, LOW T5 prose residue. F2-F7 closed.
- Repair9 delta-r18 assembled (8d34aa30), lint 0, adopted r1 (candidate r19). CR4 prepared+checked.
- CR4 REQUEST CHANGES (unit 4/20, ReviewSearchReadonlyR19): HIGH serve_test.go + serve_oauth_test.go unowned pins -> T4; LOW overlapping effect grants (trim T5 to README+receipt, drop discovery_paging from T4).
- Repair10 delta-r20 assembled (4298067a), lint 0, adopted r1 (candidate r21). CR5 prepared+checked.
- CR5 APPROVE (unit 5/20, zero issues) recorded seq208 via overlay packet + record-review-round. CT1 prepared+checked, dispatched.
- CT1 REVISE C1 MAJOR (critic, no budget unit): AC10/T4 observability verification incomplete (no metric scrape/log delivery bound verification, no deployment exception); §7 stale T5 vocabulary assignment.
- Repair11 delta-r22 assembled (7f9f0105), lint 0, adopted r1 (candidate r23). CR6 prepared+checked.
- CR6 APPROVE (unit 6/20, 3 LOW editorial) recorded seq209. Critic r23 prepared+checked.
- CT1-r23 PASS recorded (bind committed). record-reviews synced: authority_ready=true, impl frontier T1+T2. Engineer T1/T2 prepared+checked.
- CR6 APPROVE seq209; CT1-r23 PASS recorded. authority_ready=true.
- Engineer provider 400 (opencode-go muse-ember-free privacy): workaround spawn + immediate model write task:high (deepseek fallback) proved on T1-4 (12m1s, receipt valid). T1 completion recording blocked: state envelope writePaths omit receipt_T*.json (E_PATH_ESCAPE). Planner envelope repair12 dispatched in parallel with T2.
- CR7 APPROVE seq210 (premise later refuted). CT1-r25 REVISE C1: adoption preserves envelope (execution-revision-adoption.mjs:1538-1542); prior already named receipts literally. authorize refused E_AUTHORIZATION (reviews missing) -> deadlock; planner textual-mechanism repair13.
- CR8 APPROVE seq211 (2 LOW). CT1-r27 REVISE C1 reopened: 13-path amendment fixes completion containment but dispatch write authorization also misses T3 discovery_paging_test.go, T3 config/tool_metadata_test.go, T4 progressive_concurrency_lifecycle_test.go (16 additions needed total). STOPPED per owner instruction after critic.
- CR9 APPROVE seq212; CT1-r29 PASS recorded; record-reviews synced; authorize envelope amendment (27+16=43 writePaths) applied; T1+T2 completions recorded (ev-t1-166-r1, ev-t2-166-r1). Frontier T3.
- CR11 APPROVE seq214; CT1-r33 PASS; sync+authorize envelope (45 writePaths). T4 completed+verified; adoptions had reset T1-T3 statuses -> re-recorded T1-T4 with ev-*-r2 ids, all done. Frontier T5.
