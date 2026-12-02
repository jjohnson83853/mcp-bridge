# 01 — Failure-path results keep a schema-satisfying structuredContent

**What to build:** When a proxied tool advertises an `outputSchema` and the upstream
call fails, the bridge currently delivers an error result the caller's MCP SDK
rejects as `outputSchema defined but no structured output returned`. After this
ticket a failure on such a tool returns an attributed, machine-readable bridge
error (`code`, `message`, `tool_name`, `server`, `retryable`, `execution_state`,
`IsError: true`) whose `structuredContent` satisfies the advertised
`outputSchema`, so the upstream error body reaches the caller instead of an
unattributed client-side validation error.

**Blocked by:** None — can start immediately.

**Status:** ready-for-agent

**Owner source:** issue #183
(`https://github.com/jjohnson83853/mcp-bridge/issues/183`), reproducible
2026-11-30 with catalog `bcc0c995…`.

- [ ] `call_tool(portainer__docker_proxy, environment_id=5, path=/containers/json, ...)`
      no longer produces a caller-side `Output validation error`; it returns an
      attributed bridge error naming the tool, the server and the upstream status.
- [ ] No tool advertises an `outputSchema` for a path that can return text-only
      on failure.
- [ ] The upstream's own error body (the Docker API 4xx/5xx text) is preserved in
      the delivered message, not swallowed.
- [ ] A deterministic regression test covers a proxied tool whose upstream returns
      non-2xx while `outputSchema` is advertised.

**Owner acceptance (issue #183, verbatim):**

- `call_tool(portainer__docker_proxy, environment_id=5, /containers/json)` no longer
  produces a caller-side `Output validation error`; it returns an attributed
  bridge error naming the tool, the server, and the upstream status.
- No tool advertises an `outputSchema` for a path that can return text-only on failure.
- A regression test covers a proxied tool whose upstream returns non-2xx while
  `outputSchema` is advertised.

**Preserved contract:** #174 (bounded-frame success path), #177/#178 (failure
taxonomy), #173 (wrapped-payload projection), and the delivered
`bridge-error-attribution-complete` r4 contract.

**Owner evidence (issue #183):** the same call against environment 6 succeeds
(20,708 B, paged); environment 5 fails, so the upstream is erroring, not the
request. `describe_tool` advertises `output_schema: {result: string}` with
`x-fastmcp-wrap-result: true`. The bridge does not emit the
`Output validation error` string — the caller's SDK does — so the delivered
result carries no `structuredContent`.

Formal ACs, contract boundaries and design are the planner's.
