## Code Review — `failure-path-structured-content` r33 (specification mode, initial pass)

**Subject:** spec r33 (sha256 74e16ce4…). **Mode:** specification; **pass:** initial. **Limits:** read-only, no git/LSP/shell; RED/GREEN not run (not claimed). All anchors re-checked against live bytes.

### Issues

**[HIGH][feasibility/spec-conformance][Confidence: HIGH] Describe gate is not inside a barrier-held section**
File: spec AD5, §4 design item 6, §4 shared-state, T1 (tools.go clause); live `internal/service/tools.go:685-686`.
Issue: the plan says the `describe_tool` gate resolves `coordinator.union` "under the barrier-held critical section … the same sections that already read `coordinator.union` at `:325` and `:92-97`". Live: the gate (`payload["output_schema"]` at `:686`) holds **no** barrier; `union` is replaced/mutated under the barrier (`projection.go:1017-1020`, `462-463`) and read under it at `tools.go:325` and `session_exposure.go:92-97`. Implemented as written → unsynchronized concurrent map read (data race; `go test ./...` without `-race` misses it). §3's [INFERENCE] also wrongly lists `:305` among "existing" sections, contradicting §3's own "coordinator is acquired only at `:308`".
Fix: require a NEW critical section in the describe handler (`coordinator := t.projectionCoordinator(); coordinator.barrier.Lock()` around both candidates, unlock before use); add it to T1's tools.go change list; correct §3/§4.

**[MEDIUM][spec-ambiguity][MEDIUM] `property_path` has two conflicting sources**
File: spec AD3(ii)/AD4/AD6, T1 `realFailureObject(..., propertyPath string, ...)`; live `direct_execution.go:43-44`, `:34`.
Issue: `contract.propertyPath` is the publication-maximal derivable path; the real object may carry `property_path` only when a live path was derived (row 2). The same-named constructor parameter invites passing `contract.propertyPath`; rows 5/7/8 have live contracts whose publication path can be non-empty, and no oracle asserts absence there (AC2(a-vi) asserts absence only for the unresolvable-input row), so a fabricated `property_path` passes every test.
Fix: define the parameter as the frame's real path (`""` unless `attribution.propertyPath` set); state `contract.propertyPath` is consumed only inside maxObject construction; pin equality in AC2(a-ii).

**[MEDIUM][coverage-gap][MEDIUM] AC1 variant constructor is named but not parameterized**
File: spec AC1/T1 constructor; AC2(a-ii)/(a-vi)/(a-vii); live `progressive_direct_execution_test.go:61,140`, `progressive_projection_test.go:155-158,208`.
Issue: (a-ii) needs a required input property, (a-vi) the unresolvable input schema, (a-vii) the fixture `directExecutionUpstream` plus the post-reload `*Assembly`/`projectedTool` for `directAdapterForTest`; the description fixes only Discover+OutputSchema+rawName, and `newDirectExecutionFixture` cannot be reused (it reloads `progressiveTestConfig(t,"old")`).
Fix: specify the helper's signature/returns (input+output schema, upstream → harness/assembly/projection/owner), built from `progressiveTestDeps(upstream)` with Discover overridden; name it in (a-ii)/(a-vi)/(a-vii).

**[LOW][stale-anchor][HIGH]** `projection.byName` literal is `:262-268`, not `:267-273` (five citations: §3, AD6, design 5, T1, §9); `result_handle.go:142` is `:141`. §3's "every anchor read-verified this pass" is overstated — recurrence of the CR32-L2 class.

**[LOW][spec-consistency][HIGH]** AD6 names `maximalFailureObject` as the publication constructor; no such symbol exists in the design/T1 inventory (the maxObject is built inside `computePublicationVerdict`).

**[LOW][spec-consistency][HIGH]** AC3(iii) says the candidate "ALWAYS also carries … the wrap `result`"; AD3(iii) carries `result` only when required or `x-…-wrap-result:true`, and the cited six-key closed fixture has neither. Suppression still holds via `property_path`.

### Closure evidence
CR32-M1 closed as the seam (recipe verified live); residual parameterization is issue #3. M2 closed (`:305`/`:349-354` overrides specified; live `:303`, `:350-354` confirm the gap). M3 closed (adapter has `projectedTool`; feasible). L1 closed (four files match the write set). L2 closed (`:448-478`; live subtest starts at 448; only the historical `:452-478` mention survives).

### Open Questions
**[HIGH]** AC2 has no `(d)` subtest (jumps (c)→(e)); residual (d) is pinned by AC1(h-β). State the deliberate skip.

### Positive Observations
Prune fidelity clean (no tuple/`registeredTool`, no `registryDelta.add` change, no handoff/stale-handler special-casing, no fallback rows, no caller enumeration). AD5 one-source verdict, byte-frozen `errorResultWithAttribution`, renderer-only `internalErrorResult`, and pinned `pinnedToolHandler`/`callPinnedTool` signatures match live bytes. Envelope: one T1, 11 write paths. AC1(h) ceiling formula matches live `resultReferenceFits` (`bounded_delivery.go:248-258`).

### Recommendation
REQUEST CHANGE**Recommendation**
REQUEST CHANGES
