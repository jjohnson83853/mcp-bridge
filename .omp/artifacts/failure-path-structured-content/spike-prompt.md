# Bounded spike: issue #183 failure-path delivery

Implement the two authorized behaviors below against the current working tree, with tests, and report facts. Do NOT commit, do NOT touch any file outside the list, do NOT run the full suite more than once at the end.

## Files you may edit
- internal/service/error_attribution.go
- internal/service/direct_execution.go
- internal/service/bounded_delivery.go
- internal/service/tool_metadata.go
- internal/service/projection.go
- internal/service/tools.go
- internal/service/progressive_direct_execution_test.go
- internal/service/progressive_session_test.go
- internal/service/tool_metadata_test.go
- internal/service/tools_test.go

## Behavior 1 — upstream error delivery
For a tool whose served descriptor carries an `outputSchema`:
- If the upstream result has `IsError == true`, deliver `IsError: true` with `structuredContent` validating against that schema.
- Build the real object at delivery: `code:"upstream_tool_error"`, `tool_name` = served descriptor name, `server` = ServerID, `retryable:false`, `execution_state` = the frame's state, `message` = rune-safe escaped prefix of the first non-empty upstream text block, at most 144 escaped bytes including the existing `"[truncated]"` marker when truncated; wrap `result` = message when the schema requires `result` or declares `x-fastmcp-wrap-result:true`; required members with declared `const` filled with that const; required `property_path` filled `""`.
- If an upstream structuredContent would be dropped, preserve it verbatim in a labeled `content[]` text block (`"upstream structured content: " + JSON`).
- Merge upstream structured members only if the merged object still validates; otherwise deliver the real bridge object.
- Validate the real object; on failure deliver a stored, publication-validated maximal object (`maxObject`) instead.
- Failure frames of these tools NEVER return text-only structuredContent: `maxObject` is authoritative and bypasses the fit ladder; only `content[]` may page. Duplicate frames reproduce the original delivered frame (same S), never swap to `maxObject`.

## Behavior 2 — suppression
At publication, if `maxObject` fails validation, or the schema document is invalid, or a required member cannot be filled, do not advertise `outputSchema` in `tools/list`. For `describe_tool`: resolve the served union entry by `logicalToolTarget{binding.ServerID, binding.RawName}`; if an entry exists, gate on its descriptor; if none exists, keep today's forwarding (record this as a known residual in your report).

## Tests to add (named)
- `TestUpstreamErrorSchemaValidDelivery` (under-ceiling, marker+wrap, content preserved)
- `TestUpstreamErrorMaxObjectFallback` (const-message schema forces fallback)
- `TestUnrepairableOutputSchemaNotAdvertised` (descriptor level)
- `TestUnrepairableOutputSchemaNotAdvertisedAtDescribe`
- `TestRepairableWrapSuccessUnchanged` (success bytes unchanged)
- One over-ceiling failure case and one duplicate case.

Use a fixture constructor that publishes a definition carrying the docker schema before `tools/list`; if the harness cannot take config/deps, extend it minimally.

## Report back (facts only)
1. Files changed with exact symbols/lines.
2. The three decisions the code forced: (a) merge-failure fallback, (b) duplicate-frame S, (c) describe with no union entry — what you implemented and which existing test forced it.
3. Commands run and their actual output tails: `gofmt -l ...`, `go build ./...`, `go vet ./internal/service/...`, `go test ./internal/service -run 'TestUpstreamError|TestUnrepairable|TestRepairableWrapSuccessUnchanged|TestPinnedCallRejection' -count=1`, then `go test ./internal/service -count=1` once.
4. Any behavior that could not be satisfied and why. Do not weaken assertions to pass.
