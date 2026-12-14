Ticket: GH-181 / "Auth: surface an OAuth group claim on Claims and key per-tool policy on it" (prerequisite for #175)

Acceptance criteria (anchors for planner spec correspondence):
- AC-1: Claims.Groups populated from the configured group claim (default `groups`) for tokens carrying it in JSON-array form, with exact set equality in tests.
- AC-2: Claims.Groups populated for tokens carrying the configured group claim in string form, space-delimited and comma-delimited (including mixed separators), exact set equality in tests.
- AC-3: Claim name configurable by environment alongside POCKET_ID_*; unset/empty env yields default `groups`; custom name reads only that claim.
- AC-4: Token without the configured claim yields Groups == nil (not empty non-nil slice, never a wildcard/empty-string grant); HasGroup returns false for every name including "".
- AC-5: Malformed group claim values (non-string/non-array shapes, mixed-type arrays) neither panic nor grant any group; pinned semantics named in spec (no fmt.Sprint coercion of non-string members).
- AC-6: HasGroup(name) performs exact case-sensitive membership; no wildcard, prefix, or case-fold matching.
- AC-7: MCPRequiredScope and existing scope admission behavior unchanged; all pre-existing internal/auth tests pass unmodified.
- AC-8: README/docs record: absent groups fail closed in #175 policy layer; Pocket ID access-token emission must be verified before reliance, ID-token-only emission requires alternative transport (deferred to #175) instead of silently-empty Groups reliance.
