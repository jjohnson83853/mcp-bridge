## Code Review Summary
**Mode:** specification (implementation r23) · **Pass:** repair · **Files reviewed:** 8 · **Total:** 5

### By Severity
CRITICAL 0 · HIGH 1 · MEDIUM 3 · LOW 1

### Issues

**[HIGH][spec-contradiction] Zero-tuple fallback contradicts the unmodified `:863` pin**
`progressive_direct_execution_test.go:863-877`; `tools.go:330-353`; AC7(iii-d-α; AD7 fallback (3)
Confidence: HIGH
The `:863` call is the 4-arg wrapper → zero tuple → fallback; `coordinator.union[name]` is populated (`newDirectExecutionFixture` publishes via `Published`→`applyRegistryDelta`), and the owner is the probe session → `:330-331`, binding nil → today 5 keys, `server` absent. AC7(iii-d-α requires `server == registration.target.serverID` on exactly that state (and `len==6`, plus `ownerLogs[0]["server"]`), so the test fails. If the fallback instead omits `server`, AC7(iii-d-α fails. AD7 scopes server enrichment "on this class" (tuple) while the AC applies it to the fallback.
Fix: state one rule — zero-tuple fallback keeps `:351-353` binding-only attribution (r4 pin) and sources only the schema; then rewrite (iii-d-α) to assert `server` absent, or move the α row to the tuple class.

**[MEDIUM][contract-gap] `tools.go:334-335` is unclassified**
AD7 "stale-handler class"; §3 evidence; §9 target 8 ("enumerated exactly")
Confidence: HIGH
The arm `registration.target != projected.target || …ServerID/RawName` fires before the `:336` guard and is in neither the guard-consistent (`:338`,`:344`) nor the stale-handler list (`:316-321`,`:330-331`,`:332-333`,`:336-337`). Its contract source is undefined; a binding-derived choice reproduces the C3 defect on a re-pin window (identical descriptors, different target).
Fix: add `:334-335` to the stale-handler class in AD7/T1/§9 and stage it (re-pin same name to another server).

**[MEDIUM][contract-violation] CR22-04 "sole production call" is false**
`projection.go:427`, `:441`, `:964`, `:813`
Confidence: HIGH
`validateProjectionDescriptors` takes `[]*mcp.Tool` and has three production callers, two passing `[]*mcp.Tool` (`:427` via `changedProjectionDescriptors`, `:964`). Changing its parameter to the add-entry type breaks both; design item 5 names only `:441`.
Fix: either keep a `[]*mcp.Tool` validator and call it per `entry.descriptor`, or enumerate `:427`/`:964` as updated call sites.

**[MEDIUM][falsifiability] Two AC7 rows name no constructible rejection**
AC7(iii-d-α), AC7(iii-b)
Confidence: MEDIUM
(iii-d-α invokes the 2-arg handler with the registered descriptor on a healthy assembly → key+input-schema+drain all pass → the call executes and never reaches `:354`. (iii-b's "draining scenario where `projected.binding` is nil" is contradictory: `:344` requires a non-nil binding; the reachable `:332` state is tool-absent-from-projection, already staged by `removeDirectTestProjectionTool` `:178-190`).
Fix: name the arm-inducing condition (nil assembly or `removeDirectTestProjectionTool`) and drop "draining".

**[LOW][editorial] Stale anchors**
AD7/T1/AC7(vi): pause hook `:1034-1036` (actual `:1038-1039`); add construction `:770-790` (actual `:733-758`); `:674` called an empty-delta return (actual error return). Fix: correct anchors.

### Closure evidence
- CR22-01 **closed**: `registeredDescriptor.Name` is the served name (`projection.go:312`, `:339` verified).
- CR22-02 **compile closed**: caller set verified exhaustive (`:1042`, `benchmark:98,:113`, `progressive:842,:863`); behavior-compat **not closed** (finding 1).
- CR22-03 **closed**: absent/empty ⇒ false (`core.go:27-38` has `RawName`; staged union copy `:494-503` carries bytes; AC7(vi) byte-equality pin).
- CR22-04 **partial** (finding 3); `delta.add` consumers `:441,:538,:576,:785,:1038-1042` and `session_exposure.go:219` verified.
- CR22-05 **not closed** (finding 1).

### Limits
No test execution (RED/GREEN unrun); cap arithmetic (AC8(vii)/(viii), AC4(v)) not re-derived — declared operational, not normative; no LSP/graph/git evidence.

### Positive
Wrapper preservation is minimal and exhaustive; absent-schema totality and the served-name rule are correct root repairs; AC8(xi) validate-vs-fit split is genuinely discriminating.

### Recommendation
REQUEST CHANGES
