# Specification: modern-cache-scope (GH #186)

<!-- specdd:requirements:start -->
## REQUIREMENTS (§2)
- **R1 — No empty `cacheScope` on modern tools/list.** Trace the modern response serialization/defaulting path and prevent empty `cacheScope` values. A modern-protocol (`2026-07-28`) `tools/list` result MUST satisfy the modern schema: `cacheScope` is `private` or `public`, chosen according to authorization semantics (never `""`).
- **R2 — Private for auth-specific catalogs, TTL retained.** Auth-specific tool catalog responses emit `cacheScope: "private"`. `ttlMs` remains `0` (immediately stale) unless caching is deliberately configured; this change configures none.
- **R3 — Sibling audit.** Every other cacheable discovery/list result type reachable from this server is audited for the same zero-value serialization defect; any bridge-produced instance is fixed to the same invariant (valid non-empty enum, scope per authorization semantics), any SDK-produced instance is evidenced, not assumed.
- **R4 — Authenticated modern wire regression.** A deterministic test negotiates/discovers `2026-07-28` over authenticated HTTP, lists tools, and validates the actual emitted JSON against the modern schema requirements for `cacheScope`/`ttlMs` — not merely HTTP 200 or tool count.
- **R5 — Legacy compatibility.** Legacy handshake behavior keeps working, including successful `tools/list` after negotiating `2025-11-25`.
- **Ticket binding.** Ticket GH-186 / `[modern-cache-scope] 01`, staged-ticket digest sha256 `42cfbe1169bc0f8f4c1462b7ea29eb7e77e0520cc700ccb4ab14e5da38ef8dca`; spec AC1..AC5 retain ticket AC-1..AC-5 verbatim in obligation (see ticket-correspondence in ACCEPTANCE). The observed 14-tool count is reproduction evidence, not an AC.
- **Non-goals.** No client changes; no dependency change (go.mod/go.sum untouched); no caching redesign or TTL configuration; no new observability stack, metrics, or log events; no changes to tool projection, pagination, cursor, auth, or session semantics; no resources registered.
<!-- specdd:requirements:end -->

<!-- specdd:design:start -->
## DESIGN (§4)
Region order follows the canonical whitelist; section numbers map to the nine-section contract.

**Root cause (verified by source inspection, §3 EV2/EV3).** The bridge's receiving middleware short-circuits `tools/list`: `receivingMiddleware` (`internal/service/session_exposure.go:29-66`) returns `ownerToolListPage`'s result without calling `next`, and that producer (`:234-265`, return at `:264`) constructs `mcp.ListToolsResult{Tools, NextCursor}` with a zero embedded `mcp.Cacheable` — `ttlMs:0`, `cacheScope:""` (no `omitempty` on the SDK field). The SDK's defaulting (`Cacheable.normalize`, `go-sdk v1.8.0 mcp/protocol.go` lines 1158-1194; `resolveCacheable`, `go-sdk v1.8.0 mcp/server.go` lines 1114-1119) runs only inside the SDK's own list handlers (`listTools`/`listPrompts`/`listResources`/`listResourceTemplates`/`discover`/`readResource`), which the middleware never invokes for `tools/list`. Hence strict modern clients reject a healthy bridge while legacy clients ignore the field.

**AD1 — Fix at the sole bridge producer (primary, necessary).** `ownerToolListPage`'s returned `ListToolsResult` (`session_exposure.go:264`) carries an explicit embedded `Cacheable` with `TTLMs` 0 and `CacheScope "private"` (the catalog is per-session/per-token projected and the inbound edge authenticates every method, `inbound.go:141-143,466-477`; a public scope would license shared caching of an authorization-specific catalog). Setting `ServerOptions.SetCacheable` alone is **insufficient** and is not the fix: on this path `resolveCacheable` is never called.

