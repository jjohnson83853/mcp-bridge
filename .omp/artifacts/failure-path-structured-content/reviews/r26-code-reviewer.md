## Code Review Summary

Mode: **specification, initial pass**. Candidate `failure-path-structured-content-r26` (`spec-r26.md`), reviewed against A1–A3, ledger/r25, refinement-r0, root-cause-r0 and live bytes.
**Files reviewed:** 18. **Issues:** 10 — HIGH 2, MEDIUM 7, LOW 1.

### Findings

1. `[HIGH][contract-contradiction]` `C:H` — spec l.57/61/63, design l.91-92, `direct_execution.go:94`, `tools.go:685`: AD5 calls the 3-arg `outputSchemaContract(...).repairable` at publication and describe; AD3 puts the verdict in it; AD6/T1 require no verdict on success deliveries. `:94` calls it unconditionally, and `describe_tool` recomputes per call (contradicting "publication-time-only cost"). No cheap-vs-verdict seam is named. Fix: separate cheap and verdict constructors; state describe cost.
2. `[HIGH][contract-contradiction]` `C:H` — AD3(1)/(2) l.57, R1(c)/(e) l.20, AD4(1) l.59: the repairability candidate is not the delivered object — `message` width is unstated and `result`/`message` are validated with sentinel/fixed values, while delivery substitutes 144-escaped upstream text. A schema (e.g. `maxLength` between sentinel and 144) passes publication but rejects delivery; the r4 fallback is deleted and AD4 defines no outcome. Fix: validate at max delivered widths; define the delivery-time fallback.
3. `[MEDIUM][contract-contradiction]` `C:H` — table rows 6/8, `tools.go:330-356`: the one `:354` call delivers every `failureCode`; a binding-derived contract repairs catalog_changed/target/input-schema rejections with non-nil `projected.binding`, while row 6/R4(b) declare those arms unchanged r4 and R1 omits catalog_changed-with-binding. Fix: make the rule call-site based and add the class, or pass `emptyContract()`.
4. `[MEDIUM][falsifiability]` `C:H` — AC3(iii) l.116 vs AD3(1): a schema closed over exactly the six attribution keys accepts the six-key candidate; suppression needs `property_path` always present, but AD3 calls it "conditional". Fix: state the candidate is union-maximal, or change the AC schema.
5. `[MEDIUM][feasibility]` `C:H` — AD3(2), AC1(d), T1 l.123, `bounded_delivery.go:272-283/:497`: CR25-07 only partial — no publication-time duplicate seed (three config wrappers only), `pageSizingMetadata` names a frame that never carries structuredContent, and "byte-identical seeds" is unassertable for the inline entry-dependent pair. Fix: named duplicate seed shared by renderer and publication; drop page.
6. `[MEDIUM][contract-contradiction]` `C:H` — AD6 l.63, design l.91, rows 10/11, `bounded_delivery.go:52/:119`: "when `contract.repairable`" fails for a success-origin marshal/lookup failure (AD6 forces false on success), yielding a text-only internal error on an advertised tool though R1 lists these rows. Fix: derive the verdict from `contract.schema` at the site.
7. `[MEDIUM][contract-contradiction]` `C:H` — R1(c), AD2 l.56, design l.90, T1, AC1(a)/(f): upstream `code` is fixed `upstream_tool_error` per R1/AD2 but "upstream/derived code" + decode "code precedence" per design/T1; AD2 forbids other codes. Fix: one rule.
8. `[MEDIUM][contract-contradiction]` `C:H` — R1(d) l.20, AD4(1), AC1(f), `direct_execution.go:58-87`: dropped/overwritten upstream structuredContent members are not in `content[]` (text blocks only) and unlogged; AC1(f)'s channel does not exist (or is tautological). Fix: preserve in a bridge member/log, or declare the loss.
9. `[MEDIUM][feasibility]` `C:M` — AD3(2), residual (d) l.12, R4, `result_handle.go:177`, `bounded_delivery.go:248`: verdict uses `DefaultDeliveryBounds()` but delivery uses configured bounds; a raised `MaxUpstreamCodeBytes` (or preview < object + reservation) leaves a tool advertised while its failure frame is unfit → no S. Residual (d) covers only a ceiling too small for the object. Fix: compute against effective bounds, or broaden (d).
10. `[LOW][stale-anchor]` `C:H` — CR25-08 not closed: `backendCallID` is `:51` (spec `:48`); invalid-args block ends `:49`, dispatch return `:55-56` (spec `:36-53`); describe marshal is `:690-691` (row 12 `:689`); §3's `rejectPinnedCall` signature is wrong (live: `ctx,requestID,operationID,corrState,start,code,message,reason,attribution`). Nested `default:` `:340` is correct.

### Closure
CR25-01/02/03/04/05 closed. CR25-06 partial (→6). CR25-07 partial (→5). CR25-08 open (→10).

### Positive
Prune fidelity clean: no tuple/`registeredTool`, no `registryDelta`/handoff/stale-handler, no fallback rows, no caller enumeration. One T1, write set matches; no out-of-envelope signature breaks (`callPinnedTool`/`pinnedToolHandler` untouched, keyed `boundDirectExecution`/contract literals, `outputSchemaContract` 3-arg, `result_handle_test.go:723` fields unaffected). r4/r9 pins genuinely unaffected (base fixture has no `OutputSchema`; success frames never enter the ladder). Docker fixture bytes verified verbatim; const fixture stays repairable via the const fill.

### Limits
Read-only; no shell/hash/test/LSP — sha256s not recomputed, RED/GREEN specified not run. jsonschema-go v0.4.3 `x-` handling unverified (module unreadable); AC1(g) remains the tripwire. AC1/AC2 need a schema-bearing progressive fixture; named harness helpers sit in out-of-envelope files, so a new helper is required (feasible, unnamed).

### Recommendation
REQUEST CHANGES
