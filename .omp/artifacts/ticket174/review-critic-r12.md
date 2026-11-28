### Verdict
REVISE

Spec ID: bounded-result-schema-compat-r12
Revision: r12
Findings by ID: C3

**C3 — MAJOR · acceptance-contract contradiction · HIGH confidence**
- **Anchor:** `.scratch/bounded-result-schema-compat/spec-r12.md:74` (AC7): emitted entries must round-trip through an observe schema containing a “UTC timestamp.”
- **Contradicting evidence:** `docs/logging-contract.md:657-668` explicitly assigns timestamps to the external collector and states that the bridge emits none. `internal/observe/envelope.go:174-182` constructs the application record without a timestamp; `cmd/mcp-bridge/logging_contract_test.go:100-110` expressly rejects `time` and `timestamp`.
- **Consequence:** T3 cannot satisfy AC7 and the existing logging contract simultaneously. Adding a timestamp violates the preserved vocabulary; injecting collector enrichment into the fixture would not verify the claimed repository-owned emission.
- **Minimal amendment:** revise AC7 to validate the application-owned schema, including `schema_version`, and assert absence of collector-owned timestamp/environment/version fields. Explicitly retain their collector-owned status under AD11. Preserve the one-line stderr delivery and opposite-lane write-failure assertions.
- **History:** new finding, not C2 reopening. The newly explicit local/collector boundary exposes this adjacent contradiction; why earlier reviews missed the timestamp clause is unknown.

**Verified closures**
- **C1:** AD10, §4, AC9 and T2 now require correcting the relocated-envelope measurement—not merely documenting its deficit. Live `internal/config/bounds.go:348-363` confirms the old measuring shape; `validate_edge_test.go:278-336` provides the deterministic boundary-test seam. Closure verified at specification level only.
- **C2:** AD11/AC7 now cover repository-owned lane delivery and failure visibility, with collector delivery expressly excluded and justified. Routing/fallback verified at `internal/observe/log.go:213-243`.
- Verified the untyped-nil wire-absence requirement, rune-safe name truncation, and concrete `CounterVec` amendments.

**Coverage / limits**
R1→AC1; R2→AC4/9; R3→AC5; R4→AC2/7/8; R5→AC3; R6→AC6, assigned to T1–T4 with distinct named oracles. Independently checked duplicate sizing, projection mutation/collision branches, persistence/accounting, DIRECT exceptions and metric exposition. No additional blocking defect identified there.

**Handoff:** Planner amendment required before T3 acceptance is executable. No approvals or gate records changed; no execution permission granted. Read-only review; no tests or hash recomputation performed. Supplied SHA remains unverified.