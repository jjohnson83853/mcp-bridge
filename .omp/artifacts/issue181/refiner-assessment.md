# GH #181 refinement assessment (issue-refiner, HEAD 003444802e)

Verdict: single ticket coherent; BLOCKED only on live IdP emission evidence (C6) which is an operational reliance fact, not code scope. Coordinator disposition: planner specs C6 as (a) configurable claim name + tolerant parser, (b) in-tree documentation of verification obligation + fail-closed absent semantics + fallback-transport deferral to #175, (c) live Pocket ID verification recorded as owner/operator non-goal/open question in spec evidence. No repo evidence of Pocket ID group emission found (grep at 003444802e).

Candidates C1-C8 (from refiner, mapped to ticket ACs):
- C1 Groups populated from configured claim (default `groups`): JSON array + space/comma-delimited string forms. Anchors claims.go:10-21, middleware.go:102-129,449-462.
- C2 Env override alongside POCKET_ID_* (proposal POCKET_ID_GROUPS_CLAIM), default when unset/empty. Anchors internal/auth/config.go:8-34, config_test.go:5-93.
- C3 MCPRequiredScope/SystemScope untouched (additive). Anchors middleware.go:429-440,467-479.
- C4 HasGroup(name) exact membership helper. Anchor claims.go:10-21.
- C5 Existing auth tests unchanged+green; new array/space-string/absent(nil not empty)/malformed(no panic, no grant) cases. Anchors middleware_test.go:242-288, claims_test.go:8-26.
- C6 Verify/record access-token emission; ID-token-only => record + alternative transport before reliance (deferred to #175; documented here).
- C7 Document absent-groups fail-closed for #175 policy. Anchor README.md:74-91.
- C8 Blocks #175 consumption contract retained; no #175 policy implementation here.

Planner to pin: env var spelling, malformed/mixed-array semantics (never fmt.Sprint nonstrings), delimiter equivalence + empty fields, HasGroup case sensitivity/no wildcard, empty-string claim result (nil vs empty).
