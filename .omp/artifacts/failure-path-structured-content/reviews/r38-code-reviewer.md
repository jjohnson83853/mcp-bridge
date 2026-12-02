## Code Review Summary

**Mode:** specification (initial pass) — candidate `failure-path-structured-content-r38`, spec sha256 `1faf1de2…`, packet `3a174cca…`. Inputs: ticket `cbed417a…` (A1–A3), ledger, refinement-r0, root-cause-r0. Coverage: whole spec; live-byte verification of every named anchor in `direct_execution.go`, `error_attribution.go`, `bounded_delivery.go`, `tool_metadata.go`, `projection.go`, `tools.go`, `reload.go`, `refresh.go`, `session_exposure.go`, `core.go`, `config.go`, `catalog/validate.go`, and the cited test suites. 2 HIGH / 3 MEDIUM / 2 LOW.

### Issues

[HIGH][spec-feasibility] CR38-H1 — the CR37-H1 seam is still unconstructible
File: spec §4 "Test seam" steps (2)–(4); §5 AC1(c); §10 envelope
Confidence: HIGH
Issue: step (2) builds a config pinning `rawName`, but the constructor gains only `deps ...ReloadDeps` and hardcodes `progressiveTestConfig(t,"old")` (`progressive_session_test.go:258-263`); `Runtime.Reload` resolves pins and returns an error on an unresolved pin (`reload.go:692-694`, `resolveCandidatePins` blocker `:412-422`). With `Discover` returning only the fixture definition, admission fails; if `Discover` also returns `old`, the fixture tool is unpinned and never served. AC1(c) cannot be expressed at all: a pinned spec is named `publishedToolName` (wire, `projection.go:312`) whereas interest/dynamic specs use `effectiveWireName` (hash, `:339`), so only a **pin** can serve the 65–128-byte wire name, and the fixed `"old"` pin cannot carry it. Step (2)'s config is dead code.
Fix: let the seam accept the config (`newProgressiveSessionHarness(t, cfg *config.Config, deps ...ReloadDeps)` or an options variadic), update §10/T1's `progressive_session_test.go` allowance accordingly; or move AC1(c) to a descriptor/`realFailureObject`-level oracle that needs no publication.

[HIGH][owner-authority] CR38-H2 — residual (c) re-enters against a recorded owner decision and A2
File: spec §1 residual (c); contrast ticket A2 and ledger
Confidence: HIGH
Issue: §1(c) declares that over-ceiling failure frames keep today's substitution/drop, "so the #183 class persists there; out of scope". Owner acceptance A2 is unqualified ("No tool advertises an `outputSchema` for a path that can return text-only on failure"), and the recorded owner decision of 2026-12-01 (ledger:292) removed residual (c): "bridge caps win, every failure emits schema-valid S … Residual (c) removed; only (d) tiny-ceiling remains." The r38 intake's residual set is the two handoff/no-binding residuals — over-ceiling is not among them. r37 re-declared it as NEW (CR36-M3) with no later owner authorization.
Fix: record an explicit owner decision reinstating this residual, or bring over-ceiling failure frames into scope (deliver the maxObject while paging only `content[]`); at minimum reconcile §1 with the intake's residual set.

[MEDIUM][falsifiability] CR38-M1 — AC2(v)–(vii) and AC3's success-byte oracle are unnamed and outside RED/GREEN
File: spec §5 AC2(v)–(vii), AC3 last sentence; §6 T1 RED/GREEN
Confidence: HIGH
Issue: AC2's named test lives in `tool_metadata_test.go`, but (v)–(vii) are assigned to `tools_test.go` with no test function named; T1's command only runs `TestUpstreamErrorSchemaValidDelivery|TestUnrepairableOutputSchemaNotAdvertised`, so those rows get no RED evidence. AC3's "success-path delivery … byte-identical" has no owner file/function.
Fix: name the functions (e.g. `TestUnrepairableOutputSchemaNotAdvertisedAtDescribe`, `TestRepairableWrapSuccessUnchanged`) and add them to the `-run` pattern.

