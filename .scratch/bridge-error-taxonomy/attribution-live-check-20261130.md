# Attribution: live wire check of the deployed bridge (2026-11-30)

Client used for the check: this session's MCP client (`mcp__tool_call_tool` / `mcp__tool_describe_tool`), i.e. a real
MCP client on the same deployed bridge hermes calls. Catalog revision `57e2e9f49b98540d8c537523c2bfecf25ead2348337a3b776eef7a236fb5cd91`.

## Verdict per owner expectation

| # | Expectation | Result on the wire |
|---|---|---|
| 1 | `tool_name` on every failure | **Present** in `structuredContent` for admission failures (`unknown_tool`, `invalid_arguments`, backend/catalog). Absent for upstream-reported errors: `direct_execution.go:79-83` copies `upstream.StructuredContent` without adding attribution. |
| 2 | `property_path` on argument failures | **Present for some schemas, never for the GitHub server's.** `portainer__EndpointSnapshots` + `environment_id:"x"` -> `property_path:"/environment_id"`. Four `github__issue_read` variants -> no `property_path`. |
| 3 | Distinguishable misses | **Not implemented.** Wrong-prefix and nonexistent both produce `unknown_tool` + "no such tool in the published catalog" (`tools.go:617`, `:940`); only the echoed `tool_name` differs. |

Observed payloads (verbatim):

```json
{"code":"unknown_tool","execution_state":"not_started","message":"no such tool in the published catalog","retryable":false,"tool_name":"github__not_a_tool"}
{"code":"invalid_arguments","execution_state":"not_started","message":"arguments do not satisfy the tool's stored input schema","property_path":"/environment_id","retryable":false,"server":"portainer","tool_name":"portainer__EndpointSnapshots"}
{"code":"invalid_arguments","execution_state":"not_started","message":"arguments do not satisfy the tool's stored input schema","retryable":false,"server":"github","tool_name":"github__issue_read"}
```

## Why the GitHub path is missing (root cause)

Two independent mechanisms, both in `internal/catalog/validate.go`:

1. **Schema extensions defeat representability.** `github__issue_read`'s stored schema carries `x-mcp-header` on
   `owner` and `repo`. jsonschema-go v0.4.3 keeps unknown keywords in `Schema.Extra`; `representableSchema`
   (`validate.go:789-811`) rejects any nonzero `Extra` at `:800-801` because it is absent from the whitelist at
   `:815-822`. `decideContainerWithResourceChain:256-257` then sets `terminal=true` and `:361-366` returns
   `verdictOmitted` rather than `verdictOffending`, so `FirstInvalidPropertyPath:204-205` returns `("", false)`.
2. **Multiple simultaneous offenders are omitted by design** (`:364-365`), preserving the single-owner rule. Probes
   with several missing required fields would omit the path even without (1).

Discriminating evidence: with exactly one offender and all required fields supplied
(`{method:"get",owner:"octocat",repo:"hello-world",issue_number:"abc"}`), the path is still absent -> (1) is
operative, not (2). Portainer works because its schema declares `additionalProperties:false, required:[]`, so
`environment_id` is a single unexpected-property claim (`:295-303`, `:373-374`).

## Why hermes still sees `{"error":"<message>"}`

`errorResultWithAttribution` (`internal/service/error_attribution.go:44-63`) sets `Content:[{text: message}]` -
message only - and carries the object in `StructuredContent`. This client renders both (text line plus a JSON block),
so the object is demonstrably on the wire; a renderer that reads only `content[0].text` shows exactly the bare message.
Making the *text* channel an object is a contract change, not a bug fix.

## Also observed

- `search_tools` still answers with the legacy attribution-free `errorResult` (`tools.go:505-545`); `expose_tools` and
  result-handle rejections likewise (`tools.go:735`, `result_handle.go:489,496`, `bounded_delivery.go:806`).
- `arguments:{}` on `portainer__EndpointSnapshots` was NOT rejected locally: it dispatched and returned an
  `upstream_result`, so required-argument enforcement varies by schema.

## Minimal fix boundary (not implemented; engineer-owned)

`representableSchema` must tolerate the documented inert `x-mcp-header` annotation without treating arbitrary unknown
assertions as unsupported. Regression probes to keep: single-offender GitHub type and enum violations must yield
`/issue_number` and `/method`; multi-offender cases must stay omitted; Portainer's `/environment_id` control must
still pass.
