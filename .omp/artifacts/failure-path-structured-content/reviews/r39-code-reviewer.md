## Code Review Summary

**Mode:** specification (initial), candidate `failure-path-structured-content-r39` (packet `21c41290…`). Read spec §1–§10 plus live anchors across `direct_execution.go`, `error_attribution.go`, `bounded_delivery.go`, `tool_metadata.go`, `projection.go`, `tools.go`, `result_handle.go`, `catalog/{schema,validate}.go`, `config.go`, `reload.go`, `session_exposure.go`, and the cited tests. **1 HIGH / 3 MEDIUM / 2 LOW.**

### Issues

**[HIGH][spec-feasibility] CR39-H1 — over-ceiling resolver has no IsError discriminator**
File: `bounded_delivery.go:164`; §4 item 2; §9
Confidence: HIGH
Issue: `structuredReferenceForFrame(reference, contract, decision)` receives no `IsError`, and §4 enumerates the contract additions "exactly" without one, yet §9 requires keying on "the frame's IsError and `contract.repairable`". `repairable` is per-definition, so a success frame of a repairable tool is indistinguishable; applying the clause replaces success `S` with the error maxObject (violates R3(b)/AD3). AC3's byte-identity oracle does not require an over-ceiling frame, so it need not exercise the resolver.
Fix: name the plumbing — add `isError bool` to the resolver and the three call sites (`:294`, `:373`, `:456`) — and add an over-ceiling success guard to AC3.

**[MEDIUM][falsifiability] CR39-M1 — AC1(g) cannot enter the over-ceiling frame**
File: §5 AC1(g); §4 seam step 2; `progressive_session_test.go:265`
Confidence: HIGH
Issue: paging requires payload > `DeliveryCeilingBytes` (`bounded_delivery.go:66`); config enforces preview < delivery (`config/bounds.go:305`), so setting only `preview_ceiling_bytes` leaves 8192 and a multi-KB body returns unchanged. The harness builds `ToolSurfaceConfig{Model:…}` with `RetainedResults` nil, so `boundedCallToolResult` returns the result unchanged (`bounded_delivery.go:650-652`); the seam recipe never wires it.
Fix: require a small `delivery_ceiling_bytes` (plus dependent caps) and have the config option supply `RetainedResults` only when used.

**[MEDIUM][spec-consistency] CR39-M2 — undeclared S-less residual contradicts R1/A2**
File: §4 AD3(2); §1; `bounded_delivery.go:373-375,454-458,310-325`
Confidence: HIGH
Issue: AD3(2) keeps the fit ladder below the maxObject width; `resultReferenceFits` nils `S` and `duplicateResultPrefix` drops it. R1 says "no S-less emission", §1 says no other residual is declared, and A2 forbids an advertised schema whose failure path can be text-only.
Fix: obtain owner authorization and declare the residual, or make maxObject delivery authoritative.

**[MEDIUM][falsifiability] CR39-M3 — seam step 5 contradicts AC1(d)**
File: §4 seam step 5; §5 AC1(d)
Confidence: HIGH
Issue: step 5 asserts the served descriptor carries `outputSchema`; AC1(d) uses "the seam" with an unrepairable schema whose descriptor must omit it. One helper cannot satisfy both.
Fix: parameterize the expectation (advertised bool) or add a separate unrepairable seam.

**[LOW][spec-consistency] CR39-L1 — residual (a) misdescribes AD2**
File: §1(a)
Confidence: MEDIUM
Issue: a required/constrained `execution_state` other than `"executed"` fails the fixed fill under `ValidateSchema`, so AD2 suppresses rather than "advertises" (consistent with §9's fixed-set exclusion). Reword to "the verdict is proven only for the reachable `{"executed"}` instance".

**[LOW][falsifiability] CR39-L2 — AC1(c) fallback clause ungrounded**
File: §5 AC1(c)
Confidence: MEDIUM
Issue: (c) requires the maxObject fallback for the long-name fixture but names no schema that forces it. Name AC1(b)'s message-const variant in (c).

### Closure / verification
Closed: CR38-M1 (named tests + RED pattern), M2 (144/133/11 split; `boundedUpstreamCode` semantics verified), M3 (merge + labeled block + AC1(f)), L1 (§3 names refresh), L2 (§6 mapping). CR38-H1 substantially closed (options variadic feasible: constructor `:258`, external callers `:153/:63/:119/:394/:75`; pin resolution `reload.go:690-694`; long-name pin `projection.go:312`). CR38-H2 not closed (H1/M2). All cited §3/§4 anchors verified against live bytes; prune fidelity clean; envelope is one T1 with all 6 production + 4 test paths and no `pinnedToolHandler`/`callPinnedTool` signature change. r4 fixtures carry no outputSchema; r9 suite contracts stay zero-valued `repairable=false`; projection const-required fixtures remain repairable.

Limits: no test/lint execution (read-only); `x-fastmcp-wrap-result` resolution in jsonschema-go unverified (module cache unreadable) — §3's tripwire stands.

### Positive Observations
Anchor accuracy is high; AD1 const fills keep `progressive_projection_test.go` green unedited; AD4's union-target resolution matches the existing hash-request path (`tools_test.go:152` readName = `core.PublicName`).

### Recommendation
REQUEST CHANGES