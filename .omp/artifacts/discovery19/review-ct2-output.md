### Verdict
PASS

Spec ID: prompt-cross-index
Revision: r2
Findings by ID: C1, C2, C3

Reviewed `.omp/artifacts/discovery19/spec-r2.md` (supplied SHA-256 `bfd0049b…30be9`) against the ticket, repair packet, current CodeReviewer observation, and HEAD sources. Findings below are MINOR advisories, not blocking defects.

**C1 — Ordering terminology remains ambiguous. Confidence: HIGH.**  
Spec `:59,109` says “public/wire name” and illustrates semantic tool names. Production documents use hashed `Document.PublicName` (`internal/service/tools.go:688`); rendering separately derives semantic wire names (`tools.go:1828`). Consequence: an implementer could incorrectly change ordering to rendered names. Amendment: specify **stored `Document.PublicName` byte order** and label alpha__/zeta__ examples synthetic search-layer fixtures.

**C2 — Schema wrapper should be explicit. Confidence: HIGH.**  
Spec `:28`, “schema is marshaled properties object,” could mean a bare property map. Formatter requires a root `"properties"` member (`internal/search/search.go:436-441`); otherwise argument terms disappear. Amendment: pin `{"properties":{"arg":{"description":"..."}}}`. AC1 already provides the decisive behavioral oracle.

**C3 — Startup persistence claim is overstated. Confidence: HIGH.**  
Spec `:38` promises no stale vector in the “persisted snapshot” at startup, but ordinary startup does not save prompts (`internal/service/reload.go:944-945`). Consequence: disk may retain old-digest records until refresh, despite correctly filtered serving state. Amendment: say “assembly and any snapshot persisted by this build.” AC2 correctly distinguishes startup memory from refresh persistence.

**Independently verified repair closures**
- **PC-1:** Exact-digest seed filtering covers startup/non-startup before indexing/completion; AC2 and T2/T3 cover failed passes and re-embedding. Matches tool precedent in `storage/reconcile.go:141-150`; startup skips embedding (`service/reload.go:909-913`).
- **PC-2:** Manual deletion recovery matches strict decoding and overwrite refusal (`storage/store.go:84-136`).
- **PC-3:** Shared helper, snapshot exclusion, eligibility, T4 ownership and negative oracle address both publication gates (`service/prompts.go:104-133`) and server authorization (`:194-206`).
- **PC-4:** T3/AC3 explicitly extend `reload_test.go:735` to verify previous embeddings, not merely rows.
- **PC-5:** Byte-relative correction is sound; C1 remains advisory.
- **PC-6:** Validate/IndexPrompts rejection and UTF-8 oracle constrain identity injectivity; JSON-array identities remain disjoint from ASCII-server-prefixed tool identities.

**Coverage and limits:** Reviewed changed sections, R→AC→T mapping, retention/purge/failure paths, serialized generation acceptance, six-field prompt versus five-field tool rendering, resource/wire non-goals, rollback, and section 7’s justified observability exceptions. No new third-party dependency proposed. Static specification review only: no mutations, builds, tests, runtime proof, or independent digest computation. Closures concern specification obligations, not implemented behavior. No approvals invalidated; technical PASS does not authorize execution.