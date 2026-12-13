### Verdict
PASS

Spec ID: oauth-scopes-spec-r11a
Revision: r11
Findings by ID: C1 (retains r11-F3)

Reviewed `.omp/artifacts/oauth-scopes-spec-r3fix4-spec-r11.md` with `oauth-scopes/review-scope-r11.json`. The recorded prerequisite observation, `oauth-scopes/review-cr10-r11.md`, recommends APPROVE for these inputs.

**Verified closures**
- **r11-F1:** T4/T8 now distinguish silent discovery filtering from explicit `describe_tool` denial. Exactly-one and zero-emission oracles agree with AC10/AC16 and Observability.
- **r11-F2:** The corrected citation clause preserves the guard invariant without repeating the obsolete range. Independently confirmed nil-interface and typed-nil guards at `internal/service/tools.go:393–402`.
- **CR-1 through CR-8:** Retained design preserves session-record-first resolution, gated tokenless admission, pinned-enumeration omission, formatter/emission separation, Enabled-scoped duplicate validation, canonical authorization digest, bind-relative deadlines, and specified search/prompt behavior.

**C1 — MINOR; existing r11-F3 remains open**
- **Anchors:** candidate Status/Envelope; `.omp/plans/execution-state.json` envelope.
- **Consequence:** T4/T6/T7 cannot dispatch with their complete effects while five paths remain omitted.
- **Amendment:** Before implementation dispatch, add the disclosed projection, grammar-test, logging-contract, and reload production/test paths through the authorized state mechanism; rebind the packet.
- **Confidence:** High. This is a disclosed execution prerequisite, not a normative specification defect.

**Coverage and independent checks**
Inspected R→AC→T mapping, dependency ordering, renewal/static-binding transitions, restart-only policy semantics, retained-handle exception, negative/integration oracles, observability and rollback. Checked cited middleware, inbound, tool, list, prompt, serve and metrics seams.

Expanded into `internal/service/reload.go:479–548,751–815` to challenge lifetime credential-binding monotonicity: competing builds are checked against their expected predecessor under `commitMu` before acceptance, addressing the stale-build publication counterexample. No new third-party dependency is proposed.

**Limits**
This verifies specification/design-oracle closure, not implementation correctness. No mutations, tests or runtime probes were performed; hashes are recorded bindings, not independently recomputed. External collection/retention and alerting remain explicitly documented exceptions. Technical PASS grants no execution permission; C1 and owner checkpoints still govern downstream work.