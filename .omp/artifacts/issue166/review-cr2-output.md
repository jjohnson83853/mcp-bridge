## Code Review Summary
**Candidate:** `.omp/artifacts/issue166/spec-r1.md` (search-readonly-hint-r15, r1) · specification / repair pass · 21 files inspected
**Total issues:** 7 — HIGH 1 · MEDIUM 4 · LOW 2

### Issues
[HIGH][ledger-state-drift] T3/T4 cannot pass their declared package-wide validation inside their effect sets. Confidence HIGH.
File: spec-r1.md:39,67 (T3), :40,68,77 (T4/envelope); internal/service/discovery_paging_test.go:116-123; internal/service/tools_test.go:514-527; progressive_session_test.go:181; tools_publish_atomic_test.go:50-56.
Issue: T3 adds `read_only` to every search hit, so the three-field paging golden fails, but that file is only in T4/T5 effects (:68,:69). T4 registers `list_catalog`, so the five-builtin pins in tools_test.go, progressive_session_test.go and tools_publish_atomic_test.go fail; none is in T4's effects (tools_test.go is T3/T5; the other two T5 only). Envelope :77 wrongly says T4's union contains "the two exact-inventory pin files its descriptor landing breaks."
Consequence: both tasks' `go test ./internal/service/` fail; the engineer must stall or write outside the envelope.
Fix: add discovery_paging_test.go to T3, and tools_test.go + progressive_session_test.go + tools_publish_atomic_test.go to T4 (or defer registration to T5); correct :77. Reopens CR1-F1: its closure added the two paths CR1 named to T4/T5, but not the earlier task that breaks them.

[MEDIUM][statement-contradiction] R4's "absent pin view" null cause. Confidence HIGH.
File: spec-r1.md:9 vs :90,:96; internal/service/tools.go:948-968.
Issue: pinned tool + PinMetadataView absent (deferred/no defaults) + source annotations present → describe emits upstream_metadata true/false, but R4 says null; AC3 says null only from absent source.
Fix: delete the clause; a missing pin view falls to the source definition (no per-key fall-through when the view exists); null only when effective/source annotations lack the key; add this case to AC9's fixture.

[MEDIUM][statement-contradiction] R1's absolute null-to-false claim vs AD2 miss fallback. Confidence HIGH.
File: spec-r1.md:6,8,22,88; go-sdk v1.8.0 mcp/protocol.go:1988,2002-2016.
Issue: on a current-epoch miss/overflow AD2 stores legacy SDK-marshaled bytes; the SDK bare bool re-marshals wire null as `readOnlyHint:false`, and AC1's second-Discover case expects that legacy byte, while R1/R3 say it never reaches storage.
Fix: qualify R1/R3 with the capture-miss exception (or make misses drop annotations) and add a wire-null+miss AC1 case.

[MEDIUM][ticket-mirror-drift] Staged AC-3 contradicts spec AC3. Confidence HIGH.
File: tickets/01-search-readonly-hint.md:27 vs spec-r1.md:90,102,:12.
Issue: the ticket still says "patch null yields null"; the spec says rejected/impossible. Binding :12 still describes a 1256-byte anchorless body while the staged file is the 3166-byte anchor revision.
Fix: stage corrected AC-3/ACs or cite the amended anchor; refresh :12.

[MEDIUM][stale-citation] core.Validate does not reject null hints. Confidence HIGH.
File: spec-r1.md:90,118 vs internal/core/tool_metadata.go:104-106; internal/config/tool_metadata.go:133-139.
Issue: JSON null into a bool succeeds, so core.Validate accepts `{"readOnlyHint":null}`; only the YAML `!!bool` gate rejects it, and no test builds a null patch.
Fix: cite the config gate and add a null rejection test (with effect path), or drop the core claim.

[LOW][undefined-term] AD5 referenced (spec-r1.md:8,22) but design defines only AD1-AD4 (:20-26). Renumber or define it.
[LOW][ledger-state-drift] T5 prose claims observe vocabulary tests (internal/observe/*_test.go are T4 effects) and re-lists the T3-owned compact-hit pin (spec-r1.md:41 vs :69).

### Open Questions
[MEDIUM][logic] name_grammar_test.go:148-161 splits names between the pinned clause and suffix; a guidance clause inserted there fails the grammar, and the file is not in T3 effects. Confidence LOW (placement-dependent). Fix: pin clause placement in AD3/T3 or authorize the file.
[LOW] Epoch is tagged when the response reaches EOF; if two builds ever shared a client, a response could be attributed to the wrong attempt. Builds appear serialized; T1 should prove attribution.

### Closure / Drift
F2-F8 closed as claimed (patch-null clause removed; raw-kind capture+delete; epoch isolation+AC1; EOF per-response parse+both framings; module-relative citations; AC9 oracle; AC6 hand-written expectations). F1 reopened. Receipt paths and `requires:[]`/`evidenceIds:[]` verified for CR1, CT1, T1-T6. No drift found between spec-r1.md and the registered content source at inspected anchors; status/observability/release/ledger unchanged.
**Positives:** AD2's struct-marshal correction keeps unknown-key tolerance; AC9's no-fall-through oracle is testable; envelope forbidden/read sets are tight.
**Limits:** read-only toolset — no shell, go test, lint or hashing; assembled-vs-source compared at anchors, not byte-equality; no runtime diagnostics claimed.

### Recommendation
REQUEST CHANGES