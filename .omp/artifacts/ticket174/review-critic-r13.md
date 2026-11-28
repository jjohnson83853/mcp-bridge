### Verdict
REVISE

Spec ID: bounded-result-schema-compat-r13
Revision: r13
Findings by ID: C4

**C4 — MAJOR · task-dependency contradiction · HIGH confidence**

**Anchors:** `.scratch/bounded-result-schema-compat/spec-r13.md:68,84-86`.

AC1 requires projection fixtures to emit substitution events and retrieval/page fixtures to omit `structuredContent`. T1 must pass the entire `TestBoundedFramesStructuredContentSchemaCompatible` oracle, but:
- T3 owns the emit sites, vocabulary extension and validators.
- T2 owns retrieval/page relocation.
- Both depend on T1.

**Consequence:** T1 cannot achieve its required GREEN before its downstream tasks. Implementing only T1 leaves mandatory event assertions failing; page frames also retain their old structured envelope until T2 (`internal/service/bounded_delivery.go:203-226`). Skipping assertions or executing downstream work under T1 would silently change the acceptance or ownership contract.

**Minimal amendment:** retain every assertion, but assign production event assertions exclusively to AC2/T3 and retrieval/page absence assertions to AC4/T2. Keep AC1/T1 focused on whole-result fidelity, wire absence and sizing. Update the corresponding validation ownership without weakening final acceptance.

This is a new finding, not C1–C3 reopening. The reason earlier reviews missed the dependency conflict is unknown.

**Verified closures**
- **C3:** AC7 now validates the application-owned schema, including `schema_version`, and excludes collector-owned fields. This matches `internal/observe/envelope.go:171-193`, `cmd/mcp-bridge/logging_contract_test.go:100-110`, and `docs/logging-contract.md:657-668`.
- **AC7-01:** the existing same-package oracle host and write paths are named; fallback helpers exist at `internal/observe/fallback_test.go:12-51`.
- **C1/C2:** specification-level closures retained: relocated config measurement and deterministic local delivery/failure verification. Confirmed seams at `internal/config/bounds.go:314-395` and `internal/observe/log.go:213-243`.

**Coverage / limits**
Reviewed R1–R6 → AC1–AC9 → T1–T4, including distinct named oracles, omission/projection negatives, six sizing sites, duplicate budgeting, persistence/accounting, DIRECT exceptions, bounded observability labels, justified collector/alert exceptions and rollback. No additional blocking design defect identified. Live source spot-checks support feasibility; they do not prove implementation.

**Handoff:** amend task/oracle ownership before treating T1’s acceptance as executable. No gate records or approvals changed; no execution permission granted. Read-only review: no tests, mutations or independent SHA recomputation performed.