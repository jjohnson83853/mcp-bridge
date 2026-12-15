### Verdict
REVISE
Spec ID: tool-metadata-closure
Revision: r3
Findings by ID: C4

Assessment below concerns **specification adequacy**, not executed acceptance. Candidate: `.omp/artifacts/toolmeta2/spec-r3.md`, supplied SHA256 `df275c95…2261774`.

| AC | Gate | Basis in candidate |
|---|---|---|
| AC1 | PASS | Six classifications and zero-operation wire oracle |
| AC2 | FAIL | Restart-gap recertification conflicts with evidence preservation—C4 |
| AC3 | PASS | Normalization, presence and precedence assertions |
| AC4 | FAIL | Narrowed HTTP-wire gap correctly identified; C4 affects recertification |
| AC5 | PASS | Source/effective provenance and removal |
| AC6 | PASS | Metadata-only publication/lifecycle checks |
| AC7 | FAIL | Conditional restart recertification affected by C4 |
| AC8 | PASS | Atomic rejection and redacted reporting |
| AC9 | PASS | Site-specific documentation oracle and safety fixtures |
| AC10 | PASS | Strict compatibility and protected contracts |
| AC11 | FAIL | Conditional wire recertification affected by C4 |
| AC12 | FAIL | Fresh battery specified, but resulting evidence lifecycle contradicts W14 |
| AC13 | PASS | Policy boundary and exact Gemini limitation |

**C4 — MAJOR; high confidence: recertification overwrites immutable evidence.**  
Candidate :191 and :199 require T2 to “amend[] the evidence artifact” after T3; :211 explicitly authorizes that amendment. This contradicts its own :55 “never overwrite” and `workflow-policy/development-workflow.md:37` (W14: never append to or overwrite existing artifacts).

Concrete consequence: when T2 records a coverage gap and T3 succeeds, the prescribed recertification either alters the retained failed-run evidence or cannot complete as written. This is a **new consequence of r3’s recertification repair**, not reopening C1’s fail-first contradiction.

**Minimal amendment:** every T2 run, including recertification, writes a fresh digest/timestamp-named artifact. Preserve previous artifacts unchanged; the successor references their paths and records the resolved inventory and new results. Align :55, :191, :199, :211 and release wording. Apply W14 naming from the first run, not only when the base path exists.

**Closures independently verified**
- TM2-5/C3: F11, section-local P7/P8 and separate P5a/P5b close the missing-site oracle defect.
- TM2-6: describe/search scope matches `tools.go:739,1091` and `tool_metadata.go:164–186`.
- TM2-7: cited assertions match `serve_hybrid_progressive_reveal_test.go:218–254` and `read_only_discovery_test.go:266–351`; HTTP-search remainder is appropriately narrowed.
- TM2-8/C1: inventory-only RED, unchanged-code GREEN and behavioral-failure BLOCKED are coherent.
- C2: baseline capture and task-owned-hunk reversal replace unconditional whole-file rollback.

**Coverage/limits:** reviewed ledger, write boundaries, recovery and W09E risks. Section 7’s no-runtime-change exception is proportionate and tied to AC8/12/13. No dependency additions. TM2-9/TM2-10 remain advisory documentation inaccuracies. No edits, builds or tests performed. Technical acceptance remains outstanding; no execution permission granted.