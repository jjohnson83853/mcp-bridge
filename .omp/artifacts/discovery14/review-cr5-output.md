## Code Review Summary
Mode: specification · repair pass 4 · candidate discovery-enrichment-r5 (r5), bound to review-scope-r5 (changed: design, tasks, status, acceptance, evidence, release; unchanged regions at recorded hashes). HEAD sources read: serve.go, wiring.go, command.go, config.go, bounds.go, search.go, bm25.go, reconcile.go, snapshot.go, reload.go, embedding.go + tests. No build/test/LSP executed.

CRITICAL 0 · HIGH 0 · MEDIUM 0 · LOW 1

### Closure Evidence
- CR-R4-01 CLOSED: T3 input carries `settings config.Command` (spec:39,51); AC5 oracle uses `config.Command{Search: config.SearchSettings{IndexedTextMaxChars:256}}` (spec:106). Verified wiring.go:61-68 returns `config.Command`; `Command.Search` is `config.SearchSettings` (command.go:39,51); `Config.Search` is `map[string]any` (config.go:75). No `settings config.Config` remains.
- CR-R4-02 CLOSED: `readOptionalSetting(c,section,key,target any)` beside `readOptionalSequence` (command.go:227); absent→nil/zero, present delegates to `readSetting` typing (`*int`→`integerValue`), wrong type `setting_type`; contingency deleted from T2 (spec:50); AC3(a1) subcases (spec:104). Feasible: `c.section` nil-safe (command.go:261); `setting_missing` at command.go:171,177.
- CR-R4-03 CLOSED: v1 retained in T1 (prohibited, spec:49), bump in T2 atomic with wiring.go:314 (spec:27,39,50,149); AC4 counterexample (spec:105), AC5 "v2" assertion (spec:106), release (spec:199-203) coherent; spec:44 lists the T1 bump only as rejected. Verified search.go:24, search.go:230 digest join, wiring.go:350.
- T2 owns all embedder call sites (wiring.go:307 def; serve.go:307; serve_oauth_test 1381/1386/1391; embedding_env_durable_test:51). `searchSettings` at wiring.go:376; `ReloadDeps` at reload.go:24.

### Issues
[LOW][statement-contradiction] T3 rollback text says v1, target state is v2.
File: spec:204 (release T3 bullet)
ID: CR-R5-01 (pre-existing in r4; r5 claims coherent release edit)
Confidence: HIGH
Issue: "revert service/wiring changes ... next refresh recomputes v1 hashes and re-embeds v1" — reverting T3 lands on T2, which stamps "v2" (spec:27,50); the next refresh recomputes v2 hashes. Only the pre-change v1 binary recomputes v1. An operator verifying `format_version=="v1"` would misread correct v2 recovery as failure.
Fix: "recomputes v2 hashes and re-embeds at v2; only a rollback to the pre-change v1 binary recomputes v1 hashes."

### Open Questions
[MEDIUM] AC7 under-cap large-enum case still missing. spec:108. Confidence MEDIUM. Carried CR4 open question, unchanged in r5: a 100k-value enum likely exceeds `MaxIndexedSchemaBytes` (262144) and exercises only the cap short-circuit, leaving in-cap enum truncation (R6's named case) untested. Fix: add ~20k short-value enum to `TestFormatIndexedTextPathologicalSchemasBounded`.
[LOW] spec:199 "key may be added any time" overstates a T2-only binary: index.go/tools.go still hash at interim 4096 while the embedder uses the configured budget, so mergeVectors refuses whole passes (keyword-only, visible reasons) until T3. Acknowledged safe degradation (spec:154). Fix: scope "any time" to the T3-complete binary. Confidence MEDIUM.

### Positive Observations
Repair consistent across all changed regions; every r5 anchor resolves (serve.go:120; wiring.go:61-68/314/329/350; command.go:39/51/171/177/227/261; config.go:75/698/992; bounds.go:120-131; search.go:24/71/251/268/366-368/451-456; reconcile.go:146-151; snapshot.go:407; reload.go:24; bm25.go:17; edge_test.go:116). Projection/acceptanceIds consistent (T2=AC3,AC5; T3=AC4,AC5,AC6,AC10,AC11); R1-R8 fully mapped; CR-R4-03 oracles fail on either half.

### Review Limit
Planning feasibility only; no build/test/runtime run; ticket/hashes not recomputed (read-only tools).

### Recommendation
APPROVE