**AD2 — Same invariant on the SDK-built path (defense in depth, bounded).** `NewMCPServer` (`internal/service/server.go:8-10`) gains a `SetCacheable` callback that, only when the request params are `*mcp.ListToolsParams`, sets `TTLMs` 0 and `CacheScope "private"`; other cacheable types are left untouched. Rationale: every `tools/list` this server can emit then satisfies R1/R2 regardless of producer branch, instead of inheriting the SDK's `public` default for an auth-gated catalog. Constraint (in `go-sdk v1.8.0 mcp/server.go` lines 1105-1119) — the callback runs with the server mutex held for SDK list handlers — it must only type-switch params and write the two fields, never call back into the server. Alternatives rejected: fixing only in middleware post-processing (duplicates the producer knowledge AD1 owns; the sole constructor is `:264`); upgrading/changing the SDK (unnecessary; the bypass is bridge-side).

**AD3 — Sibling audit (R3), six SDK cacheable result types.** (i) `ListToolsResult` — bridge-produced, fixed by AD1/AD2. (ii) `server/discover` (`DiscoverResult`) — SDK-built (`discover` handler calls `resolveCacheable`); capabilities/instructions are bridge-global, not per-token, so SDK-normalized `public`/`ttlMs 0` stands; wire-asserted in T1. (iii) `prompts/list` (`ListPromptsResult`) — SDK-built via the single global `PromptSurface` registry (`prompts.go:44-102`; one assembly published to one server, `cmd/mcp-bridge/serve.go:191-195`; no per-token selection), so SDK-normalized `public`/`ttlMs 0` is schema-valid and semantically acceptable; wire-asserted in T1. (iv) `resources/list`, (v) `resources/templates/list`, (vi) `resources/read` — the bridge registers no resources or templates (no `AddResource`/`AddResourceTemplate` anywhere in `internal/`,`cmd/`), so no bridge producer exists and the SDK handlers normalize if ever invoked; audit-recorded, no code change. If the audit finds any other bridge-constructed cacheable result bypassing `resolveCacheable`, T1 stops BLOCKED naming the exact path (no silent envelope widening).

**AD4 — Test-harness execution contract (R4/R5).** New file `internal/service/cache_scope_wire_test.go`, `package service` (so it can reuse same-package helpers; the existing `initialize_wire_test.go` seam is `service_test`, unauthenticated and surface-free — its SDK path would normalize `public` and cannot reproduce this defect). Schedule:
1. *Harness (fresh per subtest; a surface binds one server):* `NewRuntime()` + `runtime.Reload(progressiveTestConfig(t,"cache-scope"), progressiveTestDeps(&progressiveTestUpstream{}))` (helpers `progressive_projection_test.go:56,67`), `NewMCPServer()`, `progressiveToolSurface(t, runtime, server)` (`progressive_projection_test.go:85-97`), `surface.Published(assembly)` (publishes the publisher projection the stateless/no-session branch of `admitExposureRequest` requires, `session_exposure.go:94-110`), `NewInboundHandler(NewStreamableHandler(server, &mcp.StreamableHTTPOptions{Stateless:true}), [][32]byte{sha256.Sum256([]byte(token))}, InboundOptions{ToolSurface: surface})` behind `httptest.NewServer` — i.e. production wiring (`serve.go:186-213`) with stateless modern mode forced.
2. *Modern (RED→GREEN):* raw POST `/mcp` `server/discover` with `_meta.io.modelcontextprotocol/protocolVersion "2026-07-28"` and headers `Mcp-Protocol-Version: 2026-07-28`, `Mcp-Method: server/discover`, `Authorization: Bearer <token>` (payload pattern `initialize_wire_test.go:34-75`); assert 200 and supportedVersions contains `2026-07-28`. Then raw POST `tools/list` (same auth/protocol/method headers); strip an SSE `data:` prefix if present (`initialize_wire_test.go:174-219` pattern); decode the generic result object; assert `cacheScope == "private"` exactly, `ttlMs` present and `== 0`, `tools` a non-empty array. Pre-fix expected RED: `cacheScope=""` (ttlMs already 0).
3. *Auth negative:* the same `tools/list` without `Authorization` returns 401 (`inbound.go:466-477`), proving the authenticated path was exercised.
4. *Sibling wire audit:* modern `server/discover` result `cacheScope` non-empty in {public,private} (expected `public`), `ttlMs` 0; modern `prompts/list` `cacheScope` non-empty enum (expected `public`), `ttlMs` 0, `prompts` an array.
5. *Legacy (R5):* stateful handler (no `Stateless` option), same inbound+surface+token wiring; SDK client with the `progressiveDiscoveryAuthTransport` bearer pattern (`progressive_discovery_test.go:972-1001`) at protocol `2025-11-25`; assert negotiated version `2025-11-25` and `ListTools` succeeds non-empty.

