## Code Review Summary

**Mode:** specification, repair pass. Candidate `.omp/artifacts/discovery-filters-kind-r2-spec-r2.md` (r2). Read-only; no builds/tests/git run; source anchors checked in working tree.

**Files Reviewed:** 15 (candidate, ticket, refiner, prior CR, cited sources/tests)
**Verdict (PASS/REVISE/FAIL):** REVISE
**Total Issues:** 4 (CRITICAL 0, HIGH 0, MEDIUM 2, LOW 2)

### Issues

[MEDIUM][test-oracle] CR-S5 wrong-type payloads are not valid JSON
File: `.omp/artifacts/discovery-filters-kind-r2-spec-r2.md:118` (also `:30`)
ID: CR-S5-R1
Confidence: HIGH
Issue: AC1 specifies non-string `kind` element “as in `[tool,1]`” (and prose `alpha` for `exclude_servers`). Literal `[tool,1]` is malformed JSON, so the decoder rejects at JSON syntax, not the `*[]string` element type check; the intended wrong-type oracle passes for the wrong reason.
Fix: Pin valid JSON payloads: `{"query":"x","read_only_only":"true"}`, `{"query":"x","exclude_servers":"alpha"}`, `{"query":"x","exclude_servers":[1]}`, `{"query":"x","kind":["tool",1]}`.

[MEDIUM][spec-contradiction] “byte-identical” policy-disabled wording contradicts R4
File: `.omp/artifacts/discovery-filters-kind-r2-spec-r2.md:53`, `:71`
ID: CR-R2-2
Confidence: HIGH
Issue: Design says with policy disabled behavior is “byte-identical to today”, and T2 prohibits “changing the policy-disabled path in any observable way”, while R4/AC4 and T2 themselves add `kind` to every result (and R1 accepts new fields) on that same path. Verification could treat the mandated change as a violation.
Fix: Qualify both statements as authorization/filtering behavior unchanged apart from the mandated additive `kind` field and new accepted inputs.

[LOW][evidence-accuracy] Stale paging golden citation and incomplete exact-field pin scope
File: `.omp/artifacts/discovery-filters-kind-r2-spec-r2.md:71,121,143`
ID: CR-R2-3
Confidence: HIGH
Issue: Golden hit row is `internal/service/discovery_paging_test.go:116` (payload `:119`), not `:115`. T2 names `tools_test.go:1249-1250` but omits the four-key allowlist loop at `:1252-1258`, which must include `kind`.
Fix: Correct line anchors and name `:1252-1258` in T2.

[LOW][test-coverage] No named direct-Go oracle for non-nil-empty `ExcludeServers`
File: `.omp/artifacts/discovery-filters-kind-r2-spec-r2.md:37,118`
ID: CR-R2-4
Confidence: MEDIUM
Issue: Design pins `admit` rejection of non-nil-empty `ExcludeServers`, but AC1/R6 only name an oracle for `Kinds` (`TestAdmitRejectsNonNilEmptyKinds`).
Fix: Extend that oracle (or name a test) covering both lists.

### Closure Evidence
- CR-S1 CLOSED: schema files in T2 write set; AC1/T2 pin property shapes; `catalog_test.go` oracle. Failure-property absence verified (`schema.go:35-61`).
- CR-S2 CLOSED except LOW citation detail above: both exact-shape pins are in T2 and `kind:tool` alphabetical ordering is correct (`tools.go:1815`, `discovery_paging_test.go:116`).
- CR-S3 CLOSED: R5 exception, Design and AC5 align with `search.go:592` and `tools.go:766-782`.
- CR-S4 CLOSED for `Kinds`: decoder normalization vs `admit` rejection pinned (`:30,:37,:118`); LOW oracle gap for `ExcludeServers` above.
- CR-S5 NOT CLOSED: see CR-S5-R1 invalid JSON oracle payloads.
- CR-S6 CLOSED: `embedding.go:45` correctly classified non-indexed; other indexed construction is `tools.go:684`.
- CR-S7 CLOSED: decoder/admit order consistent with HEAD checks and compound oracles.

### Positive Observations
- Validation precedence is now total and consistent across decoder and `admit`.
- Authorization predicate placement is pinned with schema/eligibility checks and preserves backend visibility semantics.
- `kind` effective-default (`""`→`tool`) preserves existing direct-Go fixtures.

### Review Limits
Specification-only; no implementation exists to test. Cited working-tree files were inspected; git revision identity and test execution were not independently run.

### Recommendation
REQUEST CHANGES