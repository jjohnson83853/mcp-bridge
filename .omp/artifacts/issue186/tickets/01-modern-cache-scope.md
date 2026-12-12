# [modern-cache-scope] 01 — Empty cacheScope in tools/list breaks strict modern MCP clients

Source: GitHub issue #186 (https://github.com/jjohnson83853/mcp-bridge/issues/186)
Type: task
Status: needs-triage

Modern MCP discovery succeeds, but the subsequent `tools/list` response contains `cacheScope: ""`. Strict MCP clients reject the response and register no bridge tools, even though the bridge is healthy and other clients may work.

Observed reproduction: Hermes native MCP client, authenticated Streamable HTTP, protocol `auto`, discovery selects `2026-07-28`, then `tools/list` returns HTTP 200, 14 tools, `ttlMs: 0`, `cacheScope: ""`. Client: `cacheScope Input should be 'private' or 'public'`.

Verified differential: modern `2026-07-28` fails schema validation; legacy `2025-11-25` lists all 14 tools; legacy Hermes protocol restores discovery; replacing only empty cacheScope with `private` in an offline copy passes modern wire-schema/SDK validation; no upstream invocation needed to reproduce.

Expected: valid modern-protocol result with cacheScope `private` or `public` chosen according to authorization semantics. Auth-specific results must not become publicly cacheable.

Related: #93 / #153 introduced downstream modern discovery and protocol negotiation.

## Acceptance anchors
- AC-1: Trace the modern response serialization/defaulting path and prevent empty cacheScope values. Modern tools/list must satisfy its schema: cacheScope is private or public according to authorization semantics.
- AC-2: Emit `private` for auth-specific tool catalog responses; retain ttlMs 0 unless caching is deliberately configured.
- AC-3: Audit other cacheable discovery/list result types for the same zero-value serialization issue.
- AC-4: Add an authenticated HTTP wire regression test: negotiate/discover 2026-07-28, list tools, and validate the actual emitted JSON with the modern schema (not merely HTTP 200 or tool count).
- AC-5: Keep legacy handshake behavior working, including successful tools/list after negotiating 2025-11-25.
