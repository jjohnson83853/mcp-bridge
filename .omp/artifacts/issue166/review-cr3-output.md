## Code Review Summary

**Mode/pass:** specification, repair. **Candidate:** repaired text at `.omp/artifacts/search-readonly-hint-r16-spec-r1.md` (sha256 64c0277d…, candidate-request-r17 input) = `.omp/artifacts/issue166/spec-r1.md` at inspected anchors. Packet naming the retained `…12218a47.md` as the candidate is a binding slip: that file is `delta-r16-completed.priorRevision` (pre-repair). Verified against HEAD working tree; 12 files inspected.

### By Severity
CRITICAL 0 · HIGH 1 · MEDIUM 0 · LOW 2

### Issues

[HIGH][ledger-state-drift — reopens CR2-F1] Effect sets still do not cover every test file T3/T4 landing breaks
File: `.omp/artifacts/search-readonly-hint-r16-spec-r1.md:45-47,73-75,84,105`
Confidence: HIGH
Issue: CR2-F1's disposition ("T3/T4 effects cover…"; envelope "named here in full") is refuted by HEAD:
1. T4 registration breaks `internal/service/tool_metadata_test.go:108,114` (exact five-builtin set + `len(got)!=5`). Only T5 owns it (:75); T4 (:74) does not, so T4's declared `go test ./internal/service/` (:46) fails.
2. T4 breaks four unowned `cmd/mcp-bridge` pins: `serve_hybrid_exposure_test.go:201-204` (`want 6`), `serve_hybrid_reload_test.go:217,225-226` (`want 6`, later counts), `serve_hybrid_progressive_reveal_lifecycle_test.go:276-283` (exact name map), `serve_hybrid_progressive_reveal_test.go:402-410,440-443` (`unexpected tool` on a sixth builtin). No `cmd/mcp-bridge` path exists in any task's effects (:68-82), so T5's `go test ./... -count=1` (:47) cannot pass inside the envelope.
3. T3's guidance clause breaks `cmd/mcp-bridge/serve_hybrid_metadata_test.go:149,449,453,456` (four exact search-description pins). Not in T3 effects (:73).
Consequence: T3/T4/T5 all stall or require writes outside authority; AC12's "exact-inventory pins" enumeration (:105) and the envelope completeness claim (:84) are false.
Fix: add `internal/service/tool_metadata_test.go` and the four `cmd/mcp-bridge` files to T4 (T3 gains `serve_hybrid_metadata_test.go`), or centralize all six-builtin/guidance fallout in one later task owning `cmd/mcp-bridge` + remaining service pins and drop T4's package-validation claim; restate AC12/envelope enumerations; add `./cmd/mcp-bridge/` to the relevant validate commands.

[LOW][stale-citation] Refiner-assessment digest stale
File: `…r16-spec-r1.md:12`
Confidence: HIGH
Issue: cites `refiner-assessment.md` sha256 `b4103f8b…`; the staged artifact bound by candidate-request-r17 is `017817cb…`.
Fix: refresh or drop the digest.

[LOW][statement-contradiction — F7 residue] T5 prose still claims T3-owned paging-golden work
File: `…r16-spec-r1.md:47`
Confidence: HIGH
Issue: T5's update list still instructs the `discovery_paging_test.go` search-golden edit (T3 executes it, :45) and re-lists T4-owned pin files as "remaining".
Fix: mark the golden "verify only, no edit" and note T4 already owns those pins.

### Closure evidence
- CR2-F2 CLOSED: R4 (:9) drops absent-pin-view-as-null, states fall-through; AC3 (:90) and AC9 (:102) add pinned-no-view source true/false cases.
- CR2-F3 CLOSED: R1 (:6), R3 (:8), AD5 (:28) qualify the sole capture-miss exception; AC1 (:94) asserts legacy `readOnlyHint:false` byte-for-byte plus next-epoch deletion.
- CR2-F4 CLOSED for the ticket: `d993269a…`, 3338 bytes, AC-1..AC-12 present; ticket AC-3 now config-gate wording (tickets/01:27).
- CR2-F5 CLOSED: core.Validate claim dropped (:9,:90,:124,:142); `internal/config/tool_metadata.go:135-141` requires `!!bool`, so YAML null is rejected; `internal/config/tool_metadata_test.go` exists and supports the T3 case (path in T3 effects).
- CR2-F6 CLOSED: AD5/AD6/AD7 defined (:28,:30,:32); every AD reference resolves.
- CR2-F1 NOT CLOSED (above).
- Projection `requires:[]`/`evidenceIds:[]` and all six receipt paths intact; envelope union ⊇ projection paths (sufficiency, not equality, is the defect).

### Positive Observations
- AD5 exception is threaded coherently through R1/R3/AD2/AC1/§9 without weakening the corrected path.
- AC9's no-fall-through describe oracle plus hand-written per-branch expectations remains testable and independent of the production helper.
- T3's guidance-clause placement pin prevents the `name_grammar_test.go` split regression.

### Limits
Read-only toolset: no shell/hashing/`go test`; digests taken from the dispatch input list; no runtime diagnostics claimed.

### Recommendation
REQUEST CHANGES