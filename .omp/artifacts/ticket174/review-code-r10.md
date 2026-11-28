## Code Review Summary

**Subject mode:** specification · **Pass:** initial
**Candidate:** `bounded-result-schema-compat-r10` (rev r10, author planner). Inputs: `spec-r10.md` (sha256 6d6e…aa5f), tracer ticket 01, `owner-cause-comment.md`, `evidence.md`; live anchors re-read: `internal/service/{bounded_delivery,direct_execution,tools,field_projection,result_measure}.go`, `internal/config/bounds.go`, `internal/observe/{log,envelope,metrics}.go`, `docs/logging-contract.md`, `README.md`, go-sdk v1.8.0 `mcp/protocol.go`, `spec-lint-core.mjs`.
**Total issues:** 0 CRITICAL/HIGH/MEDIUM · 5 LOW

### Stage 1 — spec compliance (VERIFIED)
Owner contract matched: upstream-shaped `structuredContent` (verbatim-or-absent); envelope under `_meta["mcp-bridge/paging"]` (SDK embedded `Meta json:"_meta,omitempty"`, protocol.go:267); AC2 = bridge log; AC1 excluded; AC3 = bridge guard. R1–R6→AC1–AC8→T1–T4 completes; each AC is observable and names a distinct `Test`. Anchors re-verified exactly: headroom `bounds.go:221`; ceilings :225-226; entries :229; code 512 :233; `errorResult {code,message,retryable,execution_state}` tools.go:1331-1340; five built-ins advertise **no** `OutputSchema` (tools.go:148-205); proxied accessor `binding.Def.OutputSchema` (tools.go:662) → §3 UNKNOWN resolvable. CR9-01…04 genuinely resolved.

### Issues
**[LOW][contradiction] §1 ticket-mirror note is stale**
File: `.scratch/bounded-result-schema-compat/spec-r10.md:9`
Conf: HIGH — §1 quotes the ticket block as `(spec-r9)` at :32-33 and prescribes a refresh to spec-r10, but the ticket already reads `**Specification AC ids (spec-r10):** AC1…AC8` at :32. Fix: correct the label/pending-refresh text.

**[LOW][lifecycle-hazard] omission path must assign untyped nil**
File: spec-r10 §4/R1 vs go-sdk protocol.go:283
Conf: MEDIUM — `StructuredContent any json:",omitempty"` drops only a nil *interface*; assigning a typed nil map marshals `"structuredContent":null` (owner-rejected Option 3). Fix: require `StructuredContent = nil` (untyped/helper) and assert absence at the wire/JSON level in AC1.

**[LOW][maintainability] `missing_properties` 64-byte cap truncates on bytes**
File: spec-r10 §7/AD6 (CR8-03)
Conf: MEDIUM — a multi-byte name can be split mid-rune. Fix: truncate on a rune boundary (or 64 runes) and pin an AC8(i) fixture.

**[LOW][observability] counter type wording**
File: spec-r10 §7
Conf: MEDIUM — a counter with a `frame_kind` label is `*prometheus.CounterVec`, not `Counter`. Fix: pin the concrete type so AC8's harness assertion matches.

**[LOW][verification] shared-oracle lint is blind here**
File: `/home/opencode/.omp/agent/workflow-policy/spec-lint-core.mjs:41-57`
Conf: HIGH — AC ids first appear in §1 (lines 6-12), so the lint segments AC blocks across §1–§5 and mis-attributes §5 test names; its oracle-distinctness check never evaluates the §5 oracles. Independently verified TRUE: AC1–AC8 name eight distinct `Test` functions (AC4/AC8 each declare two oracles of one criterion). Report only.

### Open Questions (low-confidence)
[MEDIUM] not-mirrorable attribution: spec-r10 §4/AD8. A `structured_content_not_mirrorable` map-mismatch frame is omitted+logged as `projection` (mutation via the `mcp_bridge_projection` extension, `direct_execution.go:125-139`); the non-object case as `upstream` (clause ii). Never delivered verbatim, so target-4 holds — but an operator sees `upstream` for a value the upstream returned successfully (a valid array). Conf LOW. Optional: document in the `omission_reason` table.

### Advisory findings (target 7)
- `stale-citation` — **FALSE POSITIVE** for r10: §3 cites the go-sdk anchor in labeled non-repo form with no `:NNN` suffix; lint check 5 requires `:digits`, so it cannot fire. All repo anchors resolve (incl. the r10 `bounds.go:221` correction).
- `shared-oracle` — **FALSE POSITIVE** (see LOW above).
- `ticket-mirror-drift` — **FALSE POSITIVE**: the ticket carries AC1…AC8 at :32.

### Target answers
1. Inclusion does **not** depend on actual digit widths for preview/terminal (pinned `MaxUint64`/`MaxUint32` in `previewSizingMetadata`/`pageSizingMetadata`/`terminalSizingMetadata`, `bounded_delivery.go:297-322`). `duplicateResultPrefix` measures with the caller's *actual* envelope map (:154-159), so its fit decision and text budget share one base → self-consistent and ≤ ceiling; the §4 site-6 "pinned, one place" prescription is conservative. No breach.
2. Call-site set is exactly `direct_execution.go:87/:90/:92` + `tools.go:544/:696/:834/:1131/:1134/:1136`. Built-ins must pass `emptyContract()`; AD5's typed constructors + required (non-nil) parameter make a wrong contract compile-visible/review-enforced, and AC2's "no entry for a schema-less built-in frame" oracles the negative.
3. Publisher path covered transitively: the renderers take only `entry`/`payload` (no owner param), so relocation is owner-agnostic; the under-ceiling publisher pass-through is untouched.
4. not-mirrorable: every variant is omitted+logged (clause ii or iii), never verbatim; omission keys on flag/shape, never on the reason string (CR3-03).
5. Wire break stated accurately (§8); no in-repo production consumer reads the old envelope location (`README.md:533` names only the multiplexed outer *reference object*; `retrieve_result` description tools.go:169 names no location).
6. §7 is complete and ties to AC2/AC7/AC8; low cardinality preserved (nit = LOW #4).

### Positive Observations
- Anchor hygiene: every production anchor re-read resolved exactly, including the r10 `:221`/`:225-226` headroom correction and `methods.go`-style spans.
- CR9-01…04 genuinely resolved; the collision carve-out + `Mutated`-flag keying are grounded in verified bytes (`direct_execution.go:114-139`; `projectionDecisionIsZero` `:109-111`).
- AC2's fixture matrix (omission, partial-omission delivering path, non-object, schema-less built-in negative, fit-omission) is thorough and distinct.

### Recommendation
APPROVE