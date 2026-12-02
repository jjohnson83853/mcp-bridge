# Issue #183 root-cause trace r0 (read-only debugger `Trace183`)

Scope: code-path causal trace; no code changes. Trace under `internal/service/` and `internal/upstream/`.

## Observation

#183 reports absent structured output after env 5 fails; env 6 succeeds. The loss sites are established in code, but the actual upstream failure shape was not captured in intake; selecting one live chain is inference.

Confidence: high for code paths; low for the live branch.

## Hypotheses

| Rank | Hypothesis | Evidence for | Gap |
|---|---|---|---|
| 1 | Non-error wrapped error body becomes text-only when bounded | Projection mutation explicitly removes references | Raw upstream result/size missing |
| 2 | Genuine tool error loses oversized structured reference | Preview/terminal budget fallback allows this | Small attribution-only object normally fits |
| 3 | Small text-only tool error passes through unchanged | Upstream may supply this shape | Contradicted: r4 adds structured attribution |

## Ordered direct-path trace (I=IsError, S=StructuredContent, C=Content)

1. `internal/upstream/dedicated.go:493-506` distinguishes SDK failure from returned MCP result. SDK failure becomes dispatch failure; a returned result is marshalled intact. Docker HTTP non-2xx does not establish MCP `I=true`. FastMCP may raise a tool error or return an error-body string; its implementation/raw response is unavailable.
2. `internal/service/direct_execution.go:53-59`: dispatch failure returns attributed `I=true, S=error-map, C=text` immediately. Otherwise decode preserves upstream fields (`internal/service/tools.go:1197-1206`).
3. Upstream `I=true`: projection is skipped (`direct_execution.go:67`); attribution runs at `:81-88`. Missing `S` becomes `{tool_name,server}` (`error_attribution.go:86-93`); original `C` and `I=true` survive.
4. Upstream `I=false`: attribution never runs. With this request's `select`, projection skips payload transformation (`field_projection.go:123-124`; `tools.go:1679`). Nevertheless, `direct_execution.go:135-149` adds disclosure to nil/object `S`, setting `Mutated=true`. `C` and `I=false` remain unchanged.
5. `direct_execution.go:94` supplies the schema contract. `bounded_delivery.go:34-42` extracts required names only — no validation/repair. At `:49-88`, serialized size within the delivery ceiling returns the existing result.
6. Over ceiling: retained commit drops mutated references (`result_handle.go:128-129`); frame selection also rejects them (`bounded_delivery.go:164-172`). Preview sets `S=nil` when the reference fails budget (`:373-380`); terminal likewise (`:456-461`). `C` becomes serialized-result prefix; `I` preserved. Non-empty text passes the guard (`:259-269`).

## Minimal sufficient loss conditions

- Direct non-error wrapped result + disclosed projection mutation + bounded delivery.
- Independently, an oversized failure reference can be budget-dropped.
Neither requires malformed JSON. These bounded rules also affect #174 success frames.

## Second defect

Retaining r4's attribution-only map still omits a schema-required `result`; it also lacks `code`/`message`/`retryable`/`execution_state`. Strict validation can still fail.

## Offline test seams (not executed)

- `internal/service/progressive_direct_execution_test.go:28,61,140,704`: injected raw result; small genuine error.
- `internal/service/bounded_delivery_test.go:71,206,433`: mutated reference, budget omission; repeat with `I=true`.
- `internal/service/result_paging_integration_test.go:153,278,309`: retained reconstruction/wire absence.

## Critical unknown

Raw upstream result, serialized size, actual RPC name, caller SDK/version. Literal `call_tool` uses `tools.go:908,1110,1161-1173`, not direct execution; it wraps `S` and has no advertised output schema (`:159-168`). Python SDK v1.22.0 reportedly skips output validation for `I=true` (unverified in r0; follow-up requested).

## Escalation

Capture those boundary artifacts. Env 5's upstream fault versus env 6 success does not establish its MCP representation or whether r4 ran.
