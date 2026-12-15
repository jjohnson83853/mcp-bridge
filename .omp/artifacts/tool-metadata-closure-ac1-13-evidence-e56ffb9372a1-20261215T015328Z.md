# Tool-metadata closure — T2 evidence (AC1–AC13, GH124–128)

- Spec: `.omp/artifacts/toolmeta2/spec-r5.md` sha256 `2ecd9299f448f6dbaf536245e11b3fbe8e845beebb3b26b91b4d5ae75dbbafa4` (verified this run)
- HEAD: `5c685b23c5d8d01c66b7458876b6f282e4750422`
- Run type: T2 RECERTIFICATION #2, post-T3 (spec r5 T2 recertification duty). W14: this run writes one fresh successor artifact; prior artifacts preserved byte-for-byte unchanged and never appended/overwritten/amended: attempt-1 `.omp/artifacts/tool-metadata-closure-ac1-13-evidence-344e6f51fa16-20261215T012137Z.md` (sha256 `344e6f51fa16a2dab1681f8f804a8391ee0c39aa6b447205cc513094090e6a90`, re-verified this run); recertification-1 `.omp/artifacts/tool-metadata-closure-ac1-13-evidence-31da040186a9-20261215T012804Z.md` (sha256 `31da040186a98094ff84a0511a08d0b10bf37302abe39a32d059f8294aa2e73e`, re-verified this run); labeled base copy `.omp/artifacts/tool-metadata-closure-ac1-13-evidence.md` (sha256 `015291fa8b81fa4fae05400716de89d505b1bb3f1ba44e9af5ef5bdc6a14128e`, re-verified this run). This successor references those prior paths, the resolved inventory (below), and its own new results. Actual fresh path + sha256 recorded in `.omp/artifacts/receipt_T2.json`.
- T3 tests in tree (first-run GREEN per T3 assignment; re-run here): `TestServeHybridMetadataRestartFullFieldPreservation` (`cmd/mcp-bridge/serve_hybrid_metadata_source_test.go:288`), `TestServeHybridProgressiveRevealSearchReadOnlyNeverExposedUnpinned` (`cmd/mcp-bridge/serve_hybrid_progressive_reveal_test.go:636`).
- **Overall verdict: COMPLETED.** Every command below exited 0 in this run, including `go test -race ./...`; covcheck SOURCE-LINE ≥90%. No assertion weakened; no source/test/docs file edited by T2 this run. Both prior inventory entries are RESOLVED by the named T3 tests (see resolved-inventory section); AC2/AC4 remainders are now claimed PASS via those tests plus this battery.

## Battery (exact commands, sequential, this run)

Focused post-T3 commands:
1. `go test ./cmd/mcp-bridge -run '^TestServeHybridMetadataRestartFullFieldPreservation$' -count=1 -v` → exit 0 (`--- PASS: TestServeHybridMetadataRestartFullFieldPreservation (0.06s)`)
2. `go test ./cmd/mcp-bridge -run '^TestServeHybridProgressiveRevealSearchReadOnlyNeverExposedUnpinned$' -count=1 -v` → exit 0 (`--- PASS: TestServeHybridProgressiveRevealSearchReadOnlyNeverExposedUnpinned (0.03s)`)
3. `go test ./cmd/mcp-bridge -run '^TestServeHybridProgressiveReveal' -count=1` → exit 0 (touched-file supplemental; `ok github.com/jjohnson83853/mcp-bridge/cmd/mcp-bridge 0.375s`)

Prescribed focused set:
4. `go test ./cmd/mcp-bridge -run '^TestServeHybridMetadata' -count=1` → exit 0 (`ok .../cmd/mcp-bridge 0.388s`)
5. `go test ./cmd/mcp-bridge -run '^TestServeHybridProgressiveRevealDiscovery' -count=1` → exit 0 (`ok .../cmd/mcp-bridge 0.057s`)
6. `go test ./internal/config ./internal/service -run '^TestProgressiveMetadata' -count=1` → exit 0 (`ok internal/config 0.006s`, `ok internal/service 0.617s`)
7. `go test ./internal/service -run '^(TestMetadataPinViewDescription|TestMetadataPinViewAbsentForOtherServer|TestReadOnlyHintCrossSurfaceEquality)' -count=1` → exit 0 (`ok internal/service 0.071s`)
8. `go test ./internal/config -run '^TestProgressiveMetadataEligibility' -count=1` → exit 0 (`ok internal/config 0.005s`)
9. `go test ./internal/storage -run '^(TestSnapshotV1|TestSnapshotV2MetadataIntegrity)' -count=1` → exit 0 (`ok internal/storage 0.009s`)

