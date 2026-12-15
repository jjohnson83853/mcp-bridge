## Code Review Summary

**Mode/Pass:** Specification, repair round (r3→r4 delta verification plus C4/TM2-9/TM2-10 closure check) — candidate `tool-metadata-closure-r4`, `.omp/artifacts/toolmeta2/spec-r4.md`, HEAD `5c685b2`.
**Files Reviewed:** 4 bound inputs (`spec-r4.md` full, `CHANGELOG.md:72-85`, `internal/service/tools.go:715-745,1084-1101,1158-1250`, `workflow-policy/development-workflow.md:29-45`); unchanged spec sections rely on prior CR3/CT3 coverage of the same bound inputs.
**Total Issues:** 1 (LOW)

### By Severity
- CRITICAL: 0
- HIGH: 0
- MEDIUM: 0
- LOW: 1

### Issues
[LOW] Ledger T2 `effects.paths` still names the fixed base file, not the W14 fresh-name pattern
File: `.omp/artifacts/toolmeta2/spec-r4.md:111`
ID: TM2-11 (new, residual from C4 repair)
Confidence: HIGH
Issue: The task projection authorizes T2 to write `".omp/artifacts/tool-metadata-closure-ac1-13-evidence.md"`, while R14, design, T2 write set, envelope (`:211`), and release table require `<base>-<sha256-prefix>-<UTC-compact-timestamp>.md` on every run. The design explicitly states the base is “a naming base, not a fixed path”. Normative clauses are correct, so the invariant stands, but the machine projection names a path the envelope does not authorize.
Fix: Change the T2 effect path to the naming pattern (or base-prefix glob, e.g. `.omp/artifacts/tool-metadata-closure-ac1-13-evidence-*.md`) so effects conform to R14/envelope.

### Closed prior findings
- **C4 — CLOSED (HIGH):** Independently verified. R14 (`:19`), design (`:55`), W09E (`:64`), T2 write set (`:189`), T2 recertification duty (`:191`), T3 routing (`:199`), envelope (`:211,213`), release rows (`:299,301`), critic #8 (`:320`) and closure table (`:335`) all require a fresh W14 digest/timestamp-named artifact per T2 run including recertification, prior artifacts byte-preserved, successor referencing prior paths + resolved inventory + new results. Text sweep found no surviving non-negated instruction to amend/append/overwrite an evidence artifact — remaining “amend” hits are negations, prohibited-list entries, T3 amendment, or rejected alternatives (`:22,64,70,118,196,200,201,213,299,301`). Matches W14 verbatim (`development-workflow.md:37`).
- **TM2-9 — CLOSED (LOW):** Design anchor (`:44`) cites `snapshot()` at `tools.go:739` (`ReadOnly: effectiveReadOnlyHint(assembly, &binding)`, confirmed at HEAD) consumed by `searchTools`, with `:1245` restricted to `list_catalog` inside `listCatalog` (`:1158`, confirmed). Evidence (`:264`), critic #1 (`:313`), and TM2-6 row (`:331`) match; no `search_tools`-at-`:1245` citation remains.
- **TM2-10 — CLOSED (LOW):** Design fix 4 (`:49`), W09E (`:68`), T1 oracle (`:151,160-162,163,171-172`), AC5 (`:228`), and critic row (`:330`) consistently state F9/F11 absence is file-scoped and P7/P8 presence is section-local; no conflicting “against the section slice” wording for F9/F11 survives. CHANGELOG lines 77–78 confirm the split-tail fixture F11 targets.
- Retained from CR3 without reopening: TM2-5/C3, TM2-6, TM2-7, TM2-8/C1, C1, C2; no r4 change touches these clauses.

### Verification Limits
Read-only inspection only; no tests, builds, coverage, or oracle commands executed. The supplied candidate SHA256 was not independently recomputed (no hashing/shell tool in this read-only profile). Parent `.scratch/tool-metadata/spec.md` and full README were not re-read in this repair pass; their prior-round coverage remains bound to the unchanged requirements, and no r4 edit touched them. Runtime evidence and artifact creation remain T2 work.

### Recommendation
APPROVE