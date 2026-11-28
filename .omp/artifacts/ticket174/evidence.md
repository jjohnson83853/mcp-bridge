# Ticket 174 — evidence bundle (read-only)

Collected 2026-11-28. Sources: live bridge/upstream MCP calls, Loki
(`source_subsystem="mcp-bridge"`, `mcp-second-brain`), repo + go-sdk v1.8.0 source,
`modelcontextprotocol/python-sdk`.

## Issue #174 (verbatim body)

Title: "Invalid upstream structuredContent fails the whole call instead of falling
back to content[] text".

Summary: "When an upstream server returns `structuredContent` that fails the tool's
declared output schema, the bridge fails the entire call and discards the `content[]`
text that was present and well-formed. A readable result becomes an unusable error."

Reproduction (ticket author, catalog_revision
`3532fae078f992783b8c55c0a00a31d5467a0d548c9d2c7458cc760176ba9cb0`):
`call_tool` -> upstream `second_brain__wiki_read_note`,
`{"relative_path": "_agent/hermes-mcp-bridge-cost-omp.md", "max_chars": 6000}` observed:

```
MCP call failed: RuntimeError: Invalid structured content returned by tool
second-brain__wiki_read_note: 'relative_path' is a required property
Failed validating 'required' in schema:
  {... 'required': ['content', 'relative_path']}
```

Observed contract violation (ticket): "The upstream returned valid readable content
(the note text) but omitted `relative_path` from `structuredContent`. The bridge
treats schema mismatch as a hard error instead of a warning."

Expected (ticket ACs):
1. Prefer the text. When `content[]` carries text, deliver it and attach a
   degradation warning (`degraded_reasons` exists on the envelope) rather than raising.
2. Log the validation failure with tool name and missing properties.
3. Reserve hard failure for the case where neither `content[]` text nor valid
   `structuredContent` is present.

## Finding 1 — #174 does not reproduce; the bridge never failed

Live call `second_brain__wiki_read_note`
`{"relative_path":"_agent/hermes-mcp-bridge-cost-omp.md","max_chars":6000}` on the
current bridge/catalog `3532fae0…` returned a **`result`, `isError:false`**:

- `content[0].text` = `{"relative_path":"…","title":"OMP handoff…","content":"# OMP handoff…","total_chars":4468,"truncated":false,"word_count":674,"tags":[…],"revision":"3cb6e1b7f85c"}`
- `structuredContent` = same 8-key object, **`relative_path` present**.
- Advertised `output_schema.required` = `[relative_path,title,content,total_chars,truncated,word_count,tags,revision]`; all required present -> validates.

Bridge record (Loki): `event:"mcp_complete", operation:"call_tool", outcome:"success",
error_kind:"none", final_content_count:1, final_text_presence:"present",
final_structured_presence:"present"` @2026-11-28T16:18:41Z. Zero
`upstream_protocol_error` lines across 26–28 Nov (26k+ lines). Upstream
`mcp-second-brain`: `tool call tool=wiki_read_note duration_ms=19.91 error_kind=none`;
no `error_kind != none` for `wiki_read_note` in 7 days.

## Finding 2 — the bridge lets successful results through untouched

`internal/service/direct_execution.go:78-83` forwards upstream `Content` and
`StructuredContent` unchanged; `internal/upstream/runtime.go:225-229` emits
`upstream_protocol_error` only when the SDK `CallTool` returns an error. The bridge
performs **no** output-schema validation of upstream `structuredContent`;
`internal/catalog/validate.go` validates **input** schemas only. Observed text is a
**`result`**, so no bridge-side error path is involved.

## Finding 3 — definitive producer of the error string (client-side)

`modelcontextprotocol/python-sdk`, `src/mcp/client/session.py`
`ClientSession.validate_tool_result`: `jsonschema.best_match()` over
`result.structured_content` against the **client's cached** `tool.output_schema`,
then `raise RuntimeError(f"Invalid structured content returned by tool {name}: {error}")`.
That is the ticket's `RuntimeError:` prefix. The string is absent from the bridge
repo and the go-sdk v1.8.0 module cache; it is not produced by the upstream server
either (upstream succeeded).

`[INFERENCE]` At ticket time the client validated against a **stale cached**
`outputSchema` (ticket quoted `required:["content","relative_path"]`; today's schema
requires 8 fields). Bridge hashes output schemas into `catalog_revision`, and
`3532fae0…` is unchanged, so the failing client used a schema cached from an earlier
session `tools/list`. The live listing now matches the payload. Alternatively the
upstream payload really omitted `relative_path` then — an upstream payload bug, now
fixed. No wire-level JSON-RPC frames are logged, so the upstream frame is evidenced
by bridge/upstream outcome fields, not a packet capture.

## Consequence for the ticket

- The bridge did **not** raise, did **not** discard `content[]`, and delivered both
  `content[]` text and `structuredContent`. Ticket AC 1 (prefer text + degradation
  warning) is already satisfied by the bridge's pass-through; AC 2 (log validation
  failure) has no bridge-side validation to log; AC 3's failure case never occurred.
- The rejection originated in the **calling Python MCP client's** SEP-2106
  structured-content validation, against a stale cached schema. The bridge cannot
  change a client's cache.
- If the bridge wants to prevent such client-side rejections, the only lever is to
  stop advertising upstream `outputSchema` and/or stop forwarding upstream
  `structuredContent` for proxied tools — which trades away SEP-2106 structured
  output for passthrough clients.
