## Code Review Summary
**Mode/Pass:** Specification review, repair pass 1. Candidate `.omp/artifacts/discovery19/spec-r2.md` sha256 `bfd0049b...30be9`; ticket sha256 `5a8bbd11...e714846`; HEAD d0d6c7ca.

**Files Reviewed:** 3 candidate artifacts plus HEAD anchors in `internal/search`, `internal/service`, `internal/storage`, `internal/core`, `cmd/mcp-bridge`.

**Total Issues:** 3 (all LOW advisory)

### By Severity
- CRITICAL: 0
- HIGH: 0
- MEDIUM: 0
- LOW: 3

### Issues

[LOW][documentation-accuracy] Startup persistence wording overstates stale-vector removal
File: `.omp/artifacts/discovery19/spec-r2.md:38`
Confidence: HIGH
Issue: Says model change leaves "no stale vector in assembly or persisted snapshot" at startup. Assembly and `PromptEmbeddings()` are correctly filtered, but ordinary startup never calls `PersistPrompts` (`internal/service/reload.go:944`, `mode != buildStartup`); stale records remain in `prompts.json` until a refresh persists. Pending startup does persist the filtered set. AC2 correctly checks startup memory and refresh persistence.
Fix: Say "assembly and any snapshot persisted by this build" rather than implying startup rewrites disk.

[LOW][spec-contract] Prompt schema root wrapper not explicitly pinned
File: `.omp/artifacts/discovery19/spec-r2.md:28`
Confidence: HIGH
Issue: "schema is marshaled properties object" does not state the top-level JSON shape. `FormatIndexedText` requires root key `"properties"` (`internal/search/search.go:436-441`); marshaling a bare properties map would silently omit every argument name/description from indexed text and hash. AC1's oracle would catch this, but the exact rendering contract is under-specified.
Fix: Pin exact root, e.g. `{"properties":{name:{"description":...}}}` with no top-level `type`/`required` keys.

[LOW][documentation-accuracy] Tie-break wording still assumes semantic tool names in the ordering key
File: `.omp/artifacts/discovery19/spec-r2.md:10,59,109`
Confidence: HIGH
Issue: Refers to "public/wire name" and says order against a "semantic server__raw tool name" can fall before or after a `p_` prompt. Production tool documents always store `Document.PublicName = core.PublicName` (`t_` hash: `internal/service/tools.go:688`, `internal/core/core.go:101`); semantic `server__raw` is only the rendered wire name (`internal/service/tools.go:1720`). Thus every production equal-score prompt/tool tie orders `p_` before `t_`; semantic `alpha__`/`zeta__` cases are synthetic search-layer strings only. Risk: implementer may misalign service ordering or expect an impossible service-level oracle.
Fix: Define the key strictly as stored `Document.PublicName`; keep semantic-name examples labeled synthetic.

### Closure Evidence
- **PC-1 CLOSED:** `currentPromptEmbeddings` exact-digest filter on seed both modes before `IndexPrompts`/completion/persist; startup-drop and refresh-reembed/failed-embedder oracles present (`spec-r2.md:37-43,106`). Reconcile correctly limited to tool snapshot precedent. Only advisory issue 1 remains.
- **PC-2 CLOSED:** Rollback manual `prompts.json` deletion matches `Store.LoadPrompts/SavePrompts` trust gate (`internal/storage/store.go:84-127`); strict decode rejects new fields; refresh refusal behavior stated.
- **PC-3 CLOSED:** `promptArgumentsPublishable` shared by both `Published` gates (`internal/service/prompts.go:104-133`), predicate condition (4), snapshot skip, T4 write set, and unpublishable oracle (`spec-r2.md:49-50,73,108`).
- **PC-4 CLOSED:** T3/AC3 extend `TestPersistPromptsFailureEmitsWarningAndRestoresPreviousPrompts` (`internal/service/reload_test.go:735`) to assert `PromptEmbeddings()` reverts exactly; pending abort unchanged.
- **PC-5 KEY CLOSED:** Score-desc then stored public name ascending at BM25/vector/fusion, no kind precedence; both-direction oracle; advisory issue 3 concerns wording only.
- **PC-6 CLOSED:** `utf8.ValidString(RawName)` in `PromptSnapshot.Validate` plus T1 rejection oracle (`spec-r2.md:36,70,106`); identity domain explicitly validated.

Identity disjointness verified (`PromptIdentity` JSON array starts `[`, tool identity starts lowercase server ID; `ServerIDPattern` `internal/catalog/schema.go:23`). Six-field prompt rendering, five-field tool preservation, retention semantics, counts, and no-resource/no-wire constraints are consistent with HEAD.

### Verification Limits
Read-only static inspection; no builds, tests, or runtime execution.

### Recommendation
APPROVE