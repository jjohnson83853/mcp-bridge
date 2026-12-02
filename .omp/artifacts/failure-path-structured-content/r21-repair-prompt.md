# Ready-to-dispatch planner repair — failure-path-structured-content r21

Status: NOT DISPATCHED. Blocked on review-budget/integration authorization after the r20 pair (CodeReviewer APPROVE, Critic REVISE).
Base: `.scratch/failure-path-structured-content/spec-r20.md` (sha256 7be07938…db91).
Scope: exactly the Critic's C1 and C2. Carry everything else byte-for-byte.

## C1 (MAJOR) — rejection coverage on the pre-`default:` arms
- The arms at `tools.go:314-333` (assembly nil :317, name mismatch :319, generation mismatch :321) reach `rejectPinnedCall` at `:354` without the union registration, because `registration := coordinator.union[toolName]` is assigned only inside `default:` (`:325`).
- Fix: hoist `registration := coordinator.union[toolName]` to immediately after the coordinator read (`:308`), before `:314`; give those arms the same contract selection as `default:` using `registration.target.serverID`/`.rawName` when `registration != nil`.
- `:305` (`!ownerOK`, pre-coordinator) remains `emptyContract()` and is the named pre-auth residual. State that explicitly; do not claim the union is consulted there.
- Add deterministic rejection tests: advertised repairable tool + each of the three pre-`default:` arms (assembly nil, name mismatch, generation mismatch) → attributed S satisfying the advertised schema (validator-checked), target-derived `tool_name`/`server`; plus the `:305` residual case with its empty-contract assertion.
- Update AD7/R5/AC7 text so "registration nil" is never equated with "lookup not performed".

## C2 (MAJOR) — observability contract
- Replace the Loki selector `{event="mcp_complete", outcome="error"}` with the existing bounded stream selector plus JSON field filtering per `docs/logging-contract.md:661-678` (fields are not labels).
- Correct ownership: `timestamp`/`environment`/`version` are collector-owned, not `observe.Entry`.
- Bind delivery/scrape verification to an AC/T evidence item, or declare the external dependency and the resulting unverified operational visibility explicitly. Do not claim shipping/scraping without evidence.

Return the COMPLETE r21 spec in `specification` and a short `handoff`. No file writes, no test-result claims.
