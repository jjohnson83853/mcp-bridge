Verdict: READY — refinement only; planner retains formal AC/design ownership.
Snapshot: .omp/artifacts/issue166/issue.json sha256 d293b95da4d7f1b4616c340a36efa653ecfe5449c308876bc7f2428b06c62a8f (1521 bytes), OPEN, labels=[].
A1 read_only true|false|null per search_tools result from annotations.readOnlyHint (null=unknown, never collapsed to false).
A2 read_only=true filter returns only true.
A3 full catalog listing carrying same field/semantics, policy from catalog_revision.
Bidirectional equivalence per refiner output (RefineIssue166, 2026-12-14): Problem/Impact/Proposal1-3 all mapped, reverse coverage complete, nothing deferred.
Sizing evidence: internal/search/search.go:289-319,606-620; internal/catalog/schema.go:34-59; internal/service/tools.go:890-947.
Risks for planner: missing-vs-false preservation, filter before limiting, complete listing under access/revision constraints.

Planner r1: .omp/artifacts/issue166/spec-r1.md sha256 1d925eea5f6d915196ec3009f34b85bcf1b2bf062329d82a2cc7e8468074ab3f (after 2 mechanical persistence fixes: stray duplicate evidence marker removed; go-sdk module citations reworded module-relative — no semantic change). Staged ticket with AC anchors sha256 e0c7f5bfc33138b59516669c1b3bbc2c06167ee543e6c8575a74438b8408dff9. spec-lint --strict exit 0 (1 advisory symbol-drift tools.go:661->942).
