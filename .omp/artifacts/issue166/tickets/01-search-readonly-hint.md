## Problem

`search_tools` returns only `tool_name`, `description` and `score`. There is no `readOnlyHint`, `annotations`, or `read_only` field:

```json
{"catalog_revision":"bde45871ec36b39366fc31e93eb4970e6489ac68420dac0bcc616996ba79ffee",
 "match_count":806,
 "mode":"hybrid",
 "results":[{"description":"Get information about a specific …","score":0.016,"tool_name":"github__issue_read"}]}
```

The annotation exists only behind `describe_tool`, one round trip per tool.

## Impact

A client that has to enforce a read-only surface cannot tell a read from a write from a search result. In practice that forces every client to hardcode a `server__tool` allowlist (ours is 136 entries) which drifts as upstream servers add tools. A missing entry silently blocks a legitimate read; a stale entry can admit a write.

## Proposal

1. Add `read_only: true | false | null` to each `search_tools` result, sourced from `annotations.readOnlyHint` (`null` when the upstream publishes no annotation, so clients can tell "not a read" apart from "unknown").
2. Accept `read_only=true` as a `search_tools` filter.
3. Expose a full catalog listing carrying the same field, so a client can build its policy once from a `catalog_revision` instead of hardcoding names.

## Acceptance anchors
- AC-1: Discovery keeps wire absent-vs-false: annotations {} stores no readOnlyHint/idempotentHint keys, explicit false stays false, absent annotations store none, and values survive storage reload.
- AC-2: Every search_tools result carries read_only true/false/null from effective annotations (null=absent-or-empty, never omitted, never collapsed to false).
- AC-3: Effective precedence pinned view > tool_metadata exact-tool > server defaults > upstream source, identical to describe_tool, patch hint values are boolean-only (null/non-boolean rejected at the config shape gate), so no patch-null effective case exists; null arises only when effective/source annotations lack the key.
- AC-4: search_tools read_only=true returns only true, =false only false, absent/null unfiltered, intersected with servers filter.
- AC-5: Filter applies before ranking/limiting: filtered results beyond the unfiltered top_k cut are returned and match_count counts the filtered set.
- AC-6: Full catalog listing pages concatenate to the complete principal-visible catalog, each entry carrying tool_name and the same tri-state read_only, with correct total_count/has_more.
- AC-7: Listing honors catalog_revision (malformed invalid_arguments, mismatched catalog_changed), servers validation (unknown invalid_filter), strict limit/offset, and silent post-filter totals under policy.
- AC-8: Over-ceiling listing pages spill to retrieve_result handles reconstructing the payload byte-for-byte.
- AC-9: Search, listing, and describe_tool read_only values are identical per tool across source/patch/pin fixtures and storage reload.
- AC-10: list_catalog emits bounded structured logs and joins bounded operation vocabularies on the existing Loki/Prometheus pipeline, with no new metric family.
- AC-11: Malformed read_only input (e.g. string) rejects invalid_arguments; existing search validation unchanged.
- AC-12: Advertised surface shows six builtins incl. list_catalog with exact schemas/annotations, search schema advertises boolean read_only, guidance and README updated.
