Status: READY for refinement; implementation remains blocked by OPEN #16.
Source: jjohnson83853/mcp-bridge#19, updated 2026-11-26T14:30:28Z; body’s six checkboxes, in order, are AC-1–AC-6. Parent #135 is only a ticket index, not additional acceptance criteria.
Decision: (a) proceed unchanged, sequenced after #16 closes. Its AC4 already owns the kind field and backward-compatible result shape; folding that work into #19 would duplicate ownership. #14 CLOSED; delivery comment identifies main b30c3222c43796d95a7d4bbe88e4eab33f787b64 as the content-identity substrate.

Sizing: one coherent prompt-discovery lifecycle, spanning search, publication and durable vectors. Existing seams: internal/service/index.go:9-35 separates definition/content identity; prompts.go:85-145 publishes definitions and :163-213 checks retrieval/authorization; prompts_edge_test.go:15-68 covers persisted last-known prompts during outages. These are source observations, not executed tests. Risks: retaining outage entries must not expose unready/unauthorized prompts; prompt/tool identities must not collide; refresh and vector invalidation must agree. No new irreversible external effect is requested.

## Staged ticket
# [discovery-enrichment] 06 — Cross-index upstream prompts into the same hybrid space
Type: task
Milestone: discovery-enrichment
Parent: #135
Blocked by: #16

A workflow query (e.g. “zfs scrub”, “lease template”) surfaces matching upstream prompts alongside tools, allowing the client to fetch the prepared procedure with `prompts/get` rather than reconstructing it from tool descriptions.

## Acceptance anchors
- AC-1: Prompt definitions are indexed with name, description, and argument names/descriptions, and are returned by `search_tools` with `kind: "prompt"` plus owning server and prompt name.
- AC-2: Prompt documents and vectors follow the same versioned content identity as tools: a changed prompt re-embeds, a removed prompt loses its vector, and unchanged prompts keep theirs across restarts.
- AC-3: Prompt catalog refresh updates the search snapshot exactly like tool refresh; a refresh failure leaves the last-known prompt entries rather than dropping them.
- AC-4: Only prompts a client can actually `prompts/get` are returned (disabled or unready servers excluded).
- AC-5: Tie-breaking between a prompt and a tool of equal score is deterministic and documented.
- AC-6: Tests cover prompt-only matching, vector invalidation on prompt change, and unready-server exclusion.

## Equivalence (bidirectional)
Original goal ↔ staged goal: same workflow discovery/retrieval outcome.
Original checkboxes 1–6 ↔ AC-1–AC-6 respectively: verbatim; fields, identity/restart/removal behavior, refresh failure, eligibility boundary, ordering and test obligations neither weakened nor strengthened.
Original dependency/parent ↔ staged metadata: unchanged. No explicit non-goals were supplied; no filters, resources or optional extras added.

Acceptance digest inputs: UTF-8, LF, ordered six `- AC-n:` lines above, joined by LF with one terminal LF. No computed digest claimed.
Unresolved design: planner selects/document equal-score key and maps prompt eligibility to existing retrieval authorization and #16 filter semantics. No owner scope decision needed; #16 delivery remains a hard prerequisite.