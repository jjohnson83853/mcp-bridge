## Code Review Summary

**Subject mode:** specification · **Pass:** initial · **Candidate:** `bounded-result-schema-compat-r3` (revision r3, author planner) · **Reviewed input:** `.scratch/bounded-result-schema-compat/spec-r3.md` (sha256 `8fc72b50…64cc`), ticket `01-bounded-structured-content-schema-compat.md`, `.omp/artifacts/ticket174/{owner-cause-comment,evidence}.md`.
**Diagnostics:** Read-only source inspection only (no build/test run — not authorized in this lane). Source anchors verified live; go-sdk `CallToolResult.Meta` confirmed at `go-sdk@v1.8.0/mcp/protocol.go:266-270`.

**Files Reviewed:** 12 (spec, ticket, 2 evidence files, 9 source files)
**Total Issues:** 9

### By Severity
- CRITICAL: 0
- HIGH: 0
- MEDIUM: 4
- LOW: 5

### Issues

[CR3-01][contract-contradiction] AD5's contract-derivation target is wrong for the multiplexed built-in `call_tool`
File: `.scratch/bounded-result-schema-compat/spec-r3.md:74` (AD5); anchor `internal/service/tools.go:1119-1136` (`callTool`), `internal/service/direct_execution.go:87-92`
Confidence: HIGH
Issue: AD5 derives the contract `{server, tool, requiredProperties}` from "the resolved binding's `def.OutputSchema`". At `tools.go:1131/1134/1136` the in-scope `binding` is the **inner proxied tool** (line 1126 passes `binding.ServerID/RawName`), which advertises an outputSchema, while the delivered frame's `structuredContent` is the bridge's own outer `call_tool` payload (`tools.go:1122`, README:533-546) and the advertised tool is the schema-less built-in. R4 keys on "the tool's advertised `outputSchema`" (none) ⇒ no event. A call-site derivation from the in-scope binding therefore emits a spurious `structured_content_substituted` warn on **every** over-ceiling multiplexed call. AD5's "derived inside the bounded entry" cannot see the advertised tool, and its "empty requiredProperties … e.g. built-ins" holds only if the engineer pins empty *explicitly here* — the trap is not called out.
Fix: State that the contract is derived from the **advertised/published tool the client invoked**, not the resolved inner binding; enumerate each call site with its contract source (`search_tools`/`describe_tool`/`expose_tools`/`call_tool` → empty; only `direct_execution.go:87-92` uses the binding's schema). Keep AC2's "no entry for a schema-less built-in frame" and add a proxied-vs-builtin call-site oracle.

[CR3-02][contract-contradiction] Projection-**applied** results are outside AD1's omission predicate and violate R1's verbatim/absent rule
File: `spec-r3.md:56` (AD1 clause iii), `:37` (R1(a)); anchor `internal/service/direct_execution.go:113-137`, `internal/service/field_projection_surface_test.go:330-331,483-490`
Confidence: HIGH
Issue: Clause (iii) omits only decisions disclosing `projectionReasonStructuredContentNotMirrorable` — a **rejection** reason (`tools.go:1651/1658`). It does not classify an **applied** projection (`Applied=true`), where `applyDirectProjection` rewrites `result.StructuredContent` into the bridge's projection disclosure object or a map carrying the injected `mcp_bridge_projection` member (`direct_execution.go:128,136`). On a bounded frame the design captures that value and includes it verbatim, so the delivered `structuredContent` is neither the upstream object nor absent — violating R1(a) and R1's "adds no key absent from the upstream object", and lacking upstream required properties. §4/W09E claims root-invariant coverage "across … projected results (omission clause iii)", but clause (iii) does not cover applied projections.
Fix: Add an explicit AD1 clause for applied projections stating the chosen contract (include the projected object and document the schema-invariant waiver, or omit), align R1/R6 wording, and add an AC fixture for a projection-applied over-ceiling frame.

[CR3-03][contract-contradiction] AD1 clause (iii) omission contradicts R6 and the §1 owner obligation
File: `spec-r3.md:56` (AD1 iii) vs `:42` (R6) and `:9` (owner obligation)
Confidence: MEDIUM
Issue: `structured_content_not_mirrorable` is a projection rejection; the upstream object is unchanged and may satisfy the advertised schema and fit the budget. Clause (iii) omits it regardless, discarding available, schema-valid structured output. The predicate keys on projection *mirrorability*, not on *schema fit* — the invariant it serves — and R6 ("Where the upstream object is available and fits the frame budget, structured output is preserved verbatim") carries no mirrorability carve-out. The same is untrue of the §1 obligation ("preserved where the upstream object is available").
Fix: Key omission on schema-fit/budget (clause iv) rather than projection reason; if omission is intended, add the carve-out to R6 and state why a transformation-rejection reason establishes schema incompatibility (it does not).

[CR3-04][spec-completeness] R1 "every bounded frame … upstream verbatim or absent" is ill-posed for the five built-ins
File: `spec-r3.md:37` (R1); anchor `internal/service/tools.go:544,696,834,1122`, README:533-546
Confidence: HIGH
Issue: R1 governs "the upstream `structuredContent`" and bans bridge-injected keys, but the built-in handlers set `StructuredContent` to bridge-synthesized payloads — for `call_tool` the outer envelope `{server, tool_name, request_id, upstream_result, projection}`. AC1's assertion "no key absent from the upstream object" is undefined for these frames, and AC1's parenthetical treats the `call_tool` fixture's `projection` as "upstream-carried" though it is bridge-injected. Without a carve-out the central invariant is untestable/misleading for five of the tools it governs.
Fix: Scope R1 to frames whose advertised tool has an `outputSchema` (or to proxied upstream results); state built-ins pass their own payload through unchanged and are exempt from the "no injected key" clause; reword AC1 to test proxied frames only.

[CR3-05][spec-completeness] AD5 "a forgotten value is a compile error" overstates the guarantee
File: `spec-r3.md:74` (AD5), `:61` (design)
Confidence: HIGH
Issue: A required parameter catches *omission*, not a *wrong* value. Passing an empty `requiredProperties` for a proxied tool compiles and silently disables R4 for that tool — the failure AD5's rationale claims is impossible.
Fix: Soften AD5 ("omission is a compile error; a wrong value is caught only by AC2/AC8 fixtures per call site") and add a per-call-site oracle that the proxied path passes the binding's schema while built-ins pass empty.

[CR3-06][stale-statement] §1 ticket-mirror note is stale and internally inconsistent with §9
File: `spec-r3.md:8` (§1) vs `issues/01-…md:28-29` and `spec-r3.md:113` (§9 item)
Confidence: HIGH
Issue: §1 says the ticket's line reads "spec-r2: AC1…AC7" and "must be refreshed to AC1…AC8", but the ticket already reads "Specification AC ids (spec-r3): AC1…AC8". §9 states it *is* "refreshed … per §1" (past) while §1 says "must be refreshed" (future).
Fix: Record the ticket's actual current text (already refreshed) or drop the note; make §1 and §9 agree.

[CR3-07][stale-statement] §9 "no in-repo consumer reads the old `structuredContent` envelope" is inaccurate
File: `spec-r3.md:113` (§9 item 6); anchor `internal/service/field_projection_surface_test.go:483,490`, `internal/service/bounded_delivery_test.go:53`
Confidence: HIGH
Issue: In-repo *tests* read `preview/page.StructuredContent["projection"]` today. They are listed for update in T1, so the outcome is fine, but the blanket "none" is false and can mislead the migration check.
Fix: Restate as "no production in-repo consumer; the listed tests are migrated in T1".

### Open Questions (low-confidence findings — surfaced, not blocking)

[CR3-08][advisory-disposition] `shared-oracle` is not reproducible against r3
File: `spec-r3.md:60-70` (§5); rule at `/home/opencode/.omp/agent/workflow-policy/spec-lint-core.mjs:266-278`
Confidence: MEDIUM
Issue: The lint flags two ACs naming the same `Test*` function. r3 names eight distinct functions (`TestBoundedFramesStructuredContentSchemaCompatible`, `TestSubstitutionLogFields`, `TestBoundedFrameHardFailsOnlyWhenEmpty`, `TestPagesConcatenateToOriginal`, `TestDirectBoundaryFidelityUnchanged`, `TestBoundedPreviewDeliversUpstreamStructured`, `TestSubstitutionLogValidJSON`, `TestSubstitutionLogPassesVocabulary`) ⇒ **false positive** as supplied. Substantively, AC5's "AC1 assertions as the boundary cross-reference" reuses AC1's assertion helper, so oracle *code* is shared (not the lint's criterion).
Fix: none required; optionally let AC5 assert only differential behavior (8192 passes through / 8193 bounded) and leave schema assertions to AC1.

[CR3-09][observability] `missing_properties` length is unbounded
File: `spec-r3.md:56` (AD1/R4), `:76` (AD6)
Confidence: MEDIUM
Issue: A schema with a large `required` list yields a large log field (no payload text, but no count/length cap).
Fix: Cap the array length in the validator (e.g. first N names) and document the truncation.

### Positive Observations
- R2's per-frame key sets exactly mirror today's renderers (`renderResultPreview:184-200`, `renderResultPage:203-226`, `renderDuplicateReference:145-166`, `terminalResult:282-292`) — a faithful relocation spec.
- R5's reachability re-derivation is accurate: `boundedResultPrefix` returns `""` only on the three cited branches (`bounded_delivery.go:344-356`) and `commit.handle==""` requires retention failure.
- AD5's removal of the nil-contract default is sound; F6 closure independently verified — `deliverBoundedResult` (`bounded_delivery.go:20`) has **no** production caller (tests only; the production entry is `boundedCallToolResultWithIdentity`).
- AD6/AC8 vocabulary feasibility is verified against live code: closed `eventMessage` switch (`log.go:350-380`), default-false `addEnvelopeFields` whitelist (`envelope.go:259-508`), `EnvelopeFieldNames()` (`envelope.go:720-753`), and the byte-compare/event-count pins (`cmd/mcp-bridge/logging_contract_test.go:116-117,796`); `server` (`Entry.Server`, `log.go:21`) and `tool` (`envelope.go:317`) are both available.
- `stale-citation` is REAL and honestly labeled: `CallToolResult.Meta` exists at module-cache `go-sdk@v1.8.0/mcp/protocol.go:266-270`, not under the repo root.
- The AD1 fit rule uses pinned maximum widths (`previewSizingMetadata`/`pageSizingMetadata` pin `total_bytes=MaxUint64`, `page=resultPageMaxWidth`), so inclusion never depends on actual digit widths; conservative over-omission near the boundary is intended.

### Closure Evidence (prior r2 findings F1–F7)
Independently verified closed: **F1** (vocabulary extension made explicit via AD6/AC8), **F2** (R1 rescoped to "no key absent from the upstream object"), **F3** (AD1 predicate split), **F4** (R5/AC3 re-derived — unreachable fixture corrected), **F6** (nil-default wrapper withdrawn; call-graph confirms no production caller). **F5/F7** dispositions plausible on the corrected citations. None reopened.

### Recommendation
REQUEST CHANGES

REQUEST CHANGES

(The four MEDIUM findings are evidence-backed contract issues: CR3-01 and CR3-02 are reachable-behavior contradictions with concrete source anchors, and CR3-04 leaves R1's central assertion undefined for five governed tools. CR3-03 is a genuine R6/owner-obligation conflict whose predicate keys on the wrong property. No CRITICAL/HIGH criterion is met, but these must be resolved before implementation.)