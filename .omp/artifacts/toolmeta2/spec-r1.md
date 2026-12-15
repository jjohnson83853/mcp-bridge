<!-- specdd:requirements:start -->
# Tool-metadata closure — Requirements

Spec ID: `tool-metadata-closure`; revision **r1** (see status region). Ticket digest: GH #124–#128, milestone `tool-metadata`, parent #159; implementation HEAD `5c685b2` (commits `148aeff`, `6be54ae`, `1c6ef7f` already on main); GH123 CLOSED. Requirements source is the parent specification `.scratch/tool-metadata/spec.md` (METADATA-r4 requirements, AC1–AC13), which this closure slice does not alter. The parent R1–R11 and AC1–AC13 meanings are retained unchanged; R12–R15 below are the closure-slice obligations that reconcile wording, documentation, and evidence to the shipped behavior (#138 built-in hints, #162 eligible-unpinned defaults/exceptions).

- R1 — Built-ins: `search_tools`/`describe_tool` are read-only, idempotent, closed-world discovery declaring explicit `destructiveHint:false` and `openWorldHint:false`; `call_tool` remains potentially mutating/destructive, non-idempotent, open-world (parent R1, AC1).
- R2 — Supported metadata: every SDK-represented field (description, title, icons, annotations, `_meta`) is forwarded through discovery/catalog/durable restart/describe/pins; schemas/name/auth are protected, not override targets (AC2).
- R3 — Fidelity/normalization: pointer-hint nil/false/true preserved; scalar read-only/idempotent absent-vs-false normalized to MCP-default false and disclosed as such; annotation-object presence and nested `_meta` retained; omission inherits, explicit false overrides (AC3).
- R4 — Defaults/exceptions: any server may declare `tool_metadata.defaults` and exact `tool_metadata.tools` exceptions; the reconciled scope is the owning server's pinned tools and eligible unpinned tools, consistently in describe and explicit exposure; other servers, built-ins, and generic dispatch are unaffected; servers without pins may retain and apply defaults/exceptions to eligible unpinned tools (AC4). Invalid/duplicate/unknown/cross-server targets reject atomically.
- R5 — Source/effective: SDK-normalized upstream stays separate from effective metadata; precedence upstream → server defaults → exact-tool exception; describe shows upstream/effective/provenance (explicit `[]` when uncorrected) and agrees with direct pins; removal restores the current prior layer; corrections are never persisted as upstream truth (AC5).
- R6 — Lifecycle: source-only and override-only changes publish/remove correctly across refresh, reload (watcher/SIGHUP), restart, and departure, with failure isolation and no fabricated freshness (AC6, AC7).
- R7 — Safety: annotations are advisory, never authorization; no name heuristics, blanket insert idempotency, or replacement additivity; dubious supported source hints survive unless explicitly overridden; mixed-service/server-wide misclassification risk is documented (AC8, AC9).
- R8 — Client boundary: direct pins/explicitly exposed tools are differentiable policy subjects; generic dispatch is not; no client/global-policy edit or trust bypass; Gemini behavior is observational only (AC11, AC13).
- R9 — Compatibility: canonical `<server_id>__<raw_name>` pins, schemas, routing, auth/results, initialize identity unchanged; schema-2 writer with strict schema-1-or-2 reader; rollback is restore of a validated schema-1 snapshot plus matching config, never downgrade (AC10).
- R10 — Verification: deterministic behavior tests at existing seams plus the full prescribed battery including race and the custom SOURCE-LINE ≥90% covcheck gate; no aggregate statement-% substitution, package exclusion, or weakened assertions (AC11, AC12).
- R11 — Operations/docs: existing finite, redacted lifecycle/config/storage reporting only; no new telemetry; operator docs cover support, normalization, provenance, precedence, removal, lifecycle, policy limits, and risk (AC8, AC9, AC13).
- R12 — Wording substitutions (verbatim, owner-backed #138/#162 reconciliation; every other GH124–128 checklist clause maps identically and is retained verbatim; parent spec unaltered): 124.1 replaces “with conservative open-world classification; no misleading destructive claim is added” with “with explicit destructiveHint:false and openWorldHint:false”. 126.4 is replaced in full by: “Defaults affect only their owning server's pinned tools and eligible unpinned tools, consistently in describe and explicit exposure; other servers, built-ins and generic dispatch remain unaffected. Servers without pins may retain and apply defaults to eligible unpinned tools.” 127.1 reads “Each target must be an accepted candidate tool or configured pin on that same server.”; 127.3 replaces “unpinned tools” with “unrelated tools”; 127.5 replaces “unknown or non-pin targets” with “unknown or cross-server targets”.
- R13 — Documentation contradictions fixed in `README.md` and `CHANGELOG.md` so docs match shipped behavior: (a) built-in annotations described as closed-world with explicit false hints, not open-world/no-hint; (b) defaults/exceptions described as applying to pinned and eligible unpinned tools, not pin-only. Internal doc consistency sweep: no remaining `pins only`/`pinned tool only`/`no destructive hint`/open-world-discovery claims for built-ins, defaults, or exceptions (generic `call_tool` open-world wording is correct and retained).
- R14 — Consolidated current evidence: one fresh AC1–AC13 evidence artifact mapping every parent AC and GH124–128 item to the exact test/command, exit status, HEAD, race result, coverage profile result, and covcheck SOURCE-LINE figure from the current run; historical commit claims are not current certification; Gemini result recorded as an actual version/policy-bound observation or an exact NOT RUN limitation.
- R15 — Closure-only scope: no production-code rewrite; test changes only through T3's demonstrated-gap trigger; #167 excluded; tickets close only after all validation gates pass.

Non-goals: no production behavior change, no new transport/session/auth/schema surface, no new logging/metrics/dashboards, no parent-spec amendment, no client-policy change, no deployment/image/registry action, no work on #167.
<!-- specdd:requirements:end -->

<!-- specdd:design:start -->
# Design

Selected approach: documentation-and-evidence closure over shipped code. The implementation is already on main; this slice repairs the textual layer (issue wording, README, CHANGELOG) that still contradicts it, and proves the shipped behavior with one consolidated current evidence artifact. No production rewrite is designed or permitted.

## Wording-substitution table (R12)

| Clause | Superseded text | Reconciled text | Basis |
|---|---|---|---|
| 124.1 | conservative open-world classification; no misleading destructive claim added | explicit `destructiveHint:false` and `openWorldHint:false` | #138; README built-in table (search/describe false/false) |
| 126.4 | defaults affect pinned tools only (superseded) | Defaults affect only their owning server's pinned tools and eligible unpinned tools, consistently in describe and explicit exposure; other servers, built-ins and generic dispatch remain unaffected. Servers without pins may retain and apply defaults to eligible unpinned tools. | #162 |
| 127.1 | target must be a configured pin | Each target must be an accepted candidate tool or configured pin on that same server. | #162 |
| 127.3 | unpinned tools | unrelated tools | #162 |
| 127.5 | unknown or non-pin targets | unknown or cross-server targets | #162 |

All other GH124–128 clauses are retained verbatim. The tracker edits themselves are applied by the coordinator lane under existing authority (envelope region); the engineer records per-issue applied text/URL or exact pending text in the evidence artifact — a closure claim requires applied text, not a proposal.

## Documentation fixes (R13) — exact targets

1. `CHANGELOG.md` “Built-in tool annotations” entry (search/describe “read-only, idempotent, open-world discovery (no destructive hint)”): replace with closed-world wording declaring `destructiveHint:false` and `openWorldHint:false`, matching the README classification table and the existing correct “Explicit discovery-tool advisory hints” Changed entry.
2. `README.md` “Server metadata defaults” opening (“applied to that server's configured pins only”): replace with pinned-plus-eligible-unpinned wording per R12/126.4, consistent with the later paragraph (defaults apply to unpinned tools declared/revealed through the session projection; pins-less servers may declare defaults). The risk sentence is broadened from “every pinned tool” to pinned and default-eligible unpinned tools of a mixed server.
3. `README.md` “Exact-tool exceptions” introduction (“for that one pinned tool only”): replace with exact-tool wording covering a configured pin or an eligible unpinned tool when explicitly declared/revealed, consistent with the paragraph stating entries may name any valid raw tool on the same server including an unpinned one.
4. `CHANGELOG.md` “Exact-tool metadata exceptions” entry (“Entries must name tools pinned on the same server”): replace with the 127.1/127.5 reconciled target rule (accepted candidate tool or configured pin on the same server; unknown or cross-server targets reject atomically).
5. `CHANGELOG.md` “Server-scoped metadata defaults” entry (“to that server's configured pins only”): replace with the 126.4 pinned-plus-eligible-unpinned wording.
6. Consistency sweep over both files for the superseded phrases; only correct generic-dispatch open-world statements may remain.

## Evidence artifact (R14)

Planner-selected artifact: `.omp/artifacts/tool-metadata-closure-ac1-13-evidence.md` (fresh-per-run W14 naming: if the path exists, the engineer uses `<base>-<sha256-prefix>-<UTC-compact-timestamp>.md` with a monotonic `-2`/`-3` discriminator and records the actual path in the receipt; never overwrite). Contents, all from the current run at the recorded HEAD: (i) AC1–AC13 × GH124–128 item mapping table (item → reconciled wording → test name(s) → command → exit → result); (ii) the five final-battery commands with exit codes; (iii) covcheck SOURCE-LINE figure and the profile producer command (fresh profile generated in the same run, never a reused stale `coverage.out`); (iv) race result; (v) RED/GREEN references (pre-fix failing doc/evidence checks and post-fix passes; historical slice RED/GREEN cited as history, not current proof); (vi) rollback rehearsal result (docs diff reverts cleanly; production untouched); (vii) Gemini observation bound to actual version/policy, or the exact NOT RUN access limitation; (viii) issue-wording application record per R12 (applied text + issue URL, or pending).

## Interfaces and contracts

No code interfaces change. Publications affected: `README.md`, `CHANGELOG.md`, the evidence artifact, and (coordinator lane) GH124/126/127 issue bodies. T3 conditional test changes, if triggered, target only existing focused test files named in the amendment; production files remain prohibited.

## W09E anchored risk evidence

- Lifecycle: producers = GH124–128 wording and README/CHANGELOG; consumers = operators/clients reading advisory hints; invalidation = this slice's substitution. Counterexample considered: a reader following the pin-only defaults opening would conclude an already-shipped unpinned default has no effect, and the later paragraph contradicts it — the fix removes the contradiction at its opening (root), not only the matrix row. Failure transition: if validation (T2) fails, docs edits do not ship with a PASS claim; evidence artifact records the failure verbatim.
- Shared state: single sequential engineer writer for docs+evidence; coordinator is read-only on these files during execution. Counterexample: concurrent coordinator/engineer edits to README would interleave; prohibited by the envelope.
- Contract: R12–R15 added without altering parent R1–R11/AC1–AC13 meanings; every R maps to AC coverage in the projection; wording substitutions are explicitly reconciliations (#138/#162), not claimed literal equivalences.
- Authority: no production write, no parent-spec edit, no #167, no registry/deploy; tracker edits need existing coordinator authority and are recorded, never assumed. Stale-bound state grants nothing.
- Observability: see observability region (documented exception, no runtime change).
- Repair closure: the invariant is “every public statement of built-in/default/exception scope matches shipped wire behavior”; the sweep in fix 6 and the T2 grep oracle check the class, not only the five listed sentences. Adjacent cases checked: CHANGELOG defaults entry, exceptions entry, built-in entry, README defaults opening, README exceptions intro, README risk sentence. Inapplicable: code-level lifecycle transitions (no code change) — covered by T2's unchanged test battery.

Alternatives rejected: rewriting production code to match stale wording (contradicts shipped #138/#162 and the closure scope); closing tickets on historical evidence (fails R14 freshness); a separate docs-only PR without the evidence artifact (leaves AC1–AC13 uncertified).
<!-- specdd:design:end -->

<!-- specdd:tasks:start -->
# Task ledger

```json
{
  "projectionVersion": 1,
  "requirements": [
    {"id": "R1"}, {"id": "R2"}, {"id": "R3"}, {"id": "R4"}, {"id": "R5"},
    {"id": "R6"}, {"id": "R7"}, {"id": "R8"}, {"id": "R9"}, {"id": "R10"},
    {"id": "R11"}, {"id": "R12"}, {"id": "R13"}, {"id": "R14"}, {"id": "R15"}
  ],
  "acceptance": [
    {"id": "AC1", "requirementIds": ["R1", "R7", "R8", "R12"], "ownerTaskIds": ["T1", "T2"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC2", "requirementIds": ["R2", "R3", "R9"], "ownerTaskIds": ["T2"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC3", "requirementIds": ["R2", "R3", "R4", "R7", "R12"], "ownerTaskIds": ["T2"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC4", "requirementIds": ["R4", "R7", "R12", "R13"], "ownerTaskIds": ["T1", "T2"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC5", "requirementIds": ["R4", "R5", "R9", "R12"], "ownerTaskIds": ["T1", "T2"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC6", "requirementIds": ["R3", "R5", "R6"], "ownerTaskIds": ["T2"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC7", "requirementIds": ["R4", "R5", "R6", "R9"], "ownerTaskIds": ["T2"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC8", "requirementIds": ["R6", "R7", "R11"], "ownerTaskIds": ["T2"], "method": "test", "requiredEvidenceKinds": ["test", "inspection"]},
    {"id": "AC9", "requirementIds": ["R3", "R7", "R11"], "ownerTaskIds": ["T1", "T2"], "method": "inspection", "requiredEvidenceKinds": ["inspection"]},
    {"id": "AC10", "requirementIds": ["R9", "R15"], "ownerTaskIds": ["T2"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC11", "requirementIds": ["R8", "R10"], "ownerTaskIds": ["T2"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC12", "requirementIds": ["R10", "R14", "R15"], "ownerTaskIds": ["T2"], "method": "test", "requiredEvidenceKinds": ["test"]},
    {"id": "AC13", "requirementIds": ["R8", "R9", "R11", "R13", "R14"], "ownerTaskIds": ["T1", "T2"], "method": "inspection", "requiredEvidenceKinds": ["inspection", "external"]}
  ],
  "tasks": [
    {
      "id": "T1", "stage": "implementation", "status": "pending", "blockedBy": [],
      "requires": [],
      "effects": {"kind": "write", "paths": ["README.md", "CHANGELOG.md"]},
      "acceptanceIds": ["AC1", "AC4", "AC5", "AC9", "AC13"],
      "evidenceIds": ["EV-T1-red-grep", "EV-T1-docs-diff"],
      "agentRoles": ["engineer"]
    },
    {
      "id": "T2", "stage": "verification", "status": "pending", "blockedBy": ["T1"],
      "requires": [{"kind": "evidence", "id": "EV-T1-docs-diff"}],
      "effects": {"kind": "test", "paths": [".omp/artifacts/tool-metadata-closure-ac1-13-evidence.md", "coverage.out"]},
      "acceptanceIds": ["AC1", "AC2", "AC3", "AC4", "AC5", "AC6", "AC7", "AC8", "AC9", "AC10", "AC11", "AC12", "AC13"],
      "evidenceIds": ["EV-T2-battery", "EV-T2-evidence-artifact"],
      "agentRoles": ["engineer"]
    },
    {
      "id": "T3", "stage": "implementation", "status": "pending", "blockedBy": ["T2"],
      "requires": [{"kind": "evidence", "id": "EV-T2-gap-demonstrated"}, {"kind": "decision", "id": "DEC-T3-amendment"}],
      "effects": {"kind": "write", "paths": []},
      "acceptanceIds": ["AC2", "AC3", "AC6", "AC12"],
      "evidenceIds": ["EV-T3-red-green"],
      "agentRoles": ["engineer"]
    },
    {
      "id": "T4", "stage": "research", "status": "pending", "blockedBy": [],
      "requires": [],
      "effects": {"kind": "read", "paths": ["README.md", "CHANGELOG.md", ".scratch/tool-metadata/spec.md"]},
      "acceptanceIds": ["AC1", "AC2", "AC3", "AC4", "AC5", "AC6", "AC7", "AC8", "AC9", "AC10", "AC11", "AC12", "AC13"],
      "evidenceIds": ["EV-T4-codereview"],
      "agentRoles": ["code-reviewer"]
    },
    {
      "id": "T5", "stage": "research", "status": "pending", "blockedBy": [],
      "requires": [],
      "effects": {"kind": "read", "paths": ["README.md", "CHANGELOG.md", ".scratch/tool-metadata/spec.md"]},
      "acceptanceIds": ["AC1", "AC2", "AC3", "AC4", "AC5", "AC6", "AC7", "AC8", "AC9", "AC10", "AC11", "AC12", "AC13"],
      "evidenceIds": ["EV-T5-critic"],
      "agentRoles": ["critic"]
    }
  ]
}
```

## T1 — Reconcile wording and documentation (engineer, implementation)

- Objective: apply the five design fixes to `README.md`/`CHANGELOG.md`; record the R12 substitution table verbatim in the task handoff for the coordinator's tracker lane.
- Dependencies/inputs: none; evidence supplied in this spec (parent spec, ticket digest, shipped-behavior anchors).
- Write set: `README.md`, `CHANGELOG.md` only. Prohibited: any `.go` file, `.scratch/tool-metadata/spec.md`, config, gate/state files.
- RED-equivalent (run before edits, capture output as EV-T1-red-grep): `grep -n "pins only\|pinned tool only\|no destructive hint\|open-world discovery" README.md CHANGELOG.md` returns the five contradiction sites listed in design fixes 1–5; absence of any site after edits, plus presence of the reconciled phrases, is the GREEN oracle.
- Deliverable: minimal docs diff limited to the five sites, the built-in CHANGELOG entry, the defaults-opening/risk sentence, and the exceptions intro; EV-T1-docs-diff = `git diff --stat` + diff.
- Validation: the RED/GREEN grep oracle above, re-run post-edit; `git diff --check` exit 0. Failure mode: a site found post-edit that contradicts shipped behavior, or an edit touching code — task fails, docs revert to HEAD, no partial PASS. Rollback: `git checkout -- README.md CHANGELOG.md` in the engineer's working tree before delivery (coordinator lane owns any committed revert).
- Decisions log: `[AUTO-DECISION]` entries from the evidence region are recorded by the coordinator in the authorized decisions log; the engineer reports failures/blockers verbatim, never silent scope cuts.
- Acceptance: AC1, AC4, AC5, AC9, AC13. Success requires every required check exit 0; otherwise the task is unsuccessful/blocked, not conversationally passed.

## T2 — Final validation battery and AC1–AC13 evidence artifact (engineer/integration owner, verification)

- Objective: run the focused set then the final battery, map every AC/GH item to current results, and write the evidence artifact.
- Dependencies: T1 complete (EV-T1-docs-diff).
- Focused commands (exact patterns): `go test ./cmd/mcp-bridge -run '^TestServeHybridMetadata' -count=1`; `go test ./internal/config ./internal/service -run '^TestProgressiveMetadata' -count=1`; `go test ./internal/storage -run '^(TestSnapshotV1|TestSnapshotV2MetadataIntegrity)' -count=1`. A focused failure is recorded verbatim and routes to T3 only if it demonstrates an uncovered AC (test defect vs shipped defect distinguished in the artifact; a shipped-code defect is BLOCKED to the coordinator/planner, never fixed by production edits in this slice).
- Final battery (exact, sequential, each exit recorded): `go test ./...`; `go test -race ./...`; `go vet ./...`; `go test -coverpkg=./... -covermode=atomic -coverprofile=coverage.out ./...`; `go run ./cmd/covcheck`. The coverage profile is generated fresh in this run; covcheck must prove SOURCE-LINE ≥90%.
- Gap analysis: for each AC1–AC13 and each GH124–128 item, cite the asserting test(s) by exact name from the focused/final runs. Any AC with no asserting test is a demonstrated gap (EV-T2-gap-demonstrated) triggering T3; “code exists” without an assertion does not count as coverage.
- Rollback proof: record `git diff --stat` showing only README/CHANGELOG changed, and rehearse docs revert on a disposable copy (`git show HEAD:README.md` diff) without altering the delivered tree.
- Gemini: record actual client version/policy observation if safe access exists; otherwise the exact NOT RUN limitation. Never claim prompt reduction.
- Write set: the evidence artifact (W14 fresh naming) and the disposable `coverage.out`. Delete `coverage.out` after covcheck if it is untracked clutter; retain its producer command and numeric result in the artifact.
- Failure modes: any battery command non-zero, covcheck <90%, stale profile reused, or an AC mapped without an asserting test — the artifact records FAIL for that AC and closure is BLOCKED; no weakened assertions to obtain GREEN.
- Acceptance: AC1–AC13. Success requires all commands exit 0 and SOURCE-LINE ≥90% in the current run.

## T3 — Conditional test additions (engineer, implementation; dormant unless triggered)

- Trigger (explicit, both required): (a) EV-T2-gap-demonstrated names a specific AC/GH item with no asserting test in the current battery, and (b) DEC-T3-amendment: a coordinator amendment naming exact test file(s)/test name(s) from the existing focused set (e.g. the named `serve_hybrid_metadata_*_test.go`, `tool_metadata_test.go`, `snapshot_v1_compat_test.go` files). Without both, T3 closes as not-triggered citing EV-T2-battery; `effects.paths` stays empty until the amendment supplies exact paths. The stale pre-`6be54ae` test-file claim is not reopened.
- RED/GREEN: the new/strengthened test must fail on current shipped behavior for the right reason before any test-only edit counts as progress (doc/evidence slice: RED is the failing AC-mapping check in T2); same test GREEN after; no weakened assertions, no production edits.
- Forbidden: production code changes of any kind; if the gap proves to be a shipped-code defect, T3 stops and reports BLOCKED with the failing assertion — fixing it needs a new planner revision and owner authority.
- Acceptance: AC2, AC3, AC6, AC12 (as narrowed by the amendment). Failure mode: amendment absent, trigger absent, or RED not observed — task unsuccessful/not-triggered as applicable, never silently expanded.

## T4/T5 — Independent review tasks (read-only research)

- T4 (`code-reviewer`) and T5 (`critic`): `blockedBy` is `[]` explicitly on both; critic-after-code-reviewer ordering is sequence-gated by the coordinator binding the CodeReviewer observation, never a task-graph edge. Each reviews the assembled candidate (docs diff + evidence artifact) against this spec and the parent AC1–AC13; neither edits files. Inputs: this specification, EV-T1-docs-diff, EV-T2-battery, EV-T2-evidence-artifact.
<!-- specdd:tasks:end -->

<!-- specdd:envelope:start -->
# Envelope and authority

- Authorized write set: `README.md`, `CHANGELOG.md` (T1); `.omp/artifacts/tool-metadata-closure-ac1-13-evidence.md` per W14 fresh naming and disposable `coverage.out` (T2); exact test files only via T3 amendment.
- External effects: coordinator lane applies the R12 substitutions to GH124.1, GH126.4, GH127.1/127.3/127.5 issue text under existing tracker authority and records URL/timestamp; if that authority is unavailable the evidence artifact records the exact pending text and closure remains blocked — the engineer does not fabricate tracker edits.
- Prohibited: production `.go` changes (except none — T3 is test-only), `.scratch/tool-metadata/spec.md`, config/gate/execution-state edits by the engineer, #167, registry/deploy/image actions, secrets handling, branch creation (main only, git-master delivery lane).
- Parent spec and shipped behavior (#138/#162) are fixed inputs; conflicts between stale wording and shipped behavior resolve in favor of shipped behavior per R12, never by rewriting behavior.
<!-- specdd:envelope:end -->

<!-- specdd:status:start -->
Status: DRAFT. Spec `tool-metadata-closure`, revision **r1**. Objective: close GH124–128 by reconciling wording/docs to shipped #138/#162 behavior and certifying unchanged AC1–AC13 with one current evidence battery — no production rewrite.
<!-- specdd:status:end -->

cells

<!-- specdd:acceptance:start -->
# Acceptance criteria (parent AC1–AC13, meanings unchanged)

- **AC1** (R1,R7,R8,R12): built-ins list correct classifications; discovery/description cause zero upstream operations. Observable: `TestServeHybridMetadataBuiltinAnnotations` passes and docs state explicit false/false — verified by T2 wire test + T1 docs.
- **AC2** (R2,R3,R9): every server/path preserves supported description/title/icons/annotations/_meta/output schema through catalog/persist/restart/describe/direct pins — `TestServeHybridMetadataSourceRoundTrip`, `TestSnapshotV2MetadataIntegrity`, snapshot-v1 compat tests pass in the current battery.
- **AC3** (R2,R3,R4,R7,R12): scalar normalization disclosed; pointer nil/false/true and annotation absence retained; omitted patches inherit, explicit false overrides — metadata/progressive parity test tables pass.
- **AC4** (R4,R7,R12,R13): one server's defaults affect only its pins and eligible unpinned tools; exact mixed-service exception wins; other server/unpinned-or-built-in/generic scope per R12 — `TestServeHybridMetadataServerDefaults`, `TestServeHybridMetadataExactToolExceptions`, `TestProgressiveMetadataEligibility` pass; docs no longer say pin-only.
- **AC5** (R4,R5,R9,R12): source/default/tool provenance distinct and equal in describe/list; removal restores current prior layer; no name/schema/auth/initialize change — layer/removal wire tests pass; exceptions-entry wording reconciled.
- **AC6** (R3,R5,R6): source/default/tool-only changes publish/remove fields and update revision without schema/routing change — refresh/reload/re-list tests pass.
- **AC7** (R4,R5,R6,R9): real reload/departure/restart retain current layers with no resurrection; delayed startup pin visibility unchanged — lifecycle/restart tests pass.
- **AC8** (R6,R7,R11): invalid/default/tool/target/discovery/persist failures reject atomically with redacted actionable reporting and no partial success — negative/config tests pass; no new events introduced.
- **AC9** (R3,R7,R11): dubious supported hints survive without heuristics; docs cover advisory/normalization/precedence/operator risk — fixture tests pass and T1 docs sweep is clean.
- **AC10** (R9,R15): existing configs/legacy/coexistence/auth/routing pass; legacy usable without invented claims; strict format compatibility proved — full suite + snapshot-v1 tests pass; diff touches no code.
- **AC11** (R8,R10): retained list/describe-call/controlled reload/restart wire evidence over the real HTTP seam; zero mutable real-upstream probes — counters and seam tests in the current run.
- **AC12** (R10,R14,R15): all prescribed full checks pass; covcheck proves SOURCE-LINE ≥90% from a fresh atomic profile; RED/GREEN references recorded; no narrowed assertions — exact commands/exits in the evidence artifact.
- **AC13** (R8,R9,R11,R13,R14): no trust/new-telemetry/transport change; docs/policy boundary correct; Gemini actual-version observation recorded or exact NOT RUN limitation stated — diff audit + artifact record.

<!-- specdd:ticket-correspondence:start -->
AC1 => 06-integrated-acceptance-and-release-evidence.md#AC-1 [R1]
AC2 => 06-integrated-acceptance-and-release-evidence.md#AC-2 [R2]
AC3 => 06-integrated-acceptance-and-release-evidence.md#AC-3 [R3]
AC4 => 06-integrated-acceptance-and-release-evidence.md#AC-4 [R4]
AC5 => 06-integrated-acceptance-and-release-evidence.md#AC-5 [R5]
AC6 => 06-integrated-acceptance-and-release-evidence.md#AC-6 [R6]
AC7 => 06-integrated-acceptance-and-release-evidence.md#AC-7 [R6]
AC8 => 06-integrated-acceptance-and-release-evidence.md#AC-8 [R11]
AC9 => 06-integrated-acceptance-and-release-evidence.md#AC-9 [R3]
AC10 => 06-integrated-acceptance-and-release-evidence.md#AC-10 [R9]
AC11 => 06-integrated-acceptance-and-release-evidence.md#AC-11 [R10]
AC12 => 06-integrated-acceptance-and-release-evidence.md#AC-12 [R10]
AC13 => 06-integrated-acceptance-and-release-evidence.md#AC-13 [R8]
<!-- specdd:ticket-correspondence:end -->
<!-- specdd:acceptance:end -->

<!-- specdd:evidence:start -->
# Evidence and uncertainty

VERIFIED (supplied/observed read-only): parent spec `.scratch/tool-metadata/spec.md` carries AC1–AC13 and R1–R11 with the meanings retained above; shipped commits `148aeff`/`6be54ae`/`1c6ef7f` on HEAD `5c685b2`; README built-in table already shows search/describe `destructiveHint:false`/`openWorldHint:false` while `CHANGELOG.md` “Built-in tool annotations” still says open-world/no-hint (design fix 1); README defaults opening says “pins only” while a later paragraph states unpinned application (fix 2); README exceptions intro says “that one pinned tool only” while the following paragraph admits unpinned entries (fix 3); CHANGELOG exceptions/defaults entries say pin-only (fixes 4–5); focused test names exist at the seams cited in T2 (cmd/mcp-bridge `TestServeHybridMetadata*`, internal/service `TestProgressiveMetadata*`, config eligibility, storage `TestSnapshotV1*`/`TestSnapshotV2MetadataIntegrity`).

[AUTO-DECISION]: Evidence artifact path is `.omp/artifacts/tool-metadata-closure-ac1-13-evidence.md` with W14 fresh-name fallback — why: planner-selected, single consolidated artifact per R14; consequence: actual filename recorded in receipt when the discriminator applies.
[AUTO-DECISION]: Correspondence anchors target `06-integrated-acceptance-and-release-evidence.md#AC-1`…`#AC-13` in the lint tickets directory — why: that ticket is the existing AC1–AC13 coverage ticket; consequence: the coordinator must supply a tickets directory whose file carries line-lead `AC-n` anchors (materialize/rename before bind-time lint admission; gating `ticket-correspondence-unanchored` otherwise) — flagged for critic/coordinator, not an engineeer task.
[AUTO-DECISION]: Tracker (GH issue) wording edits are a coordinator-lane external effect, recorded in the evidence artifact — why: engineer write set is repo files; consequence: closure claim requires the recorded applied text/URL.
[AUTO-DECISION]: Observability is a documented exception (no runtime surface changes) — see observability region; consequence: no new signals, existing reporting verified unchanged by the battery.

UNKNOWN (non-blocking unless T2 proves otherwise): (1) lifecycle AC-to-test mapping completeness — resolved by T2's per-AC assertion citation; an unmapped AC triggers T3 or BLOCKED. (2) Evidence freshness — resolved only by the T2 current run at its recorded HEAD; historical claims never substitute. (3) Gemini safe access/version/policy — recorded as observation or exact NOT RUN in T2; never a core-test waiver. (4) Lint tickets-directory materialization (see AUTO-DECISION above) — coordinator resolves before admission.
<!-- specdd:evidence:end -->

<!-- specdd:observability:start -->
# Observability (section 7)

Documented exception — this slice changes no runtime component. Checklist disposition per affected surface (none affected):

- Logging: no new/modified log events, schema, severity policy, or fields. Existing finite JSON stdout logging, typed config diagnostics, and redaction are unchanged; T2's AC8/AC12 battery (full suite incl. logging-contract tests) proves no regression. Reason: docs/evidence-only diff verified by `git diff --stat`. Consequence: operators see identical signals; no migration.
- Loki: log shipping/collection path, labels, retention, and ingestion-failure handling are untouched (existing path). Exception reason: no emission change. Consequence: no new label cardinality or delivery risk.
- Prometheus: scrape path, existing metrics (incl. request counters/readiness), buckets, and bounded labels unchanged; no new metrics. Exception reason: no runtime behavior change. Consequence: dashboards/alerts built on existing signals remain valid.
- Operations/verification: no new dashboards or alerts are created, and none are claimed. Failure visibility for this slice is the T2 evidence artifact itself: every command, exit code, covcheck figure, and failure-mode outcome is recorded against AC8 (failure reporting unchanged), AC12 (battery + coverage), and AC13 (no new telemetry), owned by T2. A failed gate is visible as a recorded FAIL/BLOCKED in the artifact — never a silent pass.
- Transport/context boundary: untouched; no transport or session change, so no request-ID/correlation handling is re-specified. No credentials, tokens, or sensitive payloads are logged or written to the evidence artifact (redacted identifiers only).
<!-- specdd:observability:end -->

<!-- specdd:release:start -->
# Release and recovery

Deployment/migration order: not applicable to runtime — no code, schema, config, or image change ships. Delivery is the normal main-branch commit of `README.md`/`CHANGELOG.md` (+ coordinator tracker edits); the evidence artifact lives under `.omp/artifacts/` as an execution record, not a deployed asset. Issue closure (GH124–128) happens only after T1+T2 green, reviews recorded, and delivery verified.

Failure modes and rollback:

| Phase | Failure mode | Rollback / recovery |
|---|---|---|
| T1 docs | Post-edit sweep still finds a contradiction, or diff touches code | Revert docs files to HEAD (`git checkout -- README.md CHANGELOG.md` pre-delivery; git-master revert post-delivery); production was never touched, so rollback restores prior wording only and reopens the slice — no state migration involved |
| T2 battery | Any command non-zero, race failure, or covcheck <90% | No release occurs; artifact records FAIL verbatim; docs commit is withheld or reverted; a shipped-code defect is BLOCKED to planner/owner, never patched inside this slice |
| T2 evidence | Stale profile or existing artifact path | Regenerate fresh profile in-run; W14 discriminator naming; never overwrite prior evidence |
| T3 conditional | Trigger/amendment missing, or RED not observed | T3 closes not-triggered/unsuccessful; no test files change |
| Tracker lane | GH edit authority unavailable | Exact pending substitution text recorded; tickets remain open; no false closure claim |
| Gemini | No safe access | Exact NOT RUN limitation recorded; core wire acceptance stands on T2 battery |

Irreversible steps: none. Ticket closure is reversible via tracker reopen if evidence is later invalidated.
<!-- specdd:release:end -->

<!-- specdd:critic:start -->
# Critic handoff

Highest-risk assumptions/decisions for review:

1. Shipped-behavior accuracy of the reconciled scope sentences (R12/126.4, 127.1/127.3/127.5): defaults/exceptions apply to pinned and eligible unpinned tools via describe/explicit exposure (#162), including pins-less servers. Counterexample to probe: any path (generic `call_tool`, built-ins, other servers) where the new wording overclaims.
2. Built-in sentence (fix 1): search/describe are closed-world false/false per #138 and the README table; `call_tool` open-world wording must survive untouched.
3. Evidence freshness and mapping (R14): T2 must cite an asserting test per AC from the current run; “code present” (matrix C) is not coverage. Probe stale-profile reuse and race/coverage sufficiency.
4. Correspondence materialization: the lint tickets directory must contain `06-integrated-acceptance-and-release-evidence.md` with line-lead AC-1…AC-13 anchors before bind-time admission; verify the coordinator lane supplies it (evidence region AUTO-DECISION).
5. T3 dormancy: conditional tests only on a demonstrated gap plus amendment; a shipped-code defect must BLOCK, not be patched or silently scoped out.
6. Observability exception adequacy: no-runtime-change claim must be proved by the docs-only diff; AC8/AC12/AC13 bindings checked.

Missing-coverage targets: per-AC assertion mapping (T2), post-edit contradiction sweep (T1), rollback rehearsal record (T2), Gemini NOT RUN exactness (T2). Review targets: the five design fixes verbatim, the task projection's stage/status/effects conformance, and review-task graph shape (`blockedBy []` on both, sequence-gated ordering).
<!-- specdd:critic:end -->

<!-- specdd:ledger:start -->
- History ledger: .omp/plans/spec-history/tool-metadata-closure.jsonl
<!-- specdd:ledger:end -->