**Compatibility/security/failure.** Legacy clients already tolerated `cacheScope:""`; emitting "private" is an ignored extra enum value to them and a required field to modern clients — no legacy behavior change (asserted by step 5). No token, payload, or catalog content is logged or added to any label. Failure behavior unchanged: exposure/session errors still return before any list result exists.

**W09E risk evidence (compact).** Lifecycle: producers = middleware page (fixed), SDK handlers (normalized); consumer = strict modern client; expiry explicit (`ttlMs 0`, no stale-cache transition). Shared state: none mutated — the fix writes two value fields on a per-request result; no inventory/write-order surface. Contract: R1-R5→AC1-AC5→T1 complete, no contradictions; counterexample considered — a surface-less `NewMCPServer` serving `tools/list` via the SDK would have emitted `public`, closed by AD2. Authority: write set is exactly three files; any fourth needed file is a BLOCKED seam report, not an edit. Observability: see §7 (exceptions with consequences). Repair closure: invariant is "every bridge-emitted `tools/list` carries private/0", checked on both producer branches (wire test exercises the middleware branch; AD2 covers the SDK branch) — fixture repair vs failure class distinguished by the AD2/AD3 audit.
<!-- specdd:design:end -->

<!-- specdd:tasks:start -->
## TASK LEDGER (§6)
Decision log: `.omp/plans/execution-state.json` (coordinator persists AD1-AD4 and §3 AUTO-DECISION entries). Success = every named command exits 0; a failed or blocked task is unsuccessful and is reported machine-readably via `workflow-policy/execution-state.mjs` — no conversational checkpoint substitutes. Review tasks CR1/CT1 are read-only planning reviews of this revision (candidate path bound by the coordinator at dispatch; read paths below are the evidence set). One engineer, T1, owns production code and the permanent test through RED/GREEN and review corrections.

- **CR1 (code-reviewer, research).** Objective: code-level review of r1 — producer/bypass mechanism, AD1/AD2 seams, harness fidelity, exact write set. Inputs: this spec, EV1-EV4. Files: read-only (projection paths). Deliverable: review observation bound to this candidate/revision. Validation: none run by planner; `spec-lint` advisory only.
- **CT1 (critic, research).** Objective: independent assessment of r1 — authorization semantics (private vs public per result type), audit completeness over the six cacheable types, RED falsifiability, observability exceptions. Inputs: this spec, EV1-EV4. Files: read-only. Deliverable: verdict-bearing observation; planner neither approves nor claims closure.
- **T1 (engineer, implementation).** Objective: implement AD1+AD2 and the AD4 wire test; record the AD3 audit outcome per result type in the task evidence. Deps: none in projection (review/stage gating is coordinator-owned). Inputs: §3 evidence, AD1-AD4. Expected files (exact write set): `internal/service/session_exposure.go` (AD1 at `:264` return only), `internal/service/server.go` (AD2 `SetCacheable` in `NewMCPServer` only), `internal/service/cache_scope_wire_test.go` (new, AD4). Allowed: those three files. Prohibited: go.mod/go.sum, SDK, auth/inbound/projection/prompts logic, any other file (discovered need ⇒ BLOCKED with exact path/reason). RED step: add the test first; run the modern subtest against unmodified production — expected deterministic failure `cacheScope="" want "private"` on an authenticated 200 response with non-empty tools (any other failure signature, e.g. "exposure unavailable", means harness infidelity: fix the harness publication, never weaken the assertion). Deliverable: AD1 then AD2 production changes + passing AD4 suite (modern, auth-negative, discover/prompts audit, legacy). ACs: AC1-AC5. Validation commands (all exit 0): `gofmt -l internal/service/session_exposure.go internal/service/server.go internal/service/cache_scope_wire_test.go` (no output); `go test ./internal/service/ -run TestCacheScope -count=1 -v`; `go test ./internal/service/ -count=1`; `go test ./internal/observe/ -count=1`; `go vet ./internal/service/`. Integration gate (coordinator, once): `go test ./... -count=1` including the ≥90% aggregate coverage floor (W06). Blocked conditions: RED unreachable as specified; a fourth production file required; audit finds another bridge cacheable constructor; any validation command non-zero after the bounded in-flight fix iterations.

