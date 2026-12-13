# [upstream-drop-degradation] 02 — Whole-server removal observability across catalog_revision

Parent: #184 (split ticket 2 of 4, owner decision 2026-12-13)
Blocked by: 184-01

## Acceptance anchors
- AC-2: catalog_revision changing in a way that drops a whole server is observable without diffing tool lists by hand: the search_tools response carries per-server presence (tools count, status, availability, reason) diffable across revisions, and publication logs the removal.
