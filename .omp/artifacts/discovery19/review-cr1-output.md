## Code Review Summary

**Mode/Pass:** Specification review, initial pass. Candidate `.omp/artifacts/discovery19/spec-r1.md` sha256 `965d7efb...ecd5a` (r1); ticket sha256 `5a8bbd11...e714846`; refiner sha256 `f7b92f14...463b`. HEAD d0d6c7ca.
**Files Reviewed:** 3 candidate artifacts + 15 HEAD source anchors.
**Total Issues:** 5 (HIGH 1, MEDIUM 3, LOW 1)

### Issues

[HIGH][spec-contract] Model-identity change has no indexing-time drop or oracle
File: `.omp/artifacts/discovery19/spec-r1.md:38` (also `:44`, `:70`, `:122`)
ID: PC-1 | Confidence: HIGH
Issue: T3 seeds retained prompt embeddings and filters only by `promptsForServers`; T3 says startup carries loaded vectors unchanged, contradicting `:38` "drops retained prompt embeddings at indexing time (Reconcile precedent)". `Reconcile` (`internal/storage/reconcile.go:142-150`) operates on the tool snapshot and is never called on prompts. With embedder unavailable/failing or on startup, old-model prompt embeddings persist in the prompt snapshot; AC2's named oracles omit model-change coverage.
Fix: Specify explicit digest filtering of retained prompt embeddings before `IndexPrompts` (and on startup), remove the false `Reconcile` citation, and add a model-change drop/re-embed oracle to T3/T2 and AC2.

[MEDIUM][recovery-contract] Rollback recovery is not automatic
File: `.omp/artifacts/discovery19/spec-r1.md:177` (also `:188`)
ID: PC-2 | Confidence: HIGH
Issue: Old binary rejects new prompt-snapshot fields via `DisallowUnknownFields` (`internal/storage/store.go:131-136`), but its `SavePrompts` refuses to overwrite any file whose `LoadPrompts` is corrupt (`store.go:110-113`; pinned `store_test.go:653-654`, `store_edge_test.go:120-121`). Refresh can never rewrite the file; prompts stay absent until manual deletion.
Fix: Correct Release/Recovery to state manual deletion of `prompts.json` is required before refresh, or add a compatibility path (outside current write set) if automatic recovery is required.

[MEDIUM][eligibility-contract] Predicate admits prompts `prompts/get` cannot serve
File: `.omp/artifacts/discovery19/spec-r1.md:49` (also `:26`, `:9`, `:123`)
ID: PC-3 | Confidence: HIGH
Issue: The four-part predicate never validates prompt argument schema. `PromptSurface.Published` rejects prompts whose stored `Arguments` cannot unmarshal into `[]*mcp.PromptArgument` (`internal/service/prompts.go:104-112,129-133`), while `PromptSnapshot.Validate` accepts any valid JSON (`internal/storage/snapshot.go:146-148`) and spec `:26` keeps such rows indexed/searchable. Counterexample: `Arguments: {}` or `[{"name":5}]` is returned by search but unavailable via `prompts/get`/`prompts/list`.
Fix: Share the publication validity check with eligibility/indexing (add `prompts.go` to write set or mirror exact rules), and add an oracle proving unpublishable argument schemas are not returned.

[MEDIUM][test-contract] No oracle for ordinary-branch persist-error embedding revert
File: `.omp/artifacts/discovery19/spec-r1.md:44` (also `:70`, `:122`, `:197`)
ID: PC-4 | Confidence: HIGH
Issue: T3 requires the ordinary-branch revert to restore previous embeddings, but AC3 names only `TestPromptRefreshFailureRetainsLastKnownPrompts`; the existing `TestPersistPromptsFailureEmitsWarningAndRestoresPreviousPrompts` (`internal/service/reload_test.go:735-770`) asserts only prompt rows and is not named for extension; critic watchpoint `:197` names it as uncovered.
Fix: Add an explicit T3 oracle extending that test to assert `PromptEmbeddings()` also reverts to previous-generation vectors.

[LOW][documentation] Tie-break example is factually wrong
File: `.omp/artifacts/discovery19/spec-r1.md:58` (also `:154`)
ID: PC-5 | Confidence: HIGH
Issue: "`p_…` prompts ... follow semantic `server__raw` tools" is not true for all names; byte order places `p_...` after `alpha__...` and before `zeta__...` (and relative to `p...` depends on the next byte). The key itself (score desc, public-name asc) is correct and matches `internal/search/bm25.go:78`, `internal/search/search.go:990`.
Fix: Remove the blanket claim; keep the key and describe ordering as byte-wise relative to each tool name.

### Open Questions
[LOW] `PromptIdentity` JSON encoding maps invalid UTF-8 to U+FFFD; storage validation does not require `utf8.ValidString(RawName)` (`internal/storage/snapshot.go:139-151`), so "injective over pairs" holds only for valid UTF-8. Cross-kind collision is still impossible (first byte `[` vs `^[a-z]` server ID); suggest validating UTF-8 or documenting the domain.

### Positive Observations
- Cross-kind identity disjointness is sound; prompt snapshot fields are optional so old checksums/files decode unchanged.
- Four-part eligibility, cold-startup/outage retention, six-field prompt rendering, tool five-field preservation, and kind-aware eligibility call-site count (3) match HEAD shapes.
- Pinned fake/signature test edits are accurately identified.

### Verification Limits
Read-only source inspection; no builds/tests or runtime execution (planner also ran none). Existing pins outside named files and full-suite behavior were not executed.

### Recommendation
REQUEST CHANGES