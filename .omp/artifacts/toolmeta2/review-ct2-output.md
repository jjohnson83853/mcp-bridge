### Verdict
REVISE
Spec ID: tool-metadata-closure
Revision: r2
Findings by ID: C1, C2, C3

Anchors below refer to `.omp/artifacts/toolmeta2/spec-r2.md` unless another path is named. PASS/FAIL assesses **specification adequacy**, not executed acceptance; no builds/tests/mutations performed.

| Gate | Assessment | Anchor / reason |
|---|---|---|
| AC1 | PASS | :215; six classifications independently checked in `internal/service/tools.go:335–435` |
| AC2 | FAIL | :216; restart gap depends on unexecutable T3 |
| AC3 | PASS | :217; fidelity/precedence assertions required |
| AC4 | FAIL | :218; T3 defect; existing wire-describe coverage also omitted |
| AC5 | PASS | :219; source/layer/removal requirements retained |
| AC6 | PASS | :220; publication/refresh requirements retained |
| AC7 | FAIL | :221; restart certification lacks a coherent gap-repair route |
| AC8 | PASS | :222; atomic rejection/redacted reporting retained |
| AC9 | FAIL | T1 oracle incomplete—C3 |
| AC10 | PASS | :224; strict compatibility preserved |
| AC11 | FAIL | :225; restart evidence depends on C1 resolution |
| AC12 | FAIL | :226; race/fresh SOURCE-LINE≥90% retained, but T3 cannot complete |
| AC13 | PASS | :227; policy boundary and explicit Gemini limitation retained |
| R12 | PASS | Substitution table preserves bounded reconciliation |
| R13 | FAIL | Per-site closure oracle incomplete—C3 |
| R14 | FAIL | Consolidated certification depends on C1 resolution |
| R15 | PASS | Conditional tests/no production rewrite/#167 exclusion preserved |

**C1 — MAJOR, high confidence; TM2-8 confirmed.**  
At :189–192, coverage absence triggers T3, yet “the new/strengthened test must fail on current shipped behavior”; that same failure must BLOCK because production edits are forbidden. Correct-but-untested behavior cannot satisfy both clauses. The parenthetical mapping-RED exception does not resolve the contradictory mandatory sentence. **Amend:** define coverage-gap RED solely as T2’s failed assertion inventory; require the added test GREEN on unchanged shipped code. A behavioral failure remains BLOCKED. Explicitly return successful T3 work to T2 recertification.

**C2 — MAJOR, high confidence; new rollback defect.**  
T1/:170 and Release prescribe `git checkout -- README.md CHANGELOG.md`. With pre-existing user edits, this discards unrelated work. **Amend:** preserve initial ownership/baselines and reverse only task-owned hunks; never restore whole files without evidence that all changes are task-owned. Earlier miss reason unknown.

**C3 — MAJOR, high confidence; TM2-1 remains partially open, TM2-5 confirmed.**  
:159–168 checks absence of “Entries must name tools” but never positively checks the replacement eligibility rule. Deleting the CHANGELOG exceptions rule passes; file-wide P5 can also satisfy both README sites from one paragraph. **Amend:** add section-local positive assertions for the replacement target rule and separate exceptions-introduction/later-paragraph checks.

**Verified closures/limits:** TM2-2 and TM2-4 closed in the proposed design. TM2-3 is partial: citations improve, but `cmd/mcp-bridge/serve_hybrid_progressive_reveal_test.go:185–254` already asserts unexposed-session describe behavior; narrow the presumed gap accordingly. Observability’s no-runtime-change exception is proportionate and tied to AC8/12/13. No dependency additions. Runtime certification remains outstanding; this verdict grants no execution permission.