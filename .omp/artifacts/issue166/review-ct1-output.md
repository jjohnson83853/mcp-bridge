### Verdict
REVISE

Spec ID: search-readonly-hint-r21
Revision: r1
Findings by ID: C1

**C1 — MAJOR: Observability verification is incomplete. Confidence: high.**
Candidate `.omp/artifacts/search-readonly-hint-r20-spec-r1.md:103,132` requires log/vocabulary checks but supplies no AC/T-bound verification of metric scraping or log delivery, nor an explicit reason-and-consequence exception covering those omissions. “Unchanged scrape path” is not verification. The referenced `docs/logging-contract.md:704-713` explicitly limits local proof to emitted lines/stream selection, not collector delivery. Consequently, local vocabulary tests could pass while the new operation remains operationally invisible.

**Minimal amendment:** Tie a local Prometheus exposition/compatibility assertion to AC10/T4; explicitly document the deployment-owned delivery verification exception, its reason and consequence, or name existing delivery evidence. Also remove §7’s stale “vocabulary-test updates in T5”: T5 now permits README and receipt only (`:75`). No new telemetry infrastructure is required.

**Independently verified closures**
- **CR4-F1-a:** `serve_test.go:618-619` pins five advertised tools; T4 now owns its correction in prose, effects, envelope and AC12 (`candidate:46,74,84,105`).
- **CR4-F1-b:** `serve_oauth_test.go:449-450,500-501` pins derived `exposed_tools` counts; the same four locations now assign their correction to T4.
- **CR4-F1-c:** T5 effects are README + receipt only; T4 no longer owns `discovery_paging_test.go`; `tools_test.go` has explicitly distinct T3/T4 assertions (`candidate:73-75,105`).

**Coverage and limits**
Independently searched test count, name-map, search-shape and description pins; found no additional unowned breaking pin. Checked the subset-only pagination negative (`prompts_pagesize_serve_test.go:101-151`), preserved description split (`name_grammar_test.go:147-164`), generic descriptor plumbing (`projection.go:228-247`) and bounded operation pin (`log_test.go:564-573`). No dependency additions are proposed.

Reviewed every changed section in the bound repair packet; reopened unchanged §7 because T5’s narrowed effects intersect its verification assignment. C1 was not identified by CR5; the reason for that earlier miss is unknown.

Read-only static review: no tests, hashes or runtime delivery checks executed. Effect-set repair closures stand; overall technical acceptance remains unresolved pending C1. This verdict grants no execution permission.