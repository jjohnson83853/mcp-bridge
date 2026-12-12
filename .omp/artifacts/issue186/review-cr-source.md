## Code Review Summary

**Subject mode:** specification · **Pass:** initial · **Candidate:** modern-cache-scope-r0 (artifact `.omp/artifacts/modern-cache-scope-spec-r2.md`, sha256 6d81d90c…cd5a) · **Revision:** r0 (state) / content r2.
**Files Reviewed:** 8 (spec + session_exposure.go, server.go, tools.go, projection.go, prompts.go, inbound.go, serve.go, initialize_wire_test.go, progressive_*_test.go, SDK protocol.go/server.go/shared.go/requests.go).
**Total Issues:** 4

### By Severity
- CRITICAL: 0
- HIGH: 0
- MEDIUM: 1
- LOW: 3

### Issues

[MEDIUM][verification-gap] AD2 closure asserted but never exercised
File: .omp/artifacts/modern-cache-scope-spec-r2.md §4 AD2, §5 AC3, §6 T1
ID: CR-AD2-01 · Confidence: HIGH
Issue: AD2 claims it closes the "surface-less SDK-built `tools/list` emits public" counterexample and R1 asserts "every bridge-emitted `tools/list`". No scheduled case drives the SDK list path: AD4 step 4 wire-asserts only `server/discover` and `prompts/list`, and the production path always short-circuits in middleware (`session_exposure.go:29-66`, `requiresExposure` returns true unconditionally for `tools/list`), so AD2 is unreachable from every tested case. The control is asserted, not evidenced. Consequence is limited: AC1–AC5 are all satisfied by the AD1 middleware branch, so this is non-blocking for the ticket.
Fix: add one case in the allowed new file (`cache_scope_wire_test.go`): `NewMCPServer()` + `AddTool`, raw `tools/list` over `NewStreamableHandler` (no surface), assert emitted `cacheScope=="private"`; or restate AD2 as unverified defense-in-depth and drop "closed".

[LOW][spec-identity] Candidate/revision labels disagree with the bound identity
File: spec §1 STATUS, §6 CR1/CT1, §9
ID: CR-ID-01 · Confidence: HIGH
Issue: §1 identifies "candidate `modern-cache-scope-r2`; revision **r2**"; §6/§9 describe "review of r1"; the dispatch binds candidate `modern-cache-scope-r0`, revision r0 (content r2). A reader cannot bind one canonical (candidateId, revision) from the artifact alone.
Fix: state one canonical pair and align §6 CR1/CT1 objective text.

[LOW][stale-anchor] SDK line citations drift from current bytes
File: spec §3 EV3
ID: CR-ANCHOR-01 · Confidence: HIGH
Issue: cited protocol.go types 1128/1197/1228/1259/1326/1592 vs actual 1131/1202/1233/1264/1331/1596; `resolveCacheable` cited 1114-1119 vs actual 1113-1119; call sites cited 896/958/994/1042/1062/1086 vs actual ~897/962/1003/1043/1063/1092. Mechanism and type set are correct; only anchors drift.
Fix: refresh anchors against the pinned module cache.

[LOW][status-inconsistency] Lint status contradiction
File: spec §1 STATUS
ID: CR-STATUS-01 · Confidence: HIGH
Issue: §1 says "`spec-lint` has not been run on this text"; the packet reports `spec-lint --strict` exit 0 on the r2 bytes.
Fix: reconcile §1 with the coordinator-run result.

### Positive Observations
- Root cause is source-accurate: sole manual producer `session_exposure.go:264` (`&mcp.ListToolsResult{Tools,NextCursor}`) carries zero `Cacheable`; SDK `normalize` (protocol.go:1178-1184, `json:"cacheScope"` no omitempty) runs only via `resolveCacheable` (server.go:1113-1119), invoked only from SDK handlers — middleware never calls `next` for `tools/list` (session_exposure.go:47-52). Verified.
- AD3 audit is complete and correct: exactly six `Cacheable`-embedding types (protocol.go:1131,1202,1233,1264,1331,1596), matching the SDK doc set ("server/discover, the four list methods, resources/read", server.go:177-183). Resource/template inapplicability verified — no `AddResource`/`AddResourceTemplate` in internal/ or cmd/.
- AD2 wording is implementable as written: `ListToolsRequest = ServerRequest[*ListToolsParams]` (requests.go:17) and `Request.GetParams()` (shared.go:608-614) makes "request params are `*mcp.ListToolsParams`" a valid comma-ok assertion; the mutex-held constraint matches server.go:1112.
- Write set of exactly three files is sufficient: all AD4 dependencies (`progressiveTestConfig/Deps/ToolSurface/Upstream`, `progressiveDiscoveryAuthTransport`, `Published`) are same-package and pre-existing; stateless publisher branch (`session_exposure.go:100-110`) is correctly fed by `Published`→`publisherOwner` (tools.go:263-276, projection.go:181); legacy stateful feasibility is proven by existing `progressive_discovery_test.go` inbound+token+epoch wiring.
- RED is falsifiable and correctly located: pre-fix `ownerToolListPage` emits `cacheScope:""`; §8 failure modes distinguish harness infidelity from assertion weakening.

### Review Limits
Read-only specification review; no build/test executed (none exists yet). Harness feasibility for the stateless raw `tools/list` without `initialize` and the exact protected-header set remain the spec's declared non-blocking U1 — a starting-point assumption, not a verified result.

### Recommendation
APPROVE