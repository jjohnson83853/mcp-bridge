Rewrite the plan as **r35, a minimal specification**. Read `spec-r33.md` for the binding decisions, then produce a NEW document from scratch. Do not carry per-round history.

# Hard constraints
- Output ONE complete spec in the `specification` field, <= 45,000 bytes.
- Remove every `CRnn` closure narrative, reconciliation paragraph, and round-by-round delta table. One line in §1: "Supersedes r22-r34; finding dispositions are recorded in `.omp/artifacts/failure-path-structured-content/ledger.md`."
- Keep only: §1 status (<=8 bullets), §2 requirements (R1-R4), §3 evidence (only anchors the design cites, ~15 lines), §4 design (AD1-AD6, the maxObject model, disposition table of failure arms, no prose about prior rejections), §5 acceptance (AC1-AC4 with exact test names/anchors), §6 one task T1 + verification commands, §7 observability (<=10 lines), §8 release (<=8 lines), §9 critic targets (<=6 bullets), §10 envelope JSON.
- Preserve the specdd markers for requirements/design/tasks/envelope.
- No restatement of owner authorizations beyond one line.

# Binding content to preserve
- Scope: direct invocation surface; failure frames of advertised-schema tools return schema-valid structuredContent; unrepairable schemas are not advertised.
- maxObject: union-maximal (six attribution members, property_path, wrap result when applicable, required const members), validated per reachable execution_state at publication; stored once; used as schema-validity fallback and no-fit floor; S-less only when maxObject itself exceeds the ceiling (residual d).
- One verdict source: served descriptor OutputSchema presence; `sdkToolDescriptor` 2-arg pinned; `sdkToolDescriptorWithVerdict` for production.
- Failure arms: upstream error, invalid args, dispatch failure, rejectPinnedCall, union-only rejections (server/tool_name from the barrier-held union lookup), delivery-internal :50-52/:118-119, bounded frames.
- Describe gate under a NEW barrier section.
- property_path: frame-real path only; contract.propertyPath only in maxObject.
- Test seams: parameterized fixture constructor; directAdapterForTest populates servedName+contract.
- Residuals (a) handoff, (b) no served entry, (d) tiny ceiling.

# Apply the r33 findings
1. Describe barrier (new critical section, both lookup candidates, copy before unlock).
2. property_path source rule as above.
3. AC1 constructor signature/returns named and parameterized.
4. Anchors: projection.byName :262-268; result_handle.go:141; claim only what was checked.
5. Name the publication constructor consistently (`computePublicationVerdict`).
6. AC3(iii): wrap result only when required or x-fastmcp-wrap-result:true.
7. State that AC2 has no (d) subtest by design; AC1(h-beta) pins it.

Write densely: short paragraphs, no repetition, no "CR" IDs except the single supersedes line.
