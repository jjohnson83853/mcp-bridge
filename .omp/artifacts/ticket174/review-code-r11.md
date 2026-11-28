## Code Review Summary

**Subject mode:** specification · **Pass:** initial
**Candidate:** `bounded-result-schema-compat-r11` (rev r11, author planner). Inputs: `spec-r11.md`, ticket 01, `owner-cause-comment.md`, `evidence.md`, `review-code-r10.md`. Live anchors re-read: `internal/service/bounded_delivery.go:109-200`, `internal/observe/envelope.go:254-343`, go-sdk v1.8.0 `mcp/protocol.go`.
**Files Reviewed:** 1 spec (+5 supporting). **Issues:** 1 new LOW + 5 retained LOW advisories.

### r11-vs-r10 content-difference claim — VERIFIED TRUE
r11 differs from r10 only at `spec-r11.md:1` (`(r11, DRAFT)`) and `:6` (`revision r11`); byte-identical elsewhere (grep `r11` in r11 → `:1,:6` only; `r11` absent in r10; raw comparison of §1 `:6-11` and §2/§5 lines `:40-41,:74-75` identical). Limit: no shell, so the supplied r11 sha256 (`672810cb…`) was not recomputed; the long §3/§4/§6/§7 lines beyond the 768-char render prefix were compared via identical grep match-columns and rendered text, not byte-exhaustively.

### Stage 1 — spec compliance (VERIFIED)
Owner contract preserved verbatim: `structuredContent` upstream-verbatim-or-absent; envelope under `_meta["mcp-bridge/paging"]` (SDK `CallToolResult.Meta json:"_meta,omitempty"`, `protocol.go:269/287`); AC2=bridge log; AC1 out-of-repo; AC3=bridge guard; paging/retrieval/DIRECT fidelity preserved; SEP-2106 preserved where the upstream object is available. R1-R6→AC1-AC8→T1-T4 map complete; oracles distinct; no acceptance weakened. Stage-2 anchors: `duplicateResultPrefix` builds its own `measureResult` base and is called only from `renderDuplicateReference` (`bounded_delivery.go:120-200`) — CR9-01 site-6 premise holds; `frame_kind`/`missing_properties`/`omission_reason` absent from `internal/observe` today (grep: no matches), `tool` whitelisted (`envelope.go:317`), `server` at `:192`.

### Issues
**[LOW][statement-contradiction] CR11-01 — r11 label not propagated to §1 provenance**
File: `spec-r11.md:1,:6` vs `:9-11`. Conf: HIGH.
Issue: header/status say r11, but §1 still cites prior r9, "the complete r10 text" (`:10`), delta `revision:"r10"`/prior r9 (`:11`), and a ticket refresh target of spec-r10 (`:9`); the document disagrees on its own revision. Advisory (past round 2; LOW).
Fix: refresh §1 `:9-11` to r11/r10, or keep the r10 label — the re-cut changed only `:1/:6`.

### Retained advisories (r10 ledger, unchanged, still open)
**CR10-L1** [ticket-mirror-drift][LOW] `spec-r11.md:9` — note says the ticket carries `(spec-r9)`/refreshes to spec-r10; ticket `:32` now reads `(spec-r11)`. Fix: refresh the note.
**CR10-L2** [lifecycle-hazard][LOW] `spec-r11.md` R1/§4 vs `protocol.go:287` — omission must assign untyped nil `StructuredContent`; a typed-nil map marshals `"structuredContent":null` (owner-rejected Option 3). Fix: require untyped nil and assert JSON absence in AC1.
**CR10-L3** [maintainability][LOW] `spec-r11.md` §7/AD6 — the 64-byte per-name cap truncates on bytes, can split a rune. Fix: truncate on a rune boundary + AC8 fixture.
**CR10-L4** [observability][LOW] `spec-r11.md` §7 — a `frame_kind`-labeled counter is `*prometheus.CounterVec`, not `Counter`. Fix: pin the concrete type.
**CR10-L5** [verification][LOW][report-only] `spec-lint-core.mjs:41-57` — shared-oracle segmentation is blind here; independently TRUE that AC1-AC8 name distinct tests.

### Open Question (low-confidence)
[LOW conf] AD8/R4: a valid non-object upstream value is logged `omission_reason=upstream` although upstream succeeded. Optional documentation note; no behavior change.

### Positive Observations
Label-only re-cut independently confirmed; owner contract verbatim; rejected options 2/3 preserved; six-site sizing census (CR9-01) internally coherent.

### Recommendation
APPROVE