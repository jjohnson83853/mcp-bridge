# [upstream-drop-degradation] 04 — Lifecycle integration test

Parent: #184 (split ticket 4 of 4, owner decision 2026-12-13)

## Acceptance anchors
- AC-4: A test covers: configured server present -> transient failure -> tools absent with degradation reported -> recovery re-admits, without bridge restart (blocked by 184-01, 184-02, 184-03).
- AC-5: Removal/absence/recovery transitions are visible in structured logs and the per-server refresh metrics with bounded fields only (no credentials or tool payloads).