Final battery (sequential, each exit recorded verbatim):
10. `go test ./...` → exit 0 (all packages ok; `cmd/mcp-bridge 9.567s`)
11. `go test -race ./...` → exit 0 (all packages ok; `cmd/mcp-bridge 18.061s`)
12. `go vet ./...` → exit 0 (no output)
13. `go test -coverpkg=./... -covermode=atomic -coverprofile=coverage.out ./...` → exit 0 (fresh profile generated this run after `rm -f coverage.out`; 12 packages ok)
14. `go run ./cmd/covcheck` → exit 0, verbatim: `source-line coverage 90.4% (11222/12410), gate 90%: true`

`coverage.out` retained this run per assignment: sha256 `b729f6d4b0922941b0874d00a89a4821dff42b626b360f67c7a7583f9c88c90b`, 110243 lines, header `mode: atomic`.

## Per-AC verdicts (asserting test + assertion anchors)

| AC | Verdict | Asserting test(s) and assertion(s) relied on |
|---|---|---|
| AC1 | PASS | `TestServeHybridMetadataBuiltinAnnotations` (`cmd/mcp-bridge/serve_hybrid_metadata_test.go:165-191`): search/describe `readOnlyHint=true` (:165), `idempotentHint=true` (:168), `openWorldHint=false` (:171), `destructiveHint=false` (:174); `call_tool` false/true/false/true (:182-191); zero upstream ops (:254). Commands 4, 10, 11 exit 0. T1 docs state explicit false/false. |
| AC2 | PASS (restart remainder closed by T3) | Pinned wire: `TestServeHybridMetadataSourceRoundTrip`. Durable: `TestSnapshotV2MetadataIntegrity`, `TestStoreMetadataAtomicUpgrade`, `TestSnapshotV1*` (command 9 exit 0). Derivation: `TestProgressiveMetadataParity`. Pin-view: `TestMetadataPinViewDescription`, `TestMetadataPinViewAbsentForOtherServer` (command 7 exit 0). **Restart/full-field remainder RESOLVED:** `TestServeHybridMetadataRestartFullFieldPreservation` (`serve_hybrid_metadata_source_test.go:288`; header :274-287 states it closes INV-AC2-RESTART-FULLFIELD): phase-2 fresh bridge lifetime over same on-disk snapshot asserts full field set — source hints retained (:330 `annotations lost the source hints`), explicit `destructiveHint:false` (:332-333), `_meta` audience retained (:342-343), output schema retained (:356-357), tools/list description/title == source (:418-419), icons retained (:423). Command 1 exit 0 (`--- PASS ... (0.06s)`). Harness boundary disclosed in test header: in-process `runContext` restart against the durable snapshot, closest restart equivalent this harness supports, not an OS-process restart. |
| AC3 | PASS | `TestProgressiveMetadataParity` (`internal/service/tool_metadata_test.go:484`) table assertions for pointer nil/false/true, annotation absence, omitted-inherit vs explicit-false-override; `TestProgressiveMetadataEligibility` explicit-false retention (`internal/config/tool_metadata_test.go:102-105`). Commands 6, 8 exit 0. |
| AC4 | PASS (HTTP-wire search remainder closed by T3) | Pinned defaults wire: `TestServeHybridMetadataServerDefaults`. Exact exceptions: `TestServeHybridMetadataExactToolExceptions`. Unpinned derivation parity + cross-server/unknown rejection: `TestProgressiveMetadataParity` (command 6 exit 0). HTTP-wire describe to never-exposed unpinned: `TestServeHybridProgressiveRevealDiscovery` (command 5 exit 0). **HTTP-wire search remainder RESOLVED:** `TestServeHybridProgressiveRevealSearchReadOnlyNeverExposedUnpinned` (`serve_hybrid_progressive_reveal_test.go:636`; header :628-635 states it closes INV-AC4-HTTPWIRE-SEARCH-READONLY-NEVEREXPOSED-UNPINNED): on the real HTTP JSON-RPC seam, search_tools reports hand-written effective `read_only` — `alpha__delete` server-default true, `alpha__write` exact-exception false overriding default (:745 `HTTP search_tools read_only for %q = %v; want hand-written effective %t`); search omits neither target (:742); tools/list omits both never-exposed targets (`:756 tools/list exposed never-exposed unpinned %q without expose_tools`); describe agrees on same tri-states (:760ff). Command 2 exit 0 (`--- PASS ... (0.03s)`); command 3 exit 0. |
| AC5 | PASS | Provenance distinct/equal: `TestMetadataPinViewDescription`; describe source-vs-effective split (`TestServeHybridMetadataServerDefaults` describe `upstream_metadata` must stay the source view); removal-restores-prior-layer via reload sections of defaults/exceptions wire tests; T1 docs F9/F11 absent file-scoped, P7/P8 present section-locally (EV-T1, receipt_T1). |
| AC6 | PASS | `TestServeHybridMetadataReloadUpdatesGuidance` and lifecycle/refresh/reload tests in commands 4, 10, 11 exit 0, including `TestServeHybridSIGHUPReload` under `-race` command 11 exit 0. |
| AC7 | PASS (restart dimension closed via shared AC2 entry) | Reload/departure: `TestProgressiveMetadataCatalogDepartureAndReappearance`, lifecycle tests (full suite commands 10, 11 exit 0). Storage-reload: `TestReadOnlyHintCrossSurfaceEquality` phase 2. Full-field restart preservation: `TestServeHybridMetadataRestartFullFieldPreservation` `assertFullField("post-restart", ...)` (`serve_hybrid_metadata_source_test.go:564`; assertions at :330, :343, :357, :419, :423) — the dimension formerly shared with INV-AC2 is no longer unasserted. Command 1 exit 0. |
| AC8 | PASS | Atomic rejection: `TestSnapshotV2MetadataIntegrity` tamper rejected; rejected save leaves previously published snapshot undisturbed; config invalid-default/duplicate-key typed diagnostics (`internal/config/tool_metadata_test.go`). Commands 6, 9, 10, 11 exit 0; no partial success observed. |
| AC9 | PASS | Dubious supported hints survive: `TestServeHybridMetadataSourceRoundTrip` source hints incl. explicit destructiveHint false survive to post-restart surfaces (`serve_hybrid_metadata_source_test.go:330-333`); docs risk/advisory wording post-T1 (P4 present, F6 absent per EV-T1 GREEN in receipt_T1). |
| AC10 | PASS | `TestSnapshotV1FixtureLoadsVerbatim`, `TestSnapshotV1FixtureRejectsMetadataMember`, `TestSnapshotV1RejectsTrailingGarbage`, `TestStoreMetadataAtomicUpgrade` (schema-2 writer, strict schema-1-or-2 reader); command 9 exit 0; full suite commands 10, 11 exit 0. No production code touched by this slice (rollback section). |
| AC11 | PASS (wire remainder closed via AC4 entry) | Real HTTP JSON-RPC seam evidence: commands 1, 2, 4, 5 exit 0 (`cmd/mcp-bridge` wire tests), zero-upstream counters (`serve_hybrid_metadata_test.go:254`). AC4 HTTP-wire search sub-obligation re-proved here by `TestServeHybridProgressiveRevealSearchReadOnlyNeverExposedUnpinned` (command 2 exit 0) and tools/list never-exposed omission (:756). Race battery command 11 exit 0. |
| AC12 | PASS | All prescribed commands exit 0 this run (commands 4–14). Covcheck numeric PASS from the fresh command-13 profile: `source-line coverage 90.4% (11222/12410), gate 90%: true` (command 14 exit 0). Coverage-gap RED was solely the prior T2 inventory; T3 first-run GREEN + this recertification re-proved it. No narrowed assertions. |
| AC13 | PASS with exact NOT RUN limitation | No-code diff for production (rollback section: only README/CHANGELOG task hunks vs EV-T1-baseline; T3 test files only). Docs/policy boundary per T1. Gemini: **NOT RUN** — no safe Gemini client access/version/policy observation in this session; no Gemini version, policy passthrough, or prompt-reduction claim made (observational only per R8/AC13). |

