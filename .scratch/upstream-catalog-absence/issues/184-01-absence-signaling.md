# [upstream-drop-degradation] 01 — Absence signaling for configured-but-unadmitted upstreams

Parent: #184 (split ticket 1 of 4, owner decision 2026-12-13)

## Acceptance anchors
- AC-1: A configured upstream that is not in the catalog (tools==0 after attempted admission) produces a non-empty machine-readable degradation signal naming it (degraded_reasons entry upstream_unavailable:<serverID>), and a lookup miss for that server is distinguished from an unconfigured-server typo (lookup_miss upstream_unavailable vs unknown_server).
