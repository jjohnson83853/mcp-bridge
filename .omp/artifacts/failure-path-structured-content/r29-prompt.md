Produce **r29** from `spec-r28.md`. Apply exactly these nine fixes from the r28 review (seq 172); no new mechanisms, prune intact, one engineer task.

1. **H1 — maxObject union-maximal:** always include all six attribution members, `property_path`, and (when the wrap flag applies) `result`; add required members with declared `const`. Drop "only when the schema admits it" for `property_path` (it is always authored; a closed schema that rejects it ⇒ unrepairable). Align AC3(iii).
2. **H2 — served name:** thread the served descriptor name into both `maxObject` and `realFailureObject`; `tool_name` is always the served name; add a long-name interest-lane oracle asserting the delivered `tool_name` equals `tools/list`'s Name.
3. **H3 — guard/preview:** failure renderers emit the attributed `internal_error` result when the constructed S cannot fit; do not rely on `guardEmptyBoundedFrame` (converts only nil-S-AND-empty-text; `renderResultPreview` otherwise keeps a text prefix). Pin AC1(h); correct R1(b)/§1(d).
4. **H4 — single verdict:** `sdkToolDescriptor` receives the already-computed `repairable` (compute once at publication, store on `projectionToolSpec`); no recomputation at describe/delivery.
5. **H5 — outer arms:** post-switch `:354` looks up the verdict from the served union/projection entry; outer `catalog_changed`/target-mismatch arms with a live served schema get the repaired contract. Update the disposition table and AC2(a-iii).
6. **M1:** validate the maxObject for each reachable `execution_state`/`tool_name` value (or suppress schemas constraining them); no placeholder-then-substitute.
7. **M2:** name the exact state mutation for every AC2 subtest.
8. **M3:** state the delivered `message` under normal and maxObject-fallback paths and assert it.
9. **M4/L1/L2/L3:** drop `internal/config/bounds.go` from the envelope (tests build bounds in-package); state the `ValidateSchema(schemaJSON, instanceJSON)` marshaling; fix the guard anchor `:258-269`; reference r27/r28 ledger entries.

Commands specified, not run. Return the COMPLETE r29 specification in `specification` and a short `handoff`.