## GH124–128 mapping

| GH | Scope (spec R12/design) | Verdict anchor |
|---|---|---|
| GH124 | Built-in classification, explicit false/false (AC1) | PASS — `TestServeHybridMetadataBuiltinAnnotations` assertions above |
| GH125 | Upstream metadata preservation/normalization (AC2/AC3) | PASS — incl. `TestServeHybridMetadataRestartFullFieldPreservation` (command 1 exit 0) |
| GH126 | Server defaults scope incl. eligible unpinned (AC4) | PASS — incl. `TestServeHybridProgressiveRevealSearchReadOnlyNeverExposedUnpinned` (command 2 exit 0) |
| GH127 | Exact-tool exceptions, eligibility targets (AC4/AC5) | PASS — `TestServeHybridMetadataExactToolExceptions`, `TestProgressiveMetadataParity`, `TestMetadataPinView*`, plus exact-exception tri-state assertion at `serve_hybrid_progressive_reveal_test.go:745` |
| GH128 | Integrated acceptance/release evidence (AC10–AC12) | PASS — battery commands 10–14 exit 0, covcheck 90.4% (11222/12410); this artifact is the current-run record |

## Resolved inventory (EV-T2-gap-demonstrated entries from recertification-1)

- **INV-AC2-RESTART-FULLFIELD — RESOLVED.** Closed by `TestServeHybridMetadataRestartFullFieldPreservation` (`cmd/mcp-bridge/serve_hybrid_metadata_source_test.go:288`): post-restart full-field assertions at :330 (source hints), :332-333 (explicit destructiveHint false), :342-343 (`_meta` audience), :356-357 (output schema), :418-419 (description/title), :423 (icons), driven by `assertFullField("post-restart", ...)` at :564. First-run GREEN per T3 assignment (in tree before this run); re-run here command 1 exit 0 verbatim `--- PASS: TestServeHybridMetadataRestartFullFieldPreservation (0.06s)`.
- **INV-AC4-HTTPWIRE-SEARCH-READONLY-NEVEREXPOSED-UNPINNED — RESOLVED.** Closed by `TestServeHybridProgressiveRevealSearchReadOnlyNeverExposedUnpinned` (`cmd/mcp-bridge/serve_hybrid_progressive_reveal_test.go:636`): HTTP-wire search `read_only` hand-written effective tri-states at :745, never-exposed tools/list omission at :756, describe/search agreement from :760. First-run GREEN per T3 assignment; re-run here command 2 exit 0 verbatim `--- PASS: TestServeHybridProgressiveRevealSearchReadOnlyNeverExposedUnpinned (0.03s)`.
- No new inventory entries this run. No behavioral failure of shipped code observed (all commands exit 0); nothing routed back as BLOCKED.

