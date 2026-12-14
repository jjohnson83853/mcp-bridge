# 03 — search_tools filters and result kind
Type: task. Parent: #135. Blocked by: None.
Support read-only inspection, server exclusions and catalog-kind selection in one discovery request, preserving existing clients.
## Acceptance anchors
- AC-1: `search_tools` accepts `read_only_only` (bool), `exclude_servers` (bounded list), and `kind` (one or more of `tool`, `prompt`, `resource`) using the existing pointer-style wire decoding and bounds checks.
- AC-2: `read_only_only` includes only entries whose effective annotation `readOnlyHint` is true; entries with missing or unknown metadata are excluded.
- AC-3: `exclude_servers` composes with the existing `servers` allowlist; a contradictory request (same server in both) is rejected deterministically with a clear error.
- AC-4: Every result entry carries `kind`; all existing fields keep their current shape and meaning, so current clients are unaffected.
- AC-5: Filtering is applied before top-k truncation, so a filtered request still returns a full page when eligible entries exist.
- AC-6: Tests cover destructive-tool exclusion, excluded-server absence, kind filtering, and contradictory input.
