# [discovery-enrichment] 06 — Cross-index upstream prompts into the same hybrid space
Type: task
Milestone: discovery-enrichment
Parent: #135
Blocked by: #16 (CLOSED — landed d0d6c7ca)

A workflow query (e.g. "zfs scrub", "lease template") surfaces matching upstream prompts alongside tools, allowing the client to fetch the prepared procedure with `prompts/get` rather than reconstructing it from tool descriptions.

## Acceptance anchors
- AC-1: Prompt definitions are indexed with name, description, and argument names/descriptions, and are returned by `search_tools` with `kind: "prompt"` plus owning server and prompt name.
- AC-2: Prompt documents and vectors follow the same versioned content identity as tools: a changed prompt re-embeds, a removed prompt loses its vector, and unchanged prompts keep theirs across restarts.
- AC-3: Prompt catalog refresh updates the search snapshot exactly like tool refresh; a refresh failure leaves the last-known prompt entries rather than dropping them.
- AC-4: Only prompts a client can actually `prompts/get` are returned (disabled or unready servers excluded).
- AC-5: Tie-breaking between a prompt and a tool of equal score is deterministic and documented.
- AC-6: Tests cover prompt-only matching, vector invalidation on prompt change, and unready-server exclusion.
