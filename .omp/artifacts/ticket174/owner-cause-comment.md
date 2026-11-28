## Cause determination: bridge defect, in the bounded-result path — repro attached

The caller-SDK attribution is correct but incomplete. The error string is raised by the caller (`mcp` 2.3.0 Python SDK, `mcp/client/session.py:1154`, `validate_tool_result`), and it is true that the bridge's *direct* execution path forwards `Content`+`StructuredContent` untouched and validates input schemas only. The payload OMP captured is also correct — with a small read, the upstream returns all 8 keys including `relative_path`.

**But the failure is size-dependent, and it reproduces on the same tool, note, session and catalog revision.** `second_brain__wiki_read_note` on `_agent/hermes-mcp-bridge-cost-omp.md`:

| `max_chars` | result |
|---|---|
| 100 | **ok** — 8-key object, `relative_path` present, `revision 3cb6e1b7f85c` |
| 1500 | **ok** — same object, `truncated:true` |
| 4000 | **fails** — `'relative_path' is a required property` |
| 6000 | **fails** — identical error |

Passes and failures are deterministic and reproducible back-to-back in one session.

### Why

Once the result passes the delivery ceiling, the bridge **substitutes its own envelope for the upstream `structuredContent`** — the same envelope visible on other paged calls: `{handle, is_error, paging_required, total_bytes, projection}`. That value carries no `relative_path`, so the client validates the bridge's envelope against the upstream tool's advertised `outputSchema` and rejects it. The client is entitled to do that: the bridge still advertises the upstream schema on `tools/list` while returning a shape that does not satisfy it.

So: not a stale cache (catalog revision unchanged, and the small-read pass proves the payload is right), and not an upstream bug. It is a contract break introduced by bounded results: `outputSchema` describes the upstream object; after paging, `structuredContent` describes the bridge envelope.

### Resolution

**Option 2** (bounded discovery, then replan AC1-3) — the wire frame needed is the paged/preview frame, not the direct one. **Option 3 is wrong**: it closes as not-a-bridge-defect on a repro that never entered the substitution path. Option 1's reattribution is half right: AC1 (fallback/warning) is legitimately caller-side, AC3 (failure boundary) belongs to the bridge.

In-repo fix, cheapest first:
1. Keep `structuredContent` upstream-shaped when paging — put `handle`/`total_bytes`/`paging_required` in `content[]` text or a namespaced sibling field, not in `structuredContent`.
2. Or stop advertising upstream `outputSchema` for proxied tools (OMP's noted lever; costs SEP-2106 structured output).
3. Or emit `structuredContent: null` when substituting, so clients skip validation instead of failing.

Open refinement: `portainer__docker_proxy /containers/json` also returns the paging envelope (110,659 B, `applied:false`) and does **not** raise — its advertised schema (`{result: string}`, `x-fastmcp-wrap-result`) evidently is not enforced by the client, so the break only surfaces for tools with a strict cached `outputSchema`. That makes it a latent contract break rather than a wiki-only bug.
