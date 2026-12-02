## Code Review Summary

**Mode:** specification, initial pass. Candidate `failure-path-structured-content-r36` (spec + ticket + ledger). **Files reviewed:** 3 artifacts + 12 live source/test files.
**Total Issues:** 10 (CRITICAL 0, HIGH 2, MEDIUM 4, LOW 4)

### Issues

[HIGH][spec-conformance/feasibility] Suppression invalidates existing pins outside the write set
File: `.scratch/failure-path-structured-content/spec-r36.md:19` (R2), `:53` (AC3), §10 writePaths
ID: CR36-H1 · Confidence: HIGH
Issue: `progressive_projection_test.go:147-152,342,522-529` advertise schemas requiring `generation`/`accepted`, outside the AD1 member set ⇒ AD2 `repairable=false` ⇒ `OutputSchema` nil. Assertions at `:252-255,:589,:623,:669` then fail. The file is not a write path, and T1 GREEN requires `go test ./...` exit 0 ⇒ T1 cannot complete as specified.
Fix: add `internal/service/progressive_projection_test.go` to writePaths and name those four assertions in AC3's modified set (re-fixture with AD1-fillable required members), or show how these pins stay green without suppression.

[HIGH][spec-completeness] AD4 describe lookup keys are undefined and insufficient
File: spec `:43` (AD4), AC3 `:53`; `internal/service/tools.go:555` (`resolveBinding`), `:685`; `session_exposure.go:92-96`
ID: CR36-H2 · Confidence: HIGH
Issue: union keys for pinned tools are `publishedToolName(serverID,rawName)` (`projection.go:307` → `alpha__read`), while describe requests use `core.PublicName` (`t_…`); `resolveBinding` returns `pub = requested name`, so the "BOTH name candidates" the spec names are identical and match no union entry ⇒ fail-closed omission ⇒ `tools_test.go:771-772` and `service_edge_test.go:759` fail.
Fix: resolve the served entry by `logicalToolTarget{binding.ServerID,binding.RawName}` (unionTool.target), or add `publishedToolName(binding.ServerID,binding.RawName)` to the candidate set; state it explicitly.

[MEDIUM][contradiction] AD4 `:43`: "fail-closed omission when no served entry resolves" vs "Catalog-only tools (no served union entry) are unchanged" — mutually exclusive for the same case. Fix: choose one and add an AC oracle for catalog-only describe.

[MEDIUM][preservation/observability] Contract `tool` source conflicts with §9
File: spec `:48` (touch list 6) vs `:81` (§9); `direct_execution.go:94` (current `binding.RawName`)
ID: CR36-M2 · Confidence: HIGH
Issue: "server/tool from the descriptor name" changes `contract.tool` from rawName to served name for every tool, altering the `structured_content_substituted` `tool` value (`bounded_delivery.go:197-200`); §9 simultaneously demands the `:356` contract "reproduce the old `:94` values" for server/tool. Not declared in §7.
Fix: keep `contract.tool = binding.RawName` and add a distinct served-name field for the object, or amend §7/logging-contract and delete the §9 parity requirement.

[MEDIUM][contract-coverage] R1's unconditional schema-validity vs R4's bounded-frame carve-out
File: spec `:13` (R1) vs `:16` (R4); `bounded_delivery.go:164-172,359-386,450-461`
ID: CR36-M3 · Confidence: HIGH
Issue: a failure frame above the delivery/preview ceiling substitutes or drops S (`reference` rejected → S nil/frame), so the advertised schema is again unsatisfied — the #183 class persists for large bodies, yet R1 states the guarantee unconditionally and §1 declares only two residuals.
Fix: qualify R1 with the configured ceiling and declare the over-ceiling bounded-frame case as a third residual (follow-up issue), or add AC1(c).

[MEDIUM][served-name] AD3 never names the tool_name/server source
File: spec `:41`; `direct_execution.go:34` (`publishedToolName`); `tools.go:1210` (`effectiveWireName`), `:1233`
ID: CR36-M4 · Confidence: MEDIUM
Issue: for unpinned projected tools, the served name is `effectiveWireName` (public hash when wire length >64), while `attribution.toolName` stays `publishedToolName` (wire name up to 128) — a 65–128-byte wire name diverges, violating R1's "served name". AD3 leaves the source to the implementer (natural choice: `attribution`); AC1's short fixture cannot catch it.
Fix: state that both real and max objects take `tool_name`/`server` from `contract.tool`/`ServerID`, and add a long-wire-name fixture.

[LOW] Anchors: `:21` claims `direct_execution.go :82 contributeOperation("tool_error")` — actual `:61`; `errorResult` is `:82`, not `:83`; AC3's `tool_metadata_test.go:36/:87` are statements inside `TestMetadataDescriptorCarriesSource`, not pins (pin is `:170`). Cite symbols/functions.

[LOW] AD4's unionTool verdict copies are unnecessary for tools/list (union descriptors already come from `sdkToolDescriptorWithVerdict`, `projection.go:257,497,743`) — either drop them or state the actual consumer.

[LOW] Intake inconsistency: the shared packet says "AC1–AC4"; the candidate defines only AC1–AC3 (preservation is AC3). Reconcile numbering.

[LOW] AC3's named preservation list omits `service_edge_test.go:759`, which the packet pins.

### Open Questions
[HIGH] Stored `maxObject` is delivered by reference with no immutability/copy statement; W09E names "fresh repaired maps"/"entry.reference never written" as risk targets. State a per-delivery shallow copy or the immutability invariant. Confidence: LOW (no mutation demonstrated).
`structuredContentContract.executionState` duplicates AD1's constructor value; state who sets it.

### Positive Observations
- AD3 closes the r35 HIGH: the real object is now marshalled and validated, with the publication-validated maxObject as the single fallback; AC1(b)'s const direction is correct.
- Prune fidelity clean: no tuple/`registeredTool`/`registryDelta` type change, handoff AC, stale-handler special-case, fallback row or caller enumeration.
- Anchors for `bounded_delivery.go:24-28,34-41,45,49,52,119`, `projection.go:44,64,257,262,497,743`, `error_attribution.go:25,47,86`, `tools.go:312,356` verified exact; `TestUpstreamErrorCarriesAttribution`'s fixtures genuinely carry no outputSchema (`directAdapterForTest` overrides input schema only).
- The `x-fastmcp-wrap-result` assumption is code-supported: `representableSchema`/`inertAnnotationKey` (`catalog/validate.go:789-845`) gate only `FirstInvalidPropertyPath`, not `ValidateSchema`/`ValidateSchemaDocument`, so the docker schema is not suppressed.

### Review limits
No shell/Git/LSP: candidate sha256, diff scope and RED/GREEN execution are unavailable/unrun; `[INFERENCE]` from source reading only. No tests run by this review.

### Recommendation
REQUEST CHANGES