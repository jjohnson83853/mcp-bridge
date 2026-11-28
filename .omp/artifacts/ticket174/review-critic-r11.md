### Verdict
REVISE

Spec ID: bounded-result-schema-compat-r11
Revision: r11
Findings by ID: C1, C2

**C1 — MAJOR · correctness/compatibility · HIGH confidence. Reopens CR8-01’s runtime invariant.**
Anchor: `spec-r11.md:59` (§4 config-fit helpers), `:117` (config exclusion); `internal/config/bounds.go:314-316,348-363`; `internal/service/bounded_delivery.go:240-242,353-356`.

The spec expressly permits configurations that pass validation but cannot deliver the relocated envelope: namespace wrapping adds 10 bytes while existing headroom reserves six. A ceiling at the old feasibility threshold therefore leaves the new runtime sizing base above the ceiling. Retrieval rejects pages; preview/terminal rendering can reach the hard-fail guard. Shipped-default headroom does not preserve paging for other supported configurations.

**Minimal amendment:** correct the config feasibility calculation for the relocated wire envelope and add an accepted-configuration boundary oracle under AC4/T2. Route the necessary `internal/config` write-envelope amendment through planner/owner authorization. Merely documenting this regression does not close its correctness consequence. Earlier reviews explicitly accepted documentation-only closure; this is a substantive technical disagreement, not newly changed behavior.

**C2 — MAJOR · observability/verification · HIGH confidence. New finding.**
Anchor: `spec-r11.md:97-103` (§7), `:74-81` (AC2/AC7/AC8).

AC2 verifies emission, AC7 JSON shape, and AC8 vocabulary plus local metric exposition. None verifies delivery through the claimed collection→Loki path. “Existing bridge pipeline, unchanged” identifies neither its concrete shipping route nor retention/ingestion-failure behavior. The evidence bundle’s historical `mcp_complete` record does not prove delivery of the new warn event. The loaded observability contract explicitly makes missing delivery verification blocking.

**Minimal amendment:** reference the existing shipping route and retention/failure policy; bind delivery and shipping-failure verification to AC7/T3, separating deterministic local sink checks from any authorized rollout delivery observation. Keep the existing stack and documented no-new-alert exception. Reason this escaped earlier reviews: unknown.

**Verified coverage and closures**
- R1→AC1, R2→AC4, R3→AC5, R4→AC2/7/8, R5→AC3, R6→AC6; all ACs have distinct named oracles and T1–T4 ownership.
- Independently verified CR9-01’s sixth sizing site, projection collision/mutation premises, DIRECT branch exception, and persisted-contract seam.
- Verified CR9-02’s explicit omission amendment and CR9-04’s honest memory-accounting wording. CR9-03’s provenance note remains stale, advisory only.
- Resolved the accessor UNKNOWN: `e.binding.Def.OutputSchema` (`internal/core/core.go:20-31`).

**Limits / handoff:** No mutations or checks executed; supplied SHA not independently recomputed. These defects prevent technical closure of affected T1–T3 acceptance; no gate records changed. Request coordinator escalation to configured non-OpenAI `spec_critic_escalated` for the substantive C1 disagreement. Existing user checkpoints remain binding.