```json
{
  "projectionVersion": 1,
  "requirements": [{"id": "R1"}, {"id": "R2"}, {"id": "R3"}, {"id": "R4"}, {"id": "R5"}],
  "acceptance": [
    {"id": "AC1", "requirementIds": ["R1"], "ownerTaskIds": ["T1"]},
    {"id": "AC2", "requirementIds": ["R2"], "ownerTaskIds": ["T1"]},
    {"id": "AC3", "requirementIds": ["R3"], "ownerTaskIds": ["T1"]},
    {"id": "AC4", "requirementIds": ["R4"], "ownerTaskIds": ["T1"]},
    {"id": "AC5", "requirementIds": ["R5"], "ownerTaskIds": ["T1"]}
  ],
  "tasks": [
    {"id": "CR1", "stage": "research", "status": "pending", "blockedBy": [], "effects": {"kind": "read", "paths": [".omp/artifacts/issue186/tickets/01-modern-cache-scope.md", ".omp/artifacts/issue186/refiner-assessment.md", "internal/service/session_exposure.go", "internal/service/server.go", "internal/service/initialize_wire_test.go"]}, "acceptanceIds": [], "evidenceIds": ["EV1", "EV2", "EV3", "EV4"], "agentRoles": ["code-reviewer"]},
    {"id": "CT1", "stage": "research", "status": "pending", "blockedBy": [], "effects": {"kind": "read", "paths": [".omp/artifacts/issue186/tickets/01-modern-cache-scope.md", ".omp/artifacts/issue186/refiner-assessment.md", "internal/service/session_exposure.go", "internal/service/server.go", "internal/service/prompts.go"]}, "acceptanceIds": [], "evidenceIds": ["EV1", "EV2", "EV3", "EV4"], "agentRoles": ["critic"]},
    {"id": "T1", "stage": "implementation", "status": "pending", "blockedBy": [], "effects": {"kind": "write", "paths": ["internal/service/session_exposure.go", "internal/service/server.go", "internal/service/cache_scope_wire_test.go"]}, "acceptanceIds": ["AC1", "AC2", "AC3", "AC4", "AC5"], "evidenceIds": ["EV1", "EV2", "EV3", "EV4"], "agentRoles": ["engineer"]}
  ]
}
```
<!-- specdd:tasks:end -->

<!-- specdd:envelope:start -->
## ENVELOPE
One engineer task (T1) plus two read-only reviewers (CR1/CT1); the three-file write set below is the whole envelope. Loopback `httptest` traffic inside `go test` is the only network effect. Forbidden effects are never granted by this spec.

```json
{
  "envelope": {
    "id": "env-modern-cache-scope-r1",
    "root": "/home/opencode/projects/default/mcp-bridge",
    "allowedTaskIds": ["CR1", "CT1", "T1"],
    "readPaths": [".omp/artifacts/issue186", "internal/service", "cmd/mcp-bridge/serve.go", "go.mod"],
    "writePaths": ["internal/service/session_exposure.go", "internal/service/server.go", "internal/service/cache_scope_wire_test.go"],
    "allowedEffects": ["read", "write", "test"],
    "forbiddenEffects": ["network", "publish", "deploy", "schedule", "credentials", "infrastructure"],
    "retryPolicy": {"maxAttempts": 2, "resetOn": ["owner-signal", "material-evidence"]}
  }
}
```
<!-- specdd:envelope:end -->

