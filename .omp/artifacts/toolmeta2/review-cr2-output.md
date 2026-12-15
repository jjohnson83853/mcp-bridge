## Code Review Summary

**Subject mode:** Specification closure; **pass:** repair r2 (`tool-metadata-closure`)
**Files Reviewed:** spec-r2.md, CR1 record, README.md, CHANGELOG.md, internal/service/{tools.go,tool_metadata.go,projection.go,tool_metadata_test.go,progressive_projection_test.go,read_only_discovery_test.go}, internal/config/tool_metadata_test.go, cmd/mcp-bridge/serve_hybrid_metadata*_test.go, serve_hybrid_progressive_reveal_test.go
**Total Issues:** 4

### By Severity
- CRITICAL: 0
- HIGH: 0
- MEDIUM: 4
- LOW: 0

### Issues

[MEDIUM] TM2-5: T1 oracle still lacks a GREEN presence assertion for design fix 4, and F9 catches only part of the stale exceptions rule.
File: .omp/artifacts/toolmeta2/spec-r2.md:159-167
Confidence: HIGH
Issue: F9 checks only `Entries must name tools`; CHANGELOG.md:78 still says `pinned on the same server` (pin-only), which no F check covers. No P check asserts the reconciled rule (`accepted candidate tool or configured pin`, `cross-server targets`). A deletion-only or wrong rewrite of fix 4 passes the oracle. Also P5's two phrases are not bound to distinct intro/later-paragraph sites, so both could be satisfied in the later paragraph while the exceptions intro merely drops `for that one pinned tool only`.
Fix: Add F for `pinned on the same server` and P assertions for the CHANGELOG exceptions replacement rule (`accepted candidate tool`, `cross-server`), and split P5 into explicit README intro and later-paragraph checks.

[MEDIUM] TM2-6: R4 and R12 126.4 omit `search_tools` and the "regardless of expose_tools declaration" qualifier, contradicting R13(b), design fixes 2–3, and shipped behavior.
File: .omp/artifacts/toolmeta2/spec-r2.md:9,17,35
Confidence: HIGH
Issue: R4/R12/table say "consistently in describe and explicit exposure", while R13(b) (:18), design fixes 2(b)/3(b), the critic handoff, and README.md:460-472 require describe_tool + search_tools regardless of expose_tools. Shipped `effectiveReadOnlyHint` (internal/service/tool_metadata.go:164-199) applies configured defaults/exceptions to unpinned bindings in search_tools, and `describe_tool` does the same (tools.go:1088-1098). Copying R12 126.4 verbatim into GH126 or the README opening would omit the search path and re-introduce exposure-conditional wording.
Fix: Align R4, R12 126.4 and the design table row to "describe_tool and search_tools regardless of expose_tools, and the projected descriptor on explicit exposure", or explicitly resolve the issue-text abbreviation against R13.

[MEDIUM] TM2-7: AC4's "no asserting test identified at HEAD" claim is factually wrong for wire describe_tool on a never-exposed eligible unpinned tool.
File: .omp/artifacts/toolmeta2/spec-r2.md:218 (also :180)
Confidence: HIGH
Issue: `TestServeHybridProgressiveRevealDiscovery` (cmd/mcp-bridge/serve_hybrid_progressive_reveal_test.go:200-248) configures `tool_metadata.tools.write` for unpinned alpha__write (pins only alpha__read) and asserts `describe_tool` on never-exposed alpha__write returns the configured description, effective metadata and non-empty `metadata_override_fields` (`description`, `annotations.readOnlyHint`), while `tools/list` omits it. `TestReadOnlyHintCrossSurfaceEquality` (internal/service/read_only_discovery_test.go:210-262) also asserts search/list/describe equality for unpinned defaults/exceptions at the service handler level. Leaving the AC4 statement broad would have T2 emit an EV-T2-gap-demonstrated for describe despite existing assertions.
Fix: Cite those two tests for their asserted sub-obligations and narrow the presumptive gap to HTTP-wire `search_tools` `read_only` application to a never-exposed unpinned target (confirm at T2).

[MEDIUM] TM2-8: T3's trigger (missing-test coverage gap) is incompatible with its RED rule ("new test must fail on current shipped behavior").
File: .omp/artifacts/toolmeta2/spec-r2.md:189-192
Confidence: HIGH
Issue: For the routed presumptive gaps (AC2 process-restart, AC4 unpinned wire search), shipped behavior may already be correct; a newly added asserting test would pass immediately, so "RED not observed" marks T3 unsuccessful/not-triggered. If it does fail, that proves a shipped-code defect, which T3 must BLOCK rather than fix. T3 therefore has no success path that closes a coverage gap, yet closure requires every AC PASS.
Fix: Define T3 RED as the T2 evidence-mapping FAIL / absent asserting coverage (with the test required GREEN on shipped behavior), reserving failing-on-shipped-behavior solely for the BLOCKED defect path; or remove coverage gaps from T3's trigger and resolve them as evidence-citation tasks.

### Closed prior findings
- **TM2-2 CLOSED:** design fixes 2(b)(c), 3(b) rewrite README later defaults/exceptions paragraphs, pins-less and risk sentences to describe/search scope regardless of `expose_tools`; F4/F5/F6/F8 and P3/P4/P5 target them, and shipped code anchors confirm the scope claims. Sweep found no other exposure-conditional metadata scope statements.
- **TM2-4 CLOSED:** `renderBuiltinDescriptors` (internal/service/tools.go:335-435) returns six annotated built-ins with classifications matching design fix 1; P1/F1 enforce six-tool scope.
- **TM2-1 PARTIALLY CLOSED:** F1–F10 verified present pre-edit and P1–P6 absent pre-edit at HEAD (all phrases checked; exit-wrapper semantics now normative). Remaining gap is TM2-5.
- **TM2-3 PARTIALLY CLOSED:** AC2/AC4 citations for parity, pin-view, storage and config-retention were checked against test bodies and are accurate. Remaining gap is TM2-7.

### Positive Observations
- The per-site oracle phrases were independently verified against HEAD; the r1 four-line-match and exit-code defects are resolved for the covered sites.
- AC2 and AC4 now distinguish asserting tests from config-retention and exposed-projection tests, and route no-assertion sub-obligations explicitly rather than claiming PASS.

### Verification Limits
Read-only review; no builds/tests/commands run. GH issue originals and the full bodies of every cited test were not exhaustively read; test citations were spot-checked against the specific assertions named. Line anchors refer to working tree at HEAD `5c685b2` and candidate spec-r2 hash as supplied.

### Recommendation
REQUEST CHANGES