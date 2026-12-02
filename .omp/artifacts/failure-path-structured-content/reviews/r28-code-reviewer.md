## Code Review Summary

Specification, Stage 1, initial; r28 checked against live bytes. 12 issues: HIGH 5, MEDIUM 4, LOW 3.

### HIGH

**H1 [contract-contradiction|HIGH|HIGH]** CR27-02 open: AC3(iii) cannot suppress. AD3 fills `property_path` only "when the schema admits it" and `result` only when required/wrap (spec:60), so the six-key closed fixture yields a validating six-key maxObject and stays advertised; AC3(iii) (spec:121) fails. Fix: make maxObject unconditionally union-maximal, or use an underivable required member.

**H2 [contract-violation|HIGH|HIGH]** Served-name rule regressed (CR22-H1/CR27-08): AD3 sets `maxObject.tool_name=publishedToolName` (spec:60), naming an unserved tool on the interest lane, where serving uses `effectiveWireName`, a hash above 64B (projection.go:311 vs :338; tools.go:1206-1239). `realFailureObject` takes no servedName, so R1(c) (spec:21) fails for long names; AC1(a) asserts equality only "on this lane". Fix: thread `spec.name`/`registeredName` into both constructors; add a long-name oracle.

**H3 [lifecycle-hazard|HIGH|HIGH]** Residual (d)/AC1(h) contradicts bytes: the guard (bounded_delivery.go:258-269) converts only when S is nil AND text empty; `renderResultPreview` (:359-376) drops an over-size reference but keeps a non-empty prefix. A ceiling below maxObject yet above the paging envelope delivers a text-only, no-S frame (the #183 shape), not `internal_error`. Fix: failure renderers return the attributed internal-error result when the constructed S cannot fit; pin AC1(h) so; correct R1(b)/§1(d).

**H4 [contract-contradiction|HIGH|HIGH]** AD5/AD6 carrier impossible: `sdkToolDescriptor(name,def,serverID)` (spec:64) has no verdict input, so it recomputes, contradicting "constructor ONLY at publication; stored once" (spec:66); projection.go:257 must also compute to store `repairableSchema`, yet AC3 oracles require the descriptor to decide. Fix: compute once and pass/return `repairable`.

**H5 [coverage-gap|HIGH|HIGH]** Row 8a unreachable for outer catalog_changed arms: `projectedTool` is populated only in the default arm (tools.go:315-341); the generation/name-mismatch arms reach :354 with `projected` zero, so the contract degrades to `emptyContract` and an r4 envelope despite a live served schema. Fix: look up the verdict at the post-switch site, or reclassify these arms as residual (a)/(b) and update R1/table/AC2(a-iii).

### MEDIUM

**M1 [contract-violation|MEDIUM|HIGH]** The fallback applies the frame's `execution_state` after the verdict validated a placeholder (spec:60,62); a schema constraining execution_state/tool_name stays repairable but delivers invalid — R1(b) "ALWAYS" breaks. Fix: validate per reachable value or suppress such schemas.

**M2 [coverage-gap|MEDIUM|MEDIUM]** AC2(b) names no constructible unknown-tool-with-binding state; AC2(a-iii)'s "stale revision" may hit the repaired nested arm or the broken outer one (H5). Fix: name each subtest's arm-inducing mutation.

**M3 [contract|MEDIUM|MEDIUM]** R1(c)'s fixed "no text content" message contradicts AC1(e)'s maxObject fallback (message = deterministic 144-byte fill); no oracle pins the delivered value. Fix: specify and assert it.

**M4 [deadweight|MEDIUM|HIGH]** Config wrappers are unnecessary: in-package tests already build bounds (result_handle_test.go:30; bounded_delivery_test.go:71-83). Drop `internal/config/bounds.go` from the envelope; set the AC1(h) ceiling in-test.

### LOW

L1 `catalog.ValidateSchema(schema,maxObject)` is type-wrong (`(schemaJSON, instanceJSON string)`, validate.go:21); state the marshal. L2 Guard anchor is :258-269; :52/:119 are single-line returns. L3 `ledger.md` lacks the r27/CR27 entries; findings come from `reviews/r27-code-reviewer.md`.

### Closure, prune, limits

Closed: CR27-01,-05,-07,-09,-10. Open: CR27-02,-03,-08; CR27-04 const-state variant; CR27-06 control misspecified (H3). Prune fidelity clean: no tuple/registeredTool, registryDelta change, handoff AC, :314-337 edit, fallback row, or caller enumeration; `pinnedToolHandler`/`callPinnedTool` untouched; one task T1; write set matches the envelope except M4. Positive: prune discipline, corrected anchors, explicit frame verdict, content[] preservation, honest unrun checks. Limits: no shell — digests, spec-lint and RED/GREEN unverified; x-keyword tolerance is [INFERENCE] with AC1(g) as tripwire.

### Recommendation
REQUEST CHANGES