[MEDIUM][owner-amendment] CR38-M2 — the A1 truncation-marker semantics are not encoded
File: spec R1/AD3/AC1(a); ledger:189
Confidence: MEDIUM-HIGH
Issue: the owner amendment requires "the existing truncation marker semantics"; R1/AD3 specify only "the 144-escaped-byte rune-safe prefix", and AC1(a) expects "the computed prefix" — self-referential and silent on whether the 144 budget includes the marker. An implementation may omit the marker and still pass AC1(a).
Fix: state the split (prefix ≤144−len(marker) escaped bytes + marker, total ≤144) and have AC1(a) compute the expected message independently.

[MEDIUM][data-preservation] CR38-M3 — repairable path silently drops upstream error `structuredContent`
File: spec R1 ("the upstream `structuredContent` is not merged"), AD3; contrast `error_attribution.go:86-116` (r4 merges it)
Confidence: MEDIUM
Issue: for repairable tools AD3 replaces S with the bridge object, so an upstream error carrying its body only in S loses it from the wire; "full upstream body stays in `content[]`" holds only for text bodies. Not declared as a residual or covered by any AC, while the unrepairable row (AC1(d)) does preserve it.
Fix: declare the residual, or merge upstream members only when the result still validates against the served schema.

[LOW][evidence-accuracy] CR38-L1 — §3 "Discover is consumed ONLY at Reload"
File: spec §3 SEAM; `refresh.go:243-244`, `reload.go:648`
Confidence: HIGH
Issue: `Discover` is also wrapped/consumed by the refresh path; the seam conclusion only holds because the harness never refreshes. Also §3's served-name wording holds only for pinned specs (`projection.go:312` vs `:339`).
Fix: reword to "Reload/Refresh; no refresh after publication".

[LOW][traceability] CR38-L2 — AC renumbering vs packet AC1–AC4 / nonexistent AD5
File: spec §5 reconciliation; dispatch focus
Confidence: HIGH
Issue: the packet still refers to AC1–AC4 and AD5; the candidate has AC1–AC3 and AD1–AD4. Mapping is stated but not recorded where the Critic/state will read it.

### Closure evidence
CR37-M1 (unrepairable-delivery oracle) closed — AC1(d). CR37-M2 (real-object const fill) closed — AC1(e). CR37-M3 (executionState provenance) closed and feasible at `tools.go:356` (`projected` in scope, barrier released). CR37-M4 (catalog-only oracle) closed — AC2(vii) is constructible (`service_edge_test.go:418-434` registers an unpinned `broken`-style row). CR37-L1/L2 closed (`projection.go:312`, `:685-686`, `:555`, `:47/:82/:86`, `:94` all match live bytes). **CR37-H1 is not closed** (CR38-H1).

### Positive observations
Prune fidelity is clean: no tuple/`registeredTool`, no `registryDelta` type change, no handoff ACs, no stale-handler special-casing at `tools.go:316-337`, no caller-enumeration claim. Envelope is one task with every write path listed; `pinnedToolHandler`/`callPinnedTool` signatures untouched (`:356` is a literal inside `callPinnedTool`). Contract extension is compile-safe (all literals keyed/`emptyContract()`; `sameProjectedTool` compares `target`/`inputSchema`/`descriptorKey`, so verdict fields are safe). Preservation pins are repairable under AD2: `tools_test.go:717` and `service_edge_test.go:434` have no `required`; projection fixtures' const-required schemas are filled by AD1. Descriptor built at `projection.go:257` is the pointer stored in union entries (`:743-749`), so tools/list suppression falls out consistently. Sole production `sdkToolDescriptor` caller is `:257`; `search_tools` does not leak schemas (`tools_test.go:1001` negative assertion).

### Open questions
- Whether `sameProjectedTool` skipping (descriptorKey unchanged) can ever retain a stale verdict when only the served name changes: the target comparison covers it, so no action expected.
- Per-failure `catalog.ValidateSchema` re-resolves the schema document on the error path; acceptable given `internal/catalog` is read-only, but worth a note in AD3.

### Recommendation
REQUEST CHANGES