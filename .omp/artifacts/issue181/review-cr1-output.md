## Code Review Summary

Mode: **specification**, pass: **initial**. Candidate `oauth-groups-claim-r1` r1 (`.omp/artifacts/issue181/spec-r1.md`, claimed sha256 `75d648e3…`). Mode reported per constraint; T1 is unimplemented by design.

**Files Reviewed:** 11 (spec, ticket, refiner; `claims.go`, `config.go`, `middleware.go` ranges, `claims_test.go`, `config_test.go`, `middleware_test.go` ranges, `policy.go`, `policy_test.go`, README)

**Total Issues:** 6 (MEDIUM 3, LOW 3)

### Issues

[1][MEDIUM][statement-contradiction] AD5 scope/scp guard contradicts R3/AC3
File: `.omp/artifacts/issue181/spec-r1.md:29` vs `:7`, `:91`
Confidence: HIGH
Issue: R3/AC3 say a custom name reads only that claim; AD5 makes effective name `scope`/`scp` return nil unread. Concrete: `POCKET_ID_GROUPS_CLAIM=scope`, token `scope="read write"` → AD5 nil, R3 `[read,write]`. The blacklist is also unticketed (C2/AC-3 authorize configurability, not name rejection).
Fix: amend R3/AC3 with the fail-closed carve-out, or drop AD5.

[2][MEDIUM][ac-not-falsifiable] AC5 admission clause has no oracle
File: `spec-r1.md:93` vs `:46`; §7 tie at `:119-125`
Confidence: HIGH
Issue: AC5 claims "valid-scope token still reaches handler in middleware test", but `TestMiddlewarePopulatesGroups` is specified with only a well-formed and an absent group claim. Malformed-group admission/`HTTPDecision` neutrality is only covered at parser level (`TestParseGroups`). §7 reuses the missing tie.
Fix: add a valid-scope/expiry token carrying `42` or `[]any{"ops",42}` to `TestMiddlewarePopulatesGroups` asserting handler reached and `Groups == nil`; or reduce AC5 to parser-only.

[3][MEDIUM][statement-contradiction] AC8 evidence kind incompatible with projection
File: `spec-r1.md:96` vs acceptance projection (`AC8 method "test"`, `requiredEvidenceKinds ["test"]`)
Confidence: HIGH
Issue: AC8 states "README diff review … no test command (docs)", while completion requires test-kind evidence (`E_ACCEPTANCE_UNSATISFIED` otherwise); no test observes README prose.
Fix: set AC8 `method`/kind to `inspection` with an explicit rubric (row present, three required prose points, no live-verification claim).

[4][LOW][stale-citation] Line anchors off; one instruction lands wrong
File: `internal/auth/middleware.go` (spec `:102-129`), `internal/auth/config.go` (spec `:9-15`, `:18-24`, `:28-36`)
Confidence: HIGH
Issue: `parseScopes` ends at `middleware.go:126`, not `:129`; "insert after :129" splits the `kidTolerantKeyProvider` doc comment (`:128-133`, func `:134`). `fmt.Sprint` is `:118` (spec `:116-118`). `Config` is `:8-13`; const `:17-22`; `NewConfigFromEnv` `:27-34`. Claims literal `:449-459` (spec `:449-462`).
Fix: correct anchors; keep textual contexts.

[5][LOW][ledger-state-drift] Write set omits the required `slices` import
File: `spec-r1.md:42` vs `:30`; `claims.go:3-8`
Confidence: HIGH
Issue: AD6 mandates `slices.Contains`, but write set (b) only names the field and `HasGroup`; `claims.go` imports only context/time/jwx. Path-level projection is correct, so risk is low.
Fix: list the import line in (b).

[6][LOW][shared-oracle] AC1/2/4/5 share `TestParseGroups`
File: `spec-r1.md:89-93`
Confidence: MEDIUM
Issue: Rows differ, but test-name reuse defeats per-AC failure isolation.
Fix: name the distinct subtest row per AC.

### Open Questions (low-confidence, not blocking)
[MEDIUM] §7 exception is documented with reason/consequence and is acceptable; however, with no groups signal, U1 (ID-token-only IdP) stays operationally indistinguishable from malformed config. Advisory.
[LOW] `:44` "env unset → groups" is not expressible via `t.Setenv` (sets empty, not unset); `envOr` treats both identically. Use `os.Unsetenv` or drop the distinct case.

### Positive Observations
- Explicit refusal to copy `parseScopes`' `fmt.Sprint` coercion (`middleware.go:118`) — correct fail-closed posture for authorization-bearing data.
- Nil-only no-group representation with `== nil` oracles corrects the length-only weakness at `middleware_test.go:242-288`.
- Envelope (`:79`) equals §6/projection write paths; `parseScopes` (`:104-126`) and `scopeSatisfied` (`:472-489`) pinned byte-unchanged; `policy.go` untouched.
- Refiner C1–C8 all mapped; no dropped finding; U1 honestly deferred. No leak path: `Claims` consumers read only Subject/Issuer/ExpiresAt (`inbound.go:146,236,249,719`).

**Limits:** read-only, no hashing or shell tool, so supplied sha256 digests were not independently recomputed. HEAD `0034448` with `internal/auth` clean (only `.omp` artifacts modified), so anchors were measured at the bound revision. No build/tests run; specification pass, expected.

### Recommendation
REQUEST CHANGES