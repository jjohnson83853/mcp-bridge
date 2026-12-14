# oauth-session-diagnostics residual #62 — live Loki diagnostics verification

Parent spec (79KB, r6 approved, #58-#61 closed): `.scratch/oauth-session-diagnostics/spec.md`.
This residual spec transcribes only the already-approved external-acceptance slice for ticket #62. No new design decisions.

<!-- specdd:requirements:start -->
| R-D7 | Prove required-field preservation across actual deployed stdout capture, collector/normalizer and queried Loki for outer/inner rejection and successful controls. Collector/deployment changes remain outside repository scope; missing external evidence blocks end-to-end acceptance. |

| AC-D8 | Outer/scope/absent/mismatch/success controls traverse actual deployed stdout/capture/collector/normalizer/queried Loki preserving every applicable typed core and correlation/status/cause. Labels/retention/access/failure monitor/runbook verified. R-D7,R-D6,R-D9. | Authorized external-owner mapping revision, bounded synthetic traversal/privacy/equality and failure/recovery evidence. Mocks/local JSON insufficient. U-D2/U-D3/U-D4 and named owners unresolved; source deployment relationship already established. |
<!-- specdd:requirements:end -->

<!-- specdd:design:start -->
Shipping remains bridge stdout→existing runtime capture→collector/normalizer→queried Loki. Actual deployed mapping/capture/labels/retention/access/failure-monitor facts remain U-D2. Required typed fields and omission states must survive; any flatten/rename needs reviewed lossless mapping and executable equivalent query. Stdout is not delivery. Broken sink cannot guarantee self-report; crash/collection loss can lose records. Existing ingestion-health monitor/runbook must demonstrate a known failure/test event and recovery acknowledgment; missing visibility blocks external AC-D6/D8. No queue/retry/new stack.

Dashboards/alerts are a documented repository-scope exception: no infrastructure/panel/threshold edit here. T-D4 supplies bounded usable queries, not fictitious deployed panels; T-D5 identifies actual exploration/ingestion-health monitor/runbook and proves signal/recovery. Valid JSON/local failure→AC-D5/D6; real delivery/field equality/retention/failure visibility→AC-D8; unchanged scrape→AC-D9; two-reviewer operator interpretation→AC-D7. Unknown external visibility remains blocked, not N/A.
<!-- specdd:design:end -->

<!-- specdd:tasks:start -->
| T-D5 /T-D1–T-D4,03+04, identified owners+separate live authorization /05 | Actual capture/collector/Loki/header/runtime evidence only, pushed-vs-local baseline and safe synthetic plan. No infrastructure writes. This external phase is not a prerequisite for T-D6's local regression gate. | Origin/queried equality/privacy, bounded query/delay/map/retention/access and known failure/recovery signal. AC-D3/D5/D6/D7/D8 external portions unwaivable. Mocks insufficient. Stop field loss/unknown policy/unsafe capture/monitor gap; no repository workaround or missing-image-attestation pretext. |

Traceability unchanged: R-D1→AC-D1/D6/D9/D10; R-D2→D2/D4; R-D3→D3/D6/D7; R-D4→D1/D3/D5; R-D5→D2/D4/D7; R-D6→D3/D5/D6/D8/D9; R-D7→D8; R-D8→D4/D9; R-D9→D7/D8/D10. T-D0 supplies suite-wide prerequisites for AC-D1–D10; each AC has local/external ownership below. No external block narrows a requirement.
<!-- specdd:tasks:end -->

<!-- specdd:envelope:start -->
Single research task T1 executed by operator, read-only: locate deployed mcp-bridge, query Loki for oauth_diag_v1 records (last 7d, bounded), report field survival (diag_schema, failure_reason, failure_stage, route/path_class, metadata_target_registered, challenge_target, credential_state, correlation_state) and ingestion-health visibility. No infrastructure writes, no restarts, no forged traffic beyond at most one anonymous GET to the public metadata path (declared in receipt if done). Receipt: `.omp/artifacts/oauth145/receipt_T1.json`.
<!-- specdd:envelope:end -->
