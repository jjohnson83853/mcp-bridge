## Code Review Summary

**Mode:** specification | **Pass:** initial | candidate `spec-r1.md` (r1 DRAFT) | 16 files | 8 issues (HIGH 1, MEDIUM 4, LOW 3)

### Issues

**[CR-1][HIGH][correctness/security] Principal is bound to the session-creating request**
Anchors: spec:24, AC13:151. Stateful sessions connect once with the creating request ctx (go-sdk `streamable.go:700-706`; `jsonrpc2/conn.go:565-573`); bridge default is stateful (`serve.go:212`). Stored claims are refreshed per request (`inbound.go:52-56,583-595,907-927`) but no seam reads them: a reduced-scope renewal leaves old grants effective at tools/prompts/discovery seams until reconnect, AC13's stored-principal clause fails, and T8's ctx-loss falsifier cannot detect stale-but-present claims.
Fix: resolve per-request principal from the inbound session record (`SessionClaims inbound.go:91`) via the SDK session id inbound sets (`inbound.go:583-600,807`) or request Extra; define the client<->SDK id mapping; make T8 assert post-renewal denial at discovery and call seams.

**[CR-2][MEDIUM][conformance] Tokenless admission is env-gated, unstated.** `serve.go:35,256` wire SessionAdmission only when `MCP_SESSION_ADMISSION_ENABLED=true` (default off); AC2:140/AC12:150/AC13:151 and T3/T8 assume it. Name the precondition; T8 must set it.

**[CR-3][MEDIUM][contract] AC7 contradicts the global pinned omission.** AC7:145 promises authorized callers' discovery unchanged; Design:59 removes pinned names from the single global search descriptor (`tools.go:224-234,251-254`; listing `session_exposure.go:235`). Amend AC7 or drop the auto-decision; ensure the flag also reaches `projection.go:352`.

**[CR-4][MEDIUM][observability] Middleware deny seam is ambiguous and unlogged.** Design:55 inspects only `projection.byName` (`session_exposure.go:44-46,100-160`) - exposure, not policy; policy denial for visible names already occurs at `tools.go:349-356`. State that projection misses stay invalidExposureRequest and require this deny path to emit the AC10/AC16 record+metric (`errorResultWithAttribution`, `error_attribution.go:205`, logs nothing).

**[CR-5][MEDIUM][compat] Unconditional duplicate-token rejection breaks AC5.** `config.go:415-470` today accepts two client refs resolving to one value; Design:44 rejects them unconditionally, failing legacy startup without `authorization` (AC5:143). Scope to grant-bearing entries/Enabled.

**[CR-6][MEDIUM][precision] Reload digest undefined.** AC15:153/Design:63 rely on a "canonical authorization digest" with no defined inputs (authorization only? grants/ids/ref names/hashes?). Undefined, a credential-value reload can half-apply without warn (tokens are generation-live, `serve.go:219-240`).

**[CR-7][LOW][oracle] AC12:150 says "issue+8h"; authDeadline is bind/renewal-relative** (`inbound.go:557,587,915`).

**[CR-8][LOW][discovery/contract] Design:57 filters post-ranking results** - specify `match_count`/`truncated` recompute (`tools.go:1344`) and that granted tools below top-K stay undiscoverable; Design:60 prompts denial should name the exact code/message pair. Evidence UNKNOWN(1) (:194) is stale: the ticket file exists with AC-1..AC-17.

### Positive Observations
Restart-only snapshot + reload warn matches owner req 10; anchors verified. Migration exclusion and #150/#56 amendments are explicit. Retained-handle exception is code-backed (`bounded_delivery.go:769`); secret posture sound (hashes only, overlap stage preserved).

### Review Limits
Read-only: no tests run. SDK behavior cites go-sdk v1.8.0 module source; runtime confirmation remains T8.

### Recommendation
REQUEST CHANGES
