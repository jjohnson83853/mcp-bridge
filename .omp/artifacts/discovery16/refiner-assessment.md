READY for planner; no implementation/approval claim.
Source: github.com/jjohnson83853/mcp-bridge/issues/16, updated 2026-11-26T14:30:25Z; six checkboxes in order = AC-1…6. HEAD main b30c3222c43796d95a7d4bbe88e4eab33f787b64.

## Staged ticket markdown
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

## Bidirectional equivalence
Original checkbox 1↔AC-1; 2↔AC-2; 3↔AC-3; 4↔AC-4; 5↔AC-5; 6↔AC-6: text unchanged, including errors, bounds, compatibility and paging. Original outcome↔opening sentence; dependencies unchanged. No mandatory outcomes removed or added.

## HEAD evidence / sizing
Committed source read via git://show/HEAD, not assumed from dirty worktree:
- internal/search/search.go:203-247: DecodeRequest uses *string/*int/*[]string/*bool; rejects unknown fields, explicit invalid top_k and >32 servers. Decoder lives in search, not service.
- internal/service/tools.go:667-691 → tool_metadata.go:156-202: snapshot uses effectiveReadOnlyHint; pin view or exact-tool > defaults > source; absent/null/invalid hint yields nil.
- search.go:616-695,731-752: existing servers/read_only eligibility precedes scoring/top-k. AC-2/5 partially supported, but new parameters absent.
- tools.go:1815-1825: result has tool_name/description/score/read_only, no kind. AC-1/3/4 remain new work.
One cohesive schema→decode→eligibility→render/test change; no irreversible data change required by ticket. #14 landed at HEAD. #19 explicitly depends on #16 and owns prompt ingestion; resource ingestion is not specified here.

## Planner decisions / risks
Specify new-list bounds and kind wire shape/defaults; read_only_only false/null and interaction with existing read_only. AC-5 needs explicit reconciliation with authorization post-truncation (tools.go:756 onward); do not silently change security or weaken full-page wording. No AC demonstrated infeasible.

Acceptance digest inputs: ordered UTF-8 AC-1…6 text above, excluding bullet/ID prefixes; bind source URL/revision separately. Digest not computed. No writes/tests. Graphify skipped: dirty tree; MCP searcher/LSP unavailable. Find timed out; used bounded grep/read.