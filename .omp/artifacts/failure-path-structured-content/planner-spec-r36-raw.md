# Specification: failure-path-structured-content (r36, DRAFT)

## 1. STATUS
- ID `failure-path-structured-content`; revision **r36**; DRAFT; planning-only read-only pass; no file written.
- Scope (owner "narrow", 2026-12-01): exactly two behaviors — (1) upstream-error failure delivery for proxied tools with a repairable advertised `outputSchema`; (2) publication suppression for unrepairable ones. Supersedes r22-r35 in breadth; spec-r35 is read only for the maxObject/verdict definitions (here narrowed in AD1/AD2).
- Non-goals are declared in R4 and deferred to the follow-up issue on #183.
- Owner authorizations (one line): targeted suppression (2026-11-30), the A1 amendment (bounded 144-escaped-byte `message` prefix with the full upstream body preserved in `content[]`), the 2026-12-01 SCOPE-CUT to the upstream-isError arm plus suppression, and this minimal r36 rewrite (≤25 KB).
- Revision-delta parameters: `bootstrap:true` (from-scratch narrowed rewrite; every whitelisted section id claimed; prior revision per the coordinator ledger).
- No test results are claimed anywhere; RED/GREEN commands are specified, not run.

<!-- specdd:requirements:start -->
## 2. REQUIREMENTS
- **R1 (upstream-error failure delivery).** For a proxied tool whose advertised `outputSchema` is repairable under AD2, when the upstream result of a direct invocation carries `IsError:true`: the bridge returns a result with `IsError:true` and a `structuredContent` that validates against the schema `tools/list` served, carrying bridge attribution — `code` = `"upstream_tool_error"` (exactly), `tool_name` = the served name (≤128 raw bytes), `server` = the ServerID, `retryable` = false, `execution_state` = the frame's value (`"executed"`), `message` = the bounded 144-escaped-byte rune-safe prefix (`escapedJSONLength`/`escapedJSONRuneLength`, `result_handle.go:518-538`) of the first non-empty upstream text block, the fixed `"upstream tool error (no text content)"` when none — plus the wrap member `result` (the message text) when the served schema requires `result` or declares `x-fastmcp-wrap-result:true`. The real object is built at delivery and validated (`catalog.ValidateSchema`) against the served schema; on any validation failure the delivered object is the publication-validated `maxObject` (AD1) with the frame's `execution_state`. One rule, no other fallback: no S-less emission, no renderer conversion, no second fallback in this scope. The full upstream body stays in `content[]` verbatim; the upstream `structuredContent` is not merged (bridge object only). Non-repairable tools keep the r4 bytes (R3).
- **R2 (suppression).** At publication, when the `maxObject` fails `catalog.ValidateSchema` for any reachable `execution_state`, or the schema document fails `catalog.ValidateSchemaDocument`, or a required member lies outside the AD1 member set, the tool stops advertising `outputSchema`: `tools/list` omits it (via `sdkToolDescriptorWithVerdict`, AD4) and `describe_tool` omits `output_schema` (gated on the served descriptor's `OutputSchema` presence — one verdict source). Stored catalog definitions, digests, and `catalog_revision` are unchanged; suppression is a projection/descriptor concern only.
- **R3 (preservation).** (a) Tools without a repairable advertised schema keep the delivered r4 contract byte-for-byte: the `:81-91` upstream arm keeps `attributedUpstreamStructured` (`error_attribution.go:86-116`), `errorResultWithAttribution` (`:47-81`), and `outputSchemaContract` (`bounded_delivery.go:34-41`) byte-unchanged; the r4 pinned suite (`progressive_direct_execution_test.go:704 TestUpstreamErrorCarriesAttribution`) runs unmodified (its fixtures carry no `outputSchema`). (b) Success deliveries keep the r9 verbatim-or-absent contract; success `structuredContent` is never normalized or filled. (c) The delivery-internal failure returns (`bounded_delivery.go:52`, `:119`) and the three failure renderers are byte-unchanged in this scope.
- **R4 (declared non-goals — deferred to the follow-up issue; bytes unchanged):** invalid-arguments and dispatch-failure arms (`direct_execution.go:39`/`:47`/`:56` keep the r4 `errorResultWithAttribution` returns); `rejectPinnedCall` and the pre-dispatch arms (the `!ownerOK` site and its return, the post-switch failure block, the drain arm); outer `catalog_changed`/target-changed arms; delivery-internal failure returns; bounded failure frames and the maxObject renderer floor (a failure frame whose stored object exceeds a configured ceiling keeps current behavior); the describe interest-lane barrier beyond the AD4 gate; the `:305` served-name repair; any test-harness rework beyond the AC1/AC2 seams; caller-repository or upstream-server changes; `internal/config`, observe-vocabulary, paging-field, envelope-key, and retry-policy changes; multiplexed `call_tool` behavior (no advertised schema; the upstream error passes through `upstream_result` verbatim).
<!-- specdd:requirements:end -->

## 3. EVIDENCE AND UNCERTAINTY
VERIFIED this pass (read/grep against current bytes; design-cited anchors only):
- `direct_execution.go`: `:34` binding-derived attribution (`publishedToolName`, `server`); `:39`/`:47`/`:56` r4 rejection/dispatch returns (R4, untouched); `:82` `contributeOperation("tool_error")` on `upstream.IsError`; `:83` `attributedUpstreamStructured` call; `:86-91` result construction (`Content: upstream.Content` — the body already survives verbatim); `:94` `outputSchemaContract` build (the sole production caller).
- `tools.go`: `:356` the `boundDirectExecution{…}` literal — `projected projectedTool` is in scope there (the construction seam); `:685-686` the describe `output_schema` emission; `:414` the `rejectPinnedCall` return (untouched).
- `error_attribution.go`: `:47-81` `errorResultWithAttribution`; `:86` `attributedUpstreamStructured`; `:25` `boundedAttributionValue` (raw ≤ max bytes, control-byte rejection); `:9-15` the existing 128/128/256 width constants.
- `bounded_delivery.go`: `:24-28` `structuredContentContract`; `:34-41` `outputSchemaContract`; `:45`/`:49` delivery entries; `:52`/`:119` internal returns (untouched).
- `tool_metadata.go`: `:21` `sdkToolDescriptor`; `:31-33` unconditional `OutputSchema` forwarding.
- `projection.go`: `:44` `projectedTool`; `:64` `unionTool`; `:257` descriptor build; `:262-268` the `projection.byName[spec.name]` literal; `:497-503` staged union copy; `:743-749` union create literal; `:750-754` update branch.
- `internal/catalog/validate.go`: `:21` `ValidateSchema`; `:40` `ValidateSchemaDocument`. `result_handle.go:518-538` `escapedJSONLength`/`escapedJSONRuneLength` (consumed; outside the envelope).
- Tests: `progressive_direct_execution_test.go:61` `newDirectExecutionFixture` (recipe/returns unchanged), `:448` the upstream-error subtest, `:704` `TestUpstreamErrorCarriesAttribution`; `tool_metadata_test.go:36`/`:87`/`:170` descriptor pins; `tools_test.go:771-772`/`:1001` describe `output_schema` pins.
- Stored docker fixture `.omp/artifacts/token-eff05/schema-portainer_docker_proxy.json`: `output_schema` = `{"properties":{"result":{"type":"string"}},"required":["result"],"type":"object","x-fastmcp-wrap-result":true}`; no `additionalProperties:false`/`maxProperties` (additional members admitted). LIVE capture (2026-12-01, r35 evidence reused): every upstream Docker 403 delivers `isError:true` with `structuredContent` ABSENT and a text body — R1's primary class.

`[AUTO-DECISION]` (for the coordinator's decisions log): AD1-AD4 as stated in §4; the reachable `execution_state` set is narrowed to exactly `{"executed"}` because the only covered delivery in this scope is the upstream-error frame (consequence: schemas const-constraining other states advertise under r36; the follow-up issue extends the set when it covers more arms); `property_path` is not a member of the delivered or maximal object (no covered arm derives one; consequence: schemas requiring `property_path` are suppressed — fail-closed). ASSUMPTIONS `[INFERENCE]`: jsonschema-go ignores unknown `x-` keywords — the stored docker schema carries `x-fastmcp-wrap-result`; a contrary validator result on the AC1 fixture is a blocked-with-seam report, never a silent suppression; the served descriptor's `OutputSchema` equals `binding.Def.OutputSchema` outside the publication-handoff window (residual, un-AC'd). UNKNOWN: none decisive; no machine-readable blockers.

<!-- specdd:design:start -->
## 4. DESIGN
**AD1 — maxObject (publication-validated maximal failure object; r35 AD3 narrowed).** One deterministic object per tool definition, fixed fill, no sentinels: `code` = `"upstream_tool_error"`; `message` = the fixed in-package constant `maximalFailureMessage` with `escapedJSONLength(maximalFailureMessage) == 144`; `tool_name` = the served descriptor name via `boundedAttributionValue` (≤128 raw bytes); `server` = the ServerID (≤128); `retryable` = false; `execution_state` = the frame value (constructor takes the value; this scope passes `"executed"` — the reachable set's only member). Plus the wrap member `result` = the message text when the schema requires `result` or declares `x-fastmcp-wrap-result:true`. Member set exactly `{code, message, tool_name, server, retryable, execution_state}` (+`result` when wrap); no `property_path`.

**AD2 — verdict at publication, schema conformance only.** `computePublicationVerdict(schema json.RawMessage, servedName, serverID string) (maxObject map[string]any, wrapResult bool, repairable bool)`: `repairable` iff `catalog.ValidateSchemaDocument` passes on the schema, every required member is fillable from the AD1 member set, and the maxObject passes `catalog.ValidateSchema` for every reachable `execution_state` (exactly `{"executed"}` here). No config or ceiling access at the verdict site. The verdict is computed ONCE per publication and stored — never recomputed at delivery, describe, or tools/list.

**AD3 — delivery: real object or maxObject, one rule.** At `direct_execution.go:81-91`, when `upstream.IsError` and the stored contract says repairable: build the real object with the same member shapes at ≤ their maximum widths — `message` = the 144-escaped-byte rune-safe prefix of the first non-empty upstream text block (the full body stays in `content[]`), else the fixed no-text message; `retryable` = false; `execution_state` = `"executed"` written to the contract's carrier; the `result` wrap member as in AD1 — then marshal and run `catalog.ValidateSchema` against the contract's stored served schema; on any failure deliver the stored maxObject (carrier `"executed"`). Non-repairable ⇒ the byte-unchanged r4 `attributedUpstreamStructured` arm. Upstream members are never merged or mutated in place (deep copy; the original body survives in `content[]`).

**AD4 — suppression gate: two entry points, one verdict source.** `sdkToolDescriptor(name, def)` (`tool_metadata.go:21`) is UNCHANGED (the `:170 TestMetadataDescriptorCarriesOutputSchema` pin stays byte-unmodified). NEW `sdkToolDescriptorWithVerdict(name, def, repairable)`: builds via `sdkToolDescriptor`, then sets `descriptor.OutputSchema = nil` when `!repairable`; no recomputation, no additions. The verdict fields (`maxObject`, `wrapResult`, `repairable`) are stored on `projectedTool` (`:44`) and copied onto every `unionTool` at all three sites (`:497-503` staged copy, `:743-749` create literal, `:750-754` update branch), so `tools/list` (union descriptors) omits the schema for suppressed tools. The `describe_tool` gate (`tools.go:685-686`) emits `output_schema` only when the SERVED descriptor carries it: the union entry is resolved under a barrier-held critical section covering BOTH name candidates (the `session_exposure.go:92-97` precedent), the descriptor's `OutputSchema` presence copied into locals before `Unlock`, fail-closed omission when no served entry resolves. Catalog-only tools (no served union entry) are unchanged.

**Production touch list (all `internal/service`; no `internal/config`, no `result_handle.go`):**
1. `error_attribution.go`: add `maximalFailureMessage` (the 144 cap; the 128 bounds are reused from `:9-15`), `computePublicationVerdict` (AD2), `realFailureObject` (AD3). `errorResultWithAttribution` `:47-81`, `errorResult` `:83`, `attributedUpstreamStructured` `:86-116` byte-UNCHANGED.
2. `bounded_delivery.go`: `structuredContentContract` (`:24-28`) gains exactly `repairable bool`, `schema json.RawMessage`, `maxObject map[string]any`, `wrapResult bool`, `executionState string` (the per-delivery carrier); `outputSchemaContract` `:34-41` unchanged (cheap constructor; defaults false/empty); entries `:45`/`:49`, `:52`/`:119`, and the renderers unchanged.
3. `direct_execution.go`: `boundDirectExecution` gains `contract structuredContentContract`; the `:94` in-call build is REPLACED by the stored contract; the `:81-91` upstream arm routes through AD3; `:34` attribution unchanged.
4. `tool_metadata.go`: `sdkToolDescriptor` unchanged; new `sdkToolDescriptorWithVerdict` (AD4).
5. `projection.go`: compute the verdict ONCE at `:257` via `computePublicationVerdict` and call `sdkToolDescriptorWithVerdict(spec.name, binding.Def, repairable)`; carry the three fields on the `:262-268` literal and on `unionTool` with the three copy sites; nothing else changes (no stored-definition, digest, or `registryDelta` change).
6. `tools.go`: the `:356` literal gains `contract` derived from the resolved `projected` entry (repairable/schema/maxObject/wrapResult from the stored verdict; `server`/`tool` from the descriptor name/`ServerID`; `requiredProperties` as today); the `:685-686` gate per AD4. `rejectPinnedCall` `:414` and the `:303-354` failure arms untouched.

**Test seam (one):** `newSchemaAdvertisedDirectFixture(t, upstream *directExecutionUpstream, inputSchema, outputSchema json.RawMessage)` in `progressive_direct_execution_test.go` — the `newDirectExecutionFixture` (`:61`) recipe with `Discover` overridden to return a definition carrying the given schemas; same return tuple; `newDirectExecutionFixture` itself unchanged.
<!-- specdd:design:end -->

## 5. ACCEPTANCE CRITERIA
All oracles deterministic and offline; schema-conformance assertions marshal the delivered `structuredContent` and run `catalog.ValidateSchema(<served schema>, <delivered JSON>)`.

- **AC1 (R1; docker fixture).** `TestUpstreamErrorSchemaValidDelivery` (`progressive_direct_execution_test.go`, via the AD test seam with the stored docker `output_schema`): (a) upstream IsError result with a 403-style text body → delivered `IsError:true`; S validates against the docker schema; `code=="upstream_tool_error"` exactly; `tool_name`==served name; `server`==ServerID; `retryable==false`; `execution_state=="executed"`; `message` equals the computed ≤144-escaped-byte prefix of the body (`escapedJSONLength ≤ 144`); `result`==message text; `content[]`==the full upstream body verbatim; dispatch count 1; no retained leases. (b) maxObject fallback: schema variant const-constraining `message` to `maximalFailureMessage` (the real prefix fails the const) → delivered S == the stored maxObject exactly (message == `maximalFailureMessage`), still schema-valid, `execution_state=="executed"`, body still in `content[]`.
- **AC2 (R2; unrepairable ⇒ not advertised).** `TestUnrepairableOutputSchemaNotAdvertised` (`tool_metadata_test.go`, descriptor-level via `computePublicationVerdict` + `sdkToolDescriptorWithVerdict`; existing pins unmodified): (i) a schema whose required set leaves a member outside the AD1 member set → `repairable=false`, no `OutputSchema`; (ii) an unresolvable schema document → suppressed; (iii) a const-message schema whose const ≠ `maximalFailureMessage` → the maxObject itself fails ⇒ suppressed. Describe/tools-list oracle (`tools_test.go`): the same unrepairable definition yields `output_schema` absent from `describe_tool` and from `tools/list`; stored definition bytes, digest, and `catalog_revision` unchanged across republication.
- **AC3 (R3; preservation gate).** The named suites run unmodified and pass: `TestUpstreamErrorCarriesAttribution` (`progressive_direct_execution_test.go:704`), the r9 bounded success suites (`TestPagesConcatenateToOriginal`, `TestBoundedFramesStructuredContentSchemaCompatible`, `TestSubstitutionLogFields` — r35 anchors, bytes unchanged), the descriptor pins (`tool_metadata_test.go:36`/`:87`/`:170`), the describe pins (`tools_test.go:771-772`, `:1001`), plus `go test ./... -count=1` exit 0 as the full-suite gate. A success-path delivery of a repairable wrap tool is additionally asserted byte-identical to its pre-change S (no normalization, no fill).

<!-- specdd:tasks:start -->
## 6. TASK LEDGER
Decision log: `.omp/plans/execution-state.json` (the coordinator persists AD1-AD4, the owner authorizations, and the §3 AUTO-DECISION entries). Failed/blocked verification → machine-readable blocked report via `workflow-policy/execution-state.mjs`; success = every named command exits 0. Marked tasks blocked remain unsuccessful; no conversational checkpoint substitutes for a failing command.
- **T1 — upstream-error schema-valid delivery + publication suppression (single engineer task; owns production code and permanent tests through RED/GREEN).** Deps: none. Inputs: §3 evidence, AD1-AD4, the §4 touch list. Files: the six production files and three test files of §10's write set, and nothing else. Deliverables: the AD1-AD4 helpers and field additions; the AC1/AC2/AC3 test functions. RED: `go test ./internal/service/ -run 'TestUpstreamErrorSchemaValidDelivery|TestUnrepairableOutputSchemaNotAdvertised' -count=1` fails against current bytes (AC1(a): the delivered S lacks `code`; AC2(i): the descriptor still carries `OutputSchema`). GREEN: the same command exits 0 with the delivered members exactly as AD3. Allowed scope: §4 touch list only. Prohibited: every R4 site, `internal/config`, `result_handle.go`, `internal/observe`, `internal/core`, catalog storage, the `sdkToolDescriptor` body. ACs: AC1, AC2, AC3. Verification: `gofmt -l ./internal/... ./cmd/...` (empty output), `go vet ./...`, `go test ./... -count=1`. Blocked reporting: any of these failing after one self-repair, or an `x-`-keyword validator rejection on the docker schema (the §3 tripwire — report blocked-with-seam, do not silently suppress).
<!-- specdd:tasks:end -->

## 7. OBSERVABILITY
- Affected component: the direct-execution upstream-error delivery arm and the descriptor advertisement gate, `internal/service`. Implementing task: T1.
- Logging: the existing `observe.Logger` JSON pipeline unchanged — upstream-error frames already contribute `tool_error` (`direct_execution.go:82`) and emit `mcp_complete` at `outcome="error"`; no new events, fields, labels, or severity rules; no payload text, credentials, or attribution dumps in logs. The upstream's own error text/code survives on the wire in `content[]`.
- Loki: the existing bounded label set (`service`/`level` only) and `| json` field queries per `docs/logging-contract.md`; no label changes.
- Prometheus: no new metrics — EXCEPTION (reason: per-call warn volume and wire visibility already provide the operational signal; consequence: repair and maxObject-fallback frequency are not separately metered, reviewable via Loki only).
- Operations: no new alert/dashboard — EXCEPTION (reason: the change is a wire-shape correctness guarantee, not an incident-grade signal; consequence: operational review uses the existing `mcp_complete`/`outcome="error"` query joined by `operation_id`).
- Delivery/scrape: collector shipping and scraping are an EXTERNAL deployment dependency, declared not verified; no AC asserts them. AC1/AC2 prove the wire shapes offline. No unexplained absence.

## 8. RELEASE AND RECOVERY
- Single-service rollout; no migration; no config change; stored definitions, digests, and `catalog_revision` unchanged. One republication transition: suppressed tools drop their advertised `outputSchema` on the next projection (wire-visible in `tools/list`/`describe_tool`); upstream-error deliveries of repairable-schema tools change shape per AD3. No irreversible steps.
- Rollback: revert the commit; advertisement forwarding and r4 attribution-only deliveries return symmetrically; no data migration.

## 9. CRITIC HANDOFF
- The contract-at-construction seam (highest regression risk): verify the `:356` entry-derived contract reproduces the old `:94` values for every non-repairable tool (`server`/`tool` names, `requiredProperties`) so r4/r9 bytes are identical; a served-vs-binding name mismatch is the first thing to break the pinned suite.
- One verdict source: verify no site recomputes the verdict at delivery, describe, or tools/list; describe reads only the served descriptor's `OutputSchema` presence under the barrier, copied before `Unlock`, fail-closed on no entry.
- AC1(b) direction: the const-message fixture must make the REAL object fail validation and the maxObject pass (const == `maximalFailureMessage`); an inverted fixture silently converts the fallback oracle into a suppression case.
- Reachable-set narrowing: confirm no in-scope delivery can carry an `execution_state` other than `"executed"`; any additional state makes the AD2 `{"executed"}` verdict under-suppress — report it, do not patch silently.
- Preservation: `errorResultWithAttribution`/`attributedUpstreamStructured`/`outputSchemaContract` byte-unchanged; the r4 fixtures carry no `outputSchema` (if any do, the r4 pinned suite cannot stay byte-unmodified — report the seam).

<!-- specdd:envelope:start -->
## 10. ENVELOPE
One engineer task; this narrowed write set only — no runbook, no new production files.

```json
{
  "envelope": {
    "id": "env-failure-path-structured-content-r36",
    "root": "/home/opencode/projects/default/mcp-bridge",
    "allowedTaskIds": ["T1"],
    "readPaths": [
      ".scratch/failure-path-structured-content",
      ".omp/artifacts/failure-path-structured-content",
      ".omp/artifacts/token-eff05",
      "internal/service",
      "internal/core",
      "internal/config",
      "internal/catalog",
      "docs",
      "go.mod"
    ],
    "writePaths": [
      "internal/service/error_attribution.go",
      "internal/service/bounded_delivery.go",
      "internal/service/direct_execution.go",
      "internal/service/tool_metadata.go",
      "internal/service/projection.go",
      "internal/service/tools.go",
      "internal/service/progressive_direct_execution_test.go",
      "internal/service/tool_metadata_test.go",
      "internal/service/tools_test.go"
    ],
    "allowedEffects": ["read", "write", "test"],
    "forbiddenEffects": ["network", "publish", "deploy", "schedule", "credentials", "infrastructure"],
    "retryPolicy": {"maxAttempts": 2, "resetOn": ["owner-signal", "material-evidence"]}
  },
  "tasks": [
    {
      "id": "T1",
      "stage": "engineer",
      "blockedBy": [],
      "requires": [],
      "effects": {"kind": "write", "paths": ["internal/service/error_attribution.go", "internal/service/bounded_delivery.go", "internal/service/direct_execution.go", "internal/service/tool_metadata.go", "internal/service/projection.go", "internal/service/tools.go", "internal/service/progressive_direct_execution_test.go", "internal/service/tool_metadata_test.go", "internal/service/tools_test.go"]},
      "acceptanceIds": ["AC1", "AC2", "AC3"],
      "agentRoles": ["engineer"]
    }
  ]
}
```

- Allowed effects `read|write|test`; forbidden `network`, `publish`, `deploy`, `schedule`, `credentials`, `infrastructure`. `internal/config`, `result_handle.go`, `internal/observe`, `internal/core`, and catalog storage: read-only, outside the write set. Single-task ownership: T1 owns every write path; integration verification is coordinator-owned and read-only. No signature changes to `pinnedToolHandler`/`callPinnedTool` (the `:356` seam adds a struct field, not a parameter).
<!-- specdd:envelope:end -->
