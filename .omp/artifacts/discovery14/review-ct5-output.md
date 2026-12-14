### Verdict
REVISE

Spec ID: discovery-enrichment-01
Revision: r5
Candidate: discovery-enrichment-r5
Findings by ID: C1, C2

**C1 — MAJOR: Valid YAML-to-Command propagation lacks a discriminating oracle.**
- **Anchor:** `.omp/artifacts/discovery-enrichment-r5-spec-r5.md:104` (AC3), `:50` (T2); `internal/config/command.go:86-139`.
- AC3(a1) checks absent/invalid values and optional-reader error cases. AC3(a2) starts from a manually populated `SearchSettings`, bypassing `Config.Command()`.
- **Counterexample:** implement the optional reader but omit its invocation in `Command()`. Every specified AC3 assertion can pass while a valid configured budget silently becomes zero, making production render at 4096 instead.
- **Minimal amendment:** extend `TestIndexedTextMaxCharsConfig` with valid YAML containing `search.indexed_text_max_chars: 1024`; call `Parse` then `Command`, require both succeed and assert `settings.Search.IndexedTextMaxChars == 1024`. T2 owns RED/GREEN using this same assertion.
- **Confidence:** HIGH. New instance of CR-R3-01’s budget-link coverage class, not reopening its ReloadDeps finding. Reason for the earlier miss is unknown.

**C2 — MINOR: T3 rollback target is ambiguous.**
- **Anchor:** candidate `:204`; retained upstream finding **CR-R5-01**.
- Reverting only T3 leaves T2’s v2 identity; “next refresh recomputes v1 hashes” applies only to rollback to the pre-change binary. This can mislead recovery validation.
- **Amendment:** distinguish T3-only rollback, retaining v2, from complete pre-change binary rollback, restoring v1.
- **Confidence:** HIGH.

**Verified closures**
- **CR-R4-01:** constructor/oracle now use `config.Command`; corroborated by `cmd/mcp-bridge/wiring.go:61-68` and `internal/config/command.go:39-51`.
- **CR-R4-02:** optional scalar helper and absent/wrong-type behavior are specified without the former contingency. C1 concerns the separately missing successful integration assertion.
- **CR-R4-03:** T1 retains v1; T2 couples the bump with rendered provider input. Digest/hash invalidation is supported by `wiring.go:307-350`, `internal/storage/reconcile.go:146-151`, and `internal/service/embedding.go:32-82`.

**Coverage and limits**
Reviewed all six changed regions identified by `review-scope-r5.json`, the candidate-bound `review-cr5-packet.json`, ticket correspondence, and W09E counterexamples. AC1–AC11 remain mapped to R/T owners; sections and ticket-01 scope are retained. Section 7’s proportionate observability exceptions were independently inspected. No new third-party packages are proposed.

No commands, tests, mutations, or runtime verification performed. C1 requires planner amendment and affected T2/AC3 re-review; this verdict grants no execution permission.