<!-- specdd:status:start -->
## STATUS (§1)
- Spec ID `modern-cache-scope`; candidate `modern-cache-scope-r2`; revision **r2** (r2 repair delta claiming design, status, and evidence; all other sections unchanged from r1); status DRAFT.
- Objective: make modern `2026-07-28` `tools/list` schema-valid (`cacheScope "private"`, `ttlMs 0`) on the authenticated bridge without making any authorization-specific catalog publicly cacheable, and prove it with an authenticated wire regression while legacy stays working.
- Ticket: GH-186 `[modern-cache-scope] 01`, staged digest sha256 `42cfbe1169bc0f8f4c1462b7ea29eb7e77e0520cc700ccb4ab14e5da38ef8dca`; issue snapshot `.omp/artifacts/issue186/issue.json` sha256 `8a7e972f0d8ca5b29ae39d14b993100653c05bb76ada31b3af06a119092c6d34`; refiner assessment `.omp/artifacts/issue186/refiner-assessment.md` sha256 `4c2642f582c9fcc377d69d13d4d15efd8b92d357f31688ebe908002321bac2a1`.
- Planning only: no files written, no tests run, no approval claimed. `spec-lint` has not been run on this text (coordinator runs it on the persisted bytes).
<!-- specdd:status:end -->

<!-- specdd:acceptance:start -->
## ACCEPTANCE CRITERIA (§5)
- **AC1 (R1).** Authenticated modern `tools/list` wire JSON carries `cacheScope` ∈ {`private`,`public`} — never `""` or absent. Verified by T1's modern subtest (raw emitted JSON, not SDK-decoded structs).
- **AC2 (R2).** That same emitted result has `cacheScope == "private"` exactly and `ttlMs == 0` present; no caching configuration added anywhere in the diff.
- **AC3 (R3).** T1's evidence enumerates all six cacheable result types with producer path and resulting scope; modern `discover` and `prompts/list` wire assertions show a non-empty enum with `ttlMs 0`; resources/templates/read recorded as having no bridge producer. Any additional bridge constructor found ⇒ T1 BLOCKED, AC3 unmet by assertion alone.
- **AC4 (R4).** `TestCacheScope…` modern subtest: authenticated discovery selects `2026-07-28`, authenticated `tools/list` returns 200, and the raw result passes the AC1/AC2 field assertions; unauthenticated twin returns 401. Pre-fix RED signature `cacheScope=""`; post-fix GREEN on the identical test.
- **AC5 (R5).** Legacy subtest negotiates `2025-11-25` over the authenticated stateful stack and lists tools successfully (non-empty); existing legacy suites in `internal/service` pass unmodified (`go test ./internal/service/ -count=1` exit 0).

<!-- specdd:ticket-correspondence:start -->
AC1 => 01-modern-cache-scope.md#AC-1 [R1]
AC2 => 01-modern-cache-scope.md#AC-2 [R2]
AC3 => 01-modern-cache-scope.md#AC-3 [R3]
AC4 => 01-modern-cache-scope.md#AC-4 [R4]
AC5 => 01-modern-cache-scope.md#AC-5 [R5]
<!-- specdd:ticket-correspondence:end -->
<!-- specdd:acceptance:end -->

