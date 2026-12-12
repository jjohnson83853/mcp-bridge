Status: READY (refinement only; not approval).
Source: GH #186, https://github.com/jjohnson83853/mcp-bridge/issues/186; .omp/artifacts/issue186/issue.json; supplied SHA256 8a7e972f0d8ca5b29ae39d14b993100653c05bb76ada31b3af06a119092c6d34 (not independently hashed). Anchors below are issue-body headings/bullet ordinals; original bullets have no AC IDs.

Proposed rewritten request
Fix modern MCP discovery/list cache-scope serialization so strict clients accept the authenticated tool catalog without making authorization-specific results publicly cacheable.
R1. Trace the modern response serialization/defaulting path and prevent empty cacheScope values. Modern tools/list must satisfy its schema: cacheScope is private or public according to authorization semantics.
R2. Emit private for auth-specific tool catalog responses; retain ttlMs 0 unless caching is deliberately configured.
R3. Audit other cacheable discovery/list result types for the same zero-value serialization issue.
R4. Add an authenticated HTTP wire regression test: negotiate/discover 2026-07-28, list tools, and validate the actual emitted JSON with the modern schema—not merely HTTP 200 or tool count.
R5. Keep legacy handshake behavior working, including successful tools/list after negotiating 2025-11-25.

Bidirectional equivalence
Original Requested fix / acceptance bullet 1 <-> R1: same tracing/defaulting obligation and empty-value prevention. Expected paragraph <-> R1/R2: preserves permitted enum and authorization-based choice; auth-specific catalogs cannot become public.
Bullet 2 <-> R2: identical private scope and conditional zero-TTL contract; neither enables caching nor forbids deliberate configuration.
Bullet 3 <-> R3: identical audit population and defect class; neither tools-only narrowing nor general caching redesign.
Bullet 4 <-> R4: identical authentication, HTTP transport, modern discovery/list sequence, actual-wire schema validation, and excluded weak assertions.
Bullet 5 plus Verified differential legacy success <-> R5: preserves handshake compatibility and usable legacy listing; no new legacy protocol behavior.
Every rewritten clause maps above; no unmapped requirement or added observable contract. The observed 14-tool count is reproduction evidence, not a fixed catalog-size AC. Hermes/package versions and offline replacement are diagnostic evidence, not requirements to change clients or dependencies. Upstream invocation is unnecessary to reproduce, not a newly forbidden operation. Omitted credentials/topology remain omitted.

Sizing/dependencies
One coherent response-schema repair plus bounded sibling-type audit and wire/legacy checks. #93/#153 are related antecedents, not declared blockers. Existing wire seam: internal/service/initialize_wire_test.go:145-219 covers stateless modern discovery and legacy versions; :18-75 covers stateful downgrade. Risk: testing only stateful mode would miss the modern response. Exact authenticated harness/schema validator selection belongs to planner design; the required seam is already explicit in R4. Audit breadth is bounded by cacheable discovery/list types and this defect, not all caching. Neither warrants an owner split decision.
Unresolved scope facts: none. Runtime behavior, schema-validator availability and sibling audit findings remain unverified implementation evidence; no checks run, edits, dispatch or approval claimed.