## Rollback proof (EV-T1-baseline-relative)

- `git diff --stat -- README.md CHANGELOG.md` exit 0, verbatim: `CHANGELOG.md | 34 +++++++++++++++++++++++-----------` / `README.md | 38 ++++++++++++++++++++++++--------------` / `2 files changed, 47 insertions(+), 25 deletions(-)`. EV-T1-baseline for these files was clean vs HEAD, so the current diff on these files is exactly the task-owned T1 hunks.
- Disposable-copy rehearsal (fresh this run): copied current `README.md`/`CHANGELOG.md` to `/tmp/t2r2-rollback`, applied the reverse of `git diff -- README.md CHANGELOG.md` (`patch -R -p1`, exit 0), result hashes: README `b520af75898b25bd340e3db9954e40a414f82bc0bbcb2a1e630dbd585cf41cee`, CHANGELOG `2742f71b2629d639e8052a734ec1c6cedb03c6abbb3a7bb5b88671885bdc121a` — byte-identical to EV-T1-baseline prefixes `b520af75...`/`2742f71b...` and to `git show HEAD:` blobs this run. Delivered tree not altered by the rehearsal. Current delivered hashes: README `7181e2d51546874af5e99c00d8c7c7764175a7598715db4cb2f267014887e726`, CHANGELOG `90cf5916dca0f32f41c8f34e3f0715eb595f21b08191c8b68a5fefb0d3aebbd3`.

## Gemini

NOT RUN — no safe Gemini client access or version/policy observation was available in this verification session; no Gemini claim is made (observational only per R8/AC13).

## Notes

- Write set this run only: this fresh successor artifact, `coverage.out` (retained, sha256 `b729f6d4b0922941b0874d00a89a4821dff42b626b360f67c7a7583f9c88c90b`), and `.omp/artifacts/receipt_T2.json`. No source/test/docs files edited by T2; no commits.
- Prior artifacts listed at top preserved byte-for-byte unchanged (hashes re-verified this run); this successor references their paths and the resolved inventory entries above.
