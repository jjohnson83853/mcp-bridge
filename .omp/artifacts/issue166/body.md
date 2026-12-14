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
