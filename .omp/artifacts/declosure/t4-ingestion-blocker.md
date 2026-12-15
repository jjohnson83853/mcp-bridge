# T4 runtime ingestion evidence — BLOCKED (environment, not code)
- Engineer T4: all permanent tests PASS; go test ./... exit 0 (coordinator rerun: all packages ok; one transient FAIL then all ok on rerun).
- Emission proved: transition_store_degraded (warn/stderr, AC11) + schema_normalization_fallback (debug/stdout, AC21) via log tests.
- Ingestion probes: engineer env — no loki/grafana/collector env vars; curl 127.0.0.1:3100 + 192.168.50.72:3100 connect-failed; Grafana datasource proxy HTTP 401.
- Telemetry-scout (Grafana MCP, read-only): list_datasources + both LogQL queries + label queries all 401 getDataSourceByUidUnauthorized (datasource P8E80F9AEF21F6940). Indeterminate, not absent.
- Per DC-55/DC-56: not-queryable FAILS AC11/AC21 runtime evidence. T4 record-completion therefore NOT recorded for AC11/AC21 runtime kinds (no fabrication). AC2 runtime (SIGHUP test), AC4 inspection, AC9/AC14/AC19 test evidence complete in receipt_T4.json.
- Resolution path: authenticated Loki query + collected-process trigger (post-deploy operator, or item-2 observability lane GH63-71 credentials).
