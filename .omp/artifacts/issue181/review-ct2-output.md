### Verdict
REVISE

Spec ID: oauth-groups-claim-repair1
Revision: r2
Findings by ID: C1

References below use **spec** = `.omp/artifacts/oauth-groups-claim-repair1-spec-r2.md`.

**C1 — MAJOR: conflicting array acceptance contracts. Confidence: HIGH.**
- **Anchors:** spec:5,27,89; missing oracle at spec:46.
- R1 and AC1 require groups “exactly equal” to the input string array. AD3 instead drops empty-string elements. For `["", "ops"]`, these require incompatible results; for `[""]`, AD3 requires nil rather than the input array.
- **Consequence:** an implementation cannot satisfy both contracts. The prescribed fixtures omit these cases despite spec:143 claiming empty-element dropping has a named test.
- **Minimal amendment:** planner must reconcile R1/AC1 with AD3 and the ticket’s no-empty-grant invariant, then add explicit mixed-empty and all-empty array rows with exact/nil oracles. Preserve approved acceptance semantics; obtain renewed affected owner confirmation if reconciliation changes them. This is a newly identified contradiction, not CR1-F1 reopening; the reason earlier review missed it is unknown.

**Repair dispositions independently verified**
- **CR1-F1 closed:** R3/AD5/AC3 agree on `scope`/`scp` collisions and custom-only lookup (spec:7,29,46,91).
- **CR1-F2 closed:** malformed scalar/mixed-array middleware rows require handler admission plus nil groups, with partial membership denied (spec:46,93).
- **CR1-F3 closed:** AC8 projection uses inspection and an explicit README rubric (spec:66,96).
- **CR1-F4 substantially repaired, not fully closed:** primary production anchors match source. Residual `testConfig` citation remains imprecise (spec:25,111 versus `internal/auth/middleware_test.go:19-24`), as CR2 already records; nonblocking.
- **CR1-F5 closed:** `slices` import explicitly permitted for claims (spec:22,42).
- **CR1-F6 closed:** distinct AC-prefixed rows prescribed (spec:46).

**Coverage and limits**
Reviewed changed sections, W09E packet, ticket/refiner, CR2 observation and ledger; independently inspected parser, validated-token claims creation, session path and principal conversion. Scope parsing remains explicitly frozen; new imports are standard-library only.

Observability exception is proportionate: reason/consequence and AC5/AC7 ties are documented (spec:119-125). AC8 adequately requires fail-closed documentation, access-token verification before reliance, and alternative transport for ID-token-only emission; it does not claim live verification.

No commands, mutations or runtime verification performed. Binding metadata identifies r2 as `32c4475a…`; the assignment’s `75d648e3…` names prior r1. Hashes were not independently recomputed.

C1 prevents technical approval of T1’s current contract. Any amendment requires fresh candidate-bound reviews; this verdict grants no execution permission.