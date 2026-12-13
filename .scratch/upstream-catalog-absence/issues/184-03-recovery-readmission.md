# [upstream-drop-degradation] 03 — Restart-free recovery re-admission

Parent: #184 (split ticket 3 of 4, owner decision 2026-12-13)
Blocked by: 184-01, 184-02

## Acceptance anchors
- AC-3: After the upstream recovers, its tools return without a bridge restart via the existing refresh loop, or via same-config reload when no reusable client exists.
- AC-6: Last-known-good retention is preserved: an admitted server that transiently fails stays published stale/unavailable with pins intact and execution fail-closed (existing LKG pin test passes unmodified); absence signaling applies to never-admitted and empty-list branches.
