# GH-181 oauth-groups-claim — planning gate ledger

Budget: owner-set 20 completed CodeReviewer reviews total; 5 consumed by GH #165 (CR1-CR5). 15 remain for #181.

| ID | Class | Severity | Anchor | Disposition |
|---|---|---|---|---|
| CR1-F1 | statement-contradiction | MEDIUM | spec:29 vs 7,91 | OPEN — AD5 scope/scp guard vs R3/AC3: carve-out or drop guard |
| CR1-F2 | ac-not-falsifiable | MEDIUM | spec:93 vs 46 | OPEN — malformed-group middleware admission oracle |
| CR1-F3 | statement-contradiction | MEDIUM | spec:96 | OPEN — AC8 method/kind inspection + rubric |
| CR1-F4 | stale-citation | LOW | middleware.go/config.go | OPEN — correct ranges (parseScopes ends 126, Config 8-13, const 17-22, NewConfigFromEnv 27-34, literal 449-459, fmt.Sprint 118) |
| CR1-F5 | ledger-state-drift | LOW | spec:42 vs 30 | OPEN — list slices import in write set (b) |
| CR1-F6 | shared-oracle | LOW | spec:89-93 | OPEN — distinct subtest row per AC |
CR1 verdict REQUEST CHANGES (181 unit 1; overall unit 6/20).
CR2 verdict APPROVE (181 unit 2; overall 7/20); 3 LOW non-blocking: testConfig :19-24/helpers :26-47 anchors, slices import in middleware_test (f), Claims{Groups:nil}.HasGroup rows explicit. Accept as engineer notes (add slices import + HasGroup nil rows during T1; anchors are spec-text only).
CT2 verdict REVISE (181 unit 3; overall 8/20). C1 MAJOR: R1/AC1 exactly-equal vs AD3 empty-drop; [""] nil vs [""]. Fix: reconcile R1/AC1 (drop empties; all-empty nil), add mixed/all-empty rows; fold CR2-F1/F2/F3 residuals.
CR3 verdict APPROVE (181 unit 4; overall 9/20). CT2-F1/CR2-F1/F2/F3 CLOSED. 2 LOW non-blocking: whitespace-only array element row (engineer pins [" "] -> nil or trim-drop), AC2-string-empty-fields concrete input (",,ops,,dev,," -> [ops dev]).
CT3 verdict PASS (181 unit 5; overall 10/20). CORRECTION to CR3-F1 note: CR3-F1 whitespace advisory REJECTED per CT3 — AD3 preserves whitespace in array elements ([" "] -> [" "]); engineer follows AD3 verbatim, no trim. CR3-F2 concrete fixture ",,ops,,dev,," -> [ops dev] permitted (spec-determined).