<!-- specdd:evidence:start -->
## EVIDENCE AND UNCERTAINTY (§3)
**VERIFIED (this pass, read/grep against current bytes and the module cache).**
- **EV1 — Ticket/refiner.** Staged ticket `.omp/artifacts/issue186/tickets/01-modern-cache-scope.md` (AC-1..AC-5 as quoted in coordinator instructions); refiner assessment READY with R1-R5 equivalence mapping and the seam warning (stateful-only testing misses the modern response). Supplied reproduction (Hermes, authenticated Streamable HTTP, `2026-07-28`, HTTP 200, 14 tools, `ttlMs 0`, `cacheScope ""`; legacy `2025-11-25` works; offline `private` substitution passes) is ticket evidence, not re-executed here.
- **EV2 — Bridge producer path.** No `cacheScope`/`CacheScope` string exists in bridge Go (`internal/`,`cmd/` grep; only unrelated `TTLMs` assignments in upstream/serve peer tests). `NewMCPServer` (`server.go:8-10`) sets no `SetCacheable`. The middleware returns `ownerToolListPage` without `next` for `tools/list` (`session_exposure.go:29-66`); the sole manual `ListToolsResult` construction in production is `:264` with zero `Cacheable`. Production wiring always attaches the surface and authenticates (`serve.go:186-213`, stateless from `MCP_STATELESS` env).
- **EV3 — SDK v1.8.0 mechanism (go.mod:6).** `Cacheable{TTLMs,CacheScope}` with plain `json:"cacheScope"` tag and `normalize()` defaulting ""→"public" (in `go-sdk v1.8.0 mcp/protocol.go` lines 1158-1194); `resolveCacheable` (SetCacheable then normalize) is invoked only from SDK-built handlers (`go-sdk v1.8.0 mcp/server.go` lines 896, 958, 994, 1042, 1062, and 1086 for the calls, and lines 1114-1119 for the function itself), never on middleware-returned results. Six embedded-`Cacheable` result types: Discover, ListPrompts, ListResources, ListResourceTemplates, ListTools, ReadResource (in `go-sdk v1.8.0 mcp/protocol.go` starting at lines 1128, 1197, 1228, 1259, 1326, and 1592 respectively).
- **EV4 — Test seams.** `initialize_wire_test.go:18-75` (stateful downgrade), `:34-75`/`:174-219` (raw discover + SSE strip), `:143-172` (stateless discover advertises 2026-07-28) — unauthenticated, no surface. Faithful harness pieces: `progressiveToolSurface` (`progressive_projection_test.go:85`), `progressiveTestConfig/Deps` (`:56,67`), bearer transport (`progressive_discovery_test.go:972-1001`), inbound 401 (`inbound.go:466-477`), publisher-projection branch (`session_exposure.go:94-110`).

