Produce **r34** from `spec-r33.md` by applying the seven r33 findings (seq 177). Do NOT return the full spec and do NOT chunk. Return ONLY a JSON array of exact replacement edits.

# Required output shape
{"edits":[{"old":"<exact substring of spec-r33.md, unique>","new":"<replacement>"}],"handoff":"<short>"}

Rules: each `old` MUST be a verbatim unique substring of the current `spec-r33.md` (read it first); keep the whole payload under 25 KB; cover every fix; no placeholders or ellipses.

# Fixes
1. CR33-H1 — describe barrier: require a NEW critical section in the describe handler: acquire the projection coordinator, `barrier.Lock()`, resolve both candidates (`publishedToolName` then `effectiveWireName`), copy the needed bytes into locals, unlock before use. Add it to T1's tools.go change list. Correct §3 (the `:305`-as-existing-section claim) and §4.
2. CR33-M1 — `property_path` source: the `realFailureObject` parameter is the frame's real path (`""` unless `attribution.propertyPath` was derived); `contract.propertyPath` is consumed only inside maxObject construction. Pin absence in rows 5/7/8 and equality in AC2(a-ii).
3. CR33-M2 — AC1 constructor parameterization: specify the helper signature/returns (input schema, output schema, rawName, upstream -> harness/assembly/projection/owner), built from `progressiveTestDeps(upstream)` with Discover overridden; name it in AC2(a-ii)/(a-vi)/(a-vii).
4. CR33-L1 — anchors: `projection.byName` literal `:262-268` in all five citations; `result_handle.go:141`; drop "every anchor read-verified".
5. CR33-L2 — symbol: name the real publication constructor (`computePublicationVerdict`) or add `maximalFailureObject` to the T1 inventory; align AD6.
6. CR33-L3 — AC3(iii): carry `result` only when required or `x-fastmcp-wrap-result:true`; suppression still via `property_path`.
7. State explicitly that AC2 has no (d) subtest by design; residual (d) is pinned by AC1(h-beta).