**[AUTO-DECISION] entries (coordinator persists to the decision log).** AD1 fix at `:264` not via `SetCacheable` alone — the bypass makes the callback unreachable on the failing path (consequence: two one-line seams, both tested). AD2 scope limited to `ListToolsParams` — prompts/discover catalogs are bridge-global, `public`+`ttlMs 0` is valid and intentional (consequence: if a future per-token prompts projection lands, AD2's type switch is the place to revisit). AD3 resources recorded inapplicable (no registrations) rather than adding dead wire cases. AD4 new same-package test file instead of extending the `service_test` seam (consequence: reuses internal helpers; the external seam remains for negotiation-only coverage).

**ASSUMPTIONS.** A1: production modern reproduction ran stateless (`MCP_STATELESS=true`) — the test forces `Stateless:true` explicitly, so the assumption cannot weaken the oracle. A2: legacy clients ignore unknown enum-valued fields (ticket differential supports this; AC5 asserts listing still succeeds).

**UNKNOWN (non-blocking, resolvable inside T1).** U1: exact `protected` header spelling on the modern `tools/list` request — AD4 prescribes `Mcp-Protocol-Version`/`Mcp-Method` per the existing raw patterns in EV4; if the SDK transport requires an additional header in stateless mode, T1 mirrors `discoverProtocolVersions` exactly and records it (harness detail, not a design gap). No correctness/security-critical fact is inaccessible; nothing is BLOCKED at planning.
<!-- specdd:evidence:end -->

<!-- specdd:observability:start -->
## OBSERVABILITY (§7)
Affected component: `internal/service` inbound `tools/list` serialization (T1). The change emits no new log events, fields, labels, or metrics; every checklist item is either explicitly unchanged or a justified exception.
- **Logging (unchanged).** Existing `observe.Logger` JSON pipeline and HTTP diagnostics (incl. `exposed_tools` contribution on successful `tools/list`, `session_exposure.go:52-58`, using `context.Background()` + `X-Mcp-Bridge-Internal-Request-Id` per the transport-context rule) are untouched; no payloads, tokens, or catalogs logged. Exception reason: a constant-value serialization fix needs no new signal. Consequence: none — existing `mcp_complete`/diagnostics already record the operation outcome.
- **Loki (unchanged/exception).** No new fields or labels; existing bounded label set and shipping path untouched. Reason: nothing new to ingest. Consequence: `cacheScope` value is not queryable in Loki — accepted, since the regression oracle is the AC4 wire test in CI, not log search.
- **Prometheus (unchanged/exception).** No new metrics, labels, or scrape changes; existing HTTP/metrics surface untouched (`go test ./internal/observe/ -count=1` in T1 validation guards the pipeline). Reason: request/error visibility already exists via diagnostics. Consequence: an empty-`cacheScope` regression pages nobody — mitigated by AC4 failing the suite before deploy.
- **Dashboards/alerts (exception).** None added or modified. Reason/consequence as above; adding an alert on a field no log/metric carries would require new instrumentation outside this ticket's envelope.
- **Verification tie-in.** Valid-JSON/schema failure visibility: AC4 (T1) — the pre-fix RED is itself the failure-visibility proof at the wire boundary. Log delivery/metric scraping: untouched pipelines, guarded by the observe package suite (T1). Alert/dashboard behavior: not applicable by the exceptions above, with consequences stated. Tracing/health: unchanged; no new spans or probes (existing `/livez` path untouched).
<!-- specdd:observability:end -->

<!-- specdd:release:start -->
## RELEASE AND RECOVERY (§8)
No schema, config, data, or dependency migration. Deploy = normal bridge rebuild/redeploy and restart via the existing operator process (outside T1's envelope); post-deploy smoke (operator-owned, not a T1 command): authenticated `server/discover` at `2026-07-28` then `tools/list` from a strict client succeeds. Rollback: revert the T1 commit (three files) or redeploy the prior binary; no irreversible steps, no state to unwind (`ttlMs` stays 0, nothing cached by the bridge).

Per-phase failure modes (T1): (1) RED does not reproduce (modern wire already `private`) ⇒ harness is not production-faithful — stop, capture the raw body, report BLOCKED; do not declare the defect absent. (2) RED fails with "exposure unavailable" ⇒ publisher projection missing in harness — fix the harness (`surface.Published`), never the assertion. (3) GREEN on modern but legacy subtest breaks ⇒ revert AD2 first, re-evaluate AD1's legacy emission, report if unresolved. (4) Package suite regressions ⇒ revert T1's production hunks; the new test file alone is harmless but is removed with the revert. (5) Audit discovers another bridge cacheable constructor ⇒ BLOCKED seam report with exact path; no silent widening.
<!-- specdd:release:end -->

<!-- specdd:critic:start -->
## CRITIC HANDOFF (§9)
Highest-risk assumptions/decisions for CT1 (and CR1 code targets):
1. **Bypass mechanism.** The claim that middleware-returned results skip `resolveCacheable` rests on SDK v1.8.0 source (EV3) plus bridge wiring (EV2). Review target: any other bridge path that returns cacheable results without `next` (AD3 audit is the control; T1 must enumerate, not sample).
2. **Harness fidelity.** Two `admitExposureRequest` branches exist (publisher for session-less/stateless, per-session otherwise; `session_exposure.go:94-110`); both funnel to `ownerToolListPage`, but the stateless test must publish the publisher projection or RED degenerates into "exposure unavailable". The legacy subtest exercises the session branch — confirm the pair covers the invariant, not one fixture.
3. **Scope judgements.** `private` for tools (per-token projection) vs `public` retained for discover/prompts (bridge-global, `ttlMs 0`). If prompts are deemed authorization-specific, AD3's conclusion — not AD1 — must change; evidence anchor is `prompts.go:44-102`.
4. **AD2 callback constraint.** SDK invokes `SetCacheable` with the server mutex held on SDK-built lists; the callback must stay a pure param type-switch (`go-sdk v1.8.0 mcp/server.go` lines 1105-1119).
5. **Envelope exactness.** Three write paths only; `cache_scope_wire_test.go` is new — confirm no existing helper file needs edits (all AD4 helpers cited in EV4 are same-package and pre-existing).
Missing coverage owned by design: resources/templates/read wire cases (no producer exists — audit-recorded, AC3); post-deploy strict-client smoke is operator-owned, not claimed as test evidence. No supplied review findings exist at bootstrap r1; there are no prior closures to preserve.
<!-- specdd:critic:end -->

<!-- specdd:ledger:start -->
## LEDGER
- History ledger: .omp/plans/spec-history/modern-cache-scope.jsonl
<!-- specdd:ledger:end -->
