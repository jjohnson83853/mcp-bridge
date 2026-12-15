<!-- specdd:requirements:start -->
# Tool-metadata closure — Requirements

Spec ID: `tool-metadata-closure`; revision **r2** (see status region). Ticket digest: GH #124–#128, milestone `tool-metadata`, parent #159; implementation HEAD `5c685b2` (commits `148aeff`, `6be54ae`, `1c6ef7f` already on main); GH123 CLOSED. Requirements source is the parent specification `.scratch/tool-metadata/spec.md` (METADATA-r4 requirements, AC1–AC13), which this closure slice does not alter. The parent R1–R11 and AC1–AC13 meanings are retained unchanged; R12–R15 below are the closure-slice obligations that reconcile wording, documentation, and evidence to the shipped behavior (#138 built-in hints, #162 eligible-unpinned defaults/exceptions).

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
- R13 — Documentation contradictions fixed in `README.md` and `CHANGELOG.md` so docs match shipped behavior: (a) built-in annotations described for **all six** bridge-owned tools, with search/describe as closed-world explicit false hints, not open-world/no-hint and not a three-tool scope; (b) defaults/exceptions described as applying to pinned and eligible unpinned tools **in `describe_tool`/`search_tools` regardless of `expose_tools` declaration, and in the projected descriptor on explicit exposure**, not pin-only and not exposure-only — this covers the README defaults opening, the later defaults paragraph (including the pins-less sentence and the risk sentence), the README exceptions introduction, the later exceptions paragraph, and both CHANGELOG entries. Internal doc consistency sweep: no remaining `pins only`/`pinned tool only`/`no destructive hint`/open-world-discovery claims for built-ins, defaults, or exceptions, no `three bridge-owned` scope, and no exposure-conditional defaults/exceptions scope statement (generic `call_tool` open-world wording and non-metadata `expose_tools` declaration wording elsewhere are correct and retained).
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

Shipped-behavior anchors for the describe/search scope (verified at HEAD `5c685b2`): `describe_tool` derives effective metadata for an unpinned binding from the configured defaults/exact patches (`internal/service/tools.go`, unpinned branch calling `deriveToolMetadata`); `search_tools` read-only values come from `effectiveReadOnlyHint`, which likewise derives configured patches for unpinned bindings (`internal/service/tool_metadata.go`); `expose_tools` projection applies the same derivation to an interested/exposed target (`internal/service/projection.go`). Exposure is therefore one application path, not the condition for application.

1. `CHANGELOG.md` “Built-in tool annotations” entry: replace “The three bridge-owned tools … read-only, idempotent, open-world discovery (no destructive hint)” with **six-tool scope**: all six bridge-owned tools returned by `renderBuiltinDescriptors` (`internal/service/tools.go:335` — `search_tools`, `describe_tool`, `call_tool`, `retrieve_result`, `expose_tools`, `list_catalog`) declare standard annotations; `search_tools`/`describe_tool` are read-only, idempotent, closed-world with explicit `destructiveHint:false` and `openWorldHint:false`; `call_tool` remains potentially mutating/destructive, non-idempotent, open-world; the other three keep their shipped classifications (`retrieve_result` read-only/idempotent false/false; `expose_tools` not read-only, `destructiveHint:false`, idempotent, `openWorldHint:false`; `list_catalog` read-only/idempotent, false/false) and must not be folded into the search/describe sentence. The required scope token is “six bridge-owned tools”. This matches the README classification table, the README “six bridge built-ins” projection paragraph, and the existing correct “Explicit discovery-tool advisory hints” Changed entry.
2. `README.md` “Server metadata defaults” — **three sites**: (a) opening (“applied to that server's configured pins only”): replace with pinned-plus-eligible-unpinned wording per R12/126.4; (b) later paragraph (“Defaults apply to the owning server's pins and to that server's unpinned tools when declared through `expose_tools`” and “they apply if an unpinned tool from that server is declared through `expose_tools`”): replace the exposure condition with describe/search scope — defaults apply to the owning server's pinned tools and eligible unpinned tools consistently in `describe_tool` and `search_tools` regardless of `expose_tools` declaration, and the same effective view is projected on explicit exposure; a pins-less server's defaults are retained and so apply. The required later-paragraph phrase is “consistently in `describe_tool` and `search_tools`”; (c) risk sentence in that paragraph (“misclassifies every pinned tool of a mixed read/write server”): broaden to misclassifying pinned and default-eligible unpinned tools of a mixed server (required phrase “pinned and default-eligible unpinned tools”).
3. `README.md` “Exact-tool exceptions” — **two sites**: (a) introduction (“for that one pinned tool only”): replace with exact-tool wording covering a configured pin or an eligible unpinned tool targeted on the same server; (b) later paragraph (“An unpinned entry is accepted without declaring the tool; when a caller explicitly declares that tool through `expose_tools`, its patch is layered above defaults…”): replace the exposure condition with describe/search scope — the patch is layered above defaults for that eligible unpinned target consistently in `describe_tool` and `search_tools` regardless of declaration, and the same layering is projected on explicit exposure (required phrase “consistently in `describe_tool` and `search_tools`”). The intervening sentence admitting entries for any valid same-server raw tool including an unpinned one is retained.
4. `CHANGELOG.md` “Exact-tool metadata exceptions” entry (“Entries must name tools pinned on the same server”): replace with the 127.1/127.5 reconciled target rule (accepted candidate tool or configured pin on the same server; unknown or cross-server targets reject atomically).
5. `CHANGELOG.md` “Server-scoped metadata defaults” entry (“to that server's configured pins only”): replace with the 126.4 pinned-plus-eligible-unpinned wording, stated for `describe_tool`/`search_tools` and explicit exposure.
6. Consistency sweep over both files for the superseded phrases enumerated in the T1 oracle (forbidden list F1–F10), including the exposure-conditional later-paragraph phrases, the risk sentence, and the three-tool built-in scope; only correct generic-dispatch open-world statements and non-metadata `expose_tools` declaration statements may remain.

## Evidence artifact (R14)

Planner-selected artifact: `.omp/artifacts/tool-metadata-closure-ac1-13-evidence.md` (fresh-per-run W14 naming: if the path exists, the engineer uses `<base>-<sha256-prefix>-<UTC-compact-timestamp>.md` with a monotonic `-2`/`-3` discriminator and records the actual path in the receipt; never overwrite). Contents, all from the current run at the recorded HEAD: (i) AC1–AC13 × GH124–128 item mapping table (item → reconciled wording → test name(s) → command → exit → result), where each cited test is accompanied by the specific assertion(s) relied on — a test name without its asserted sub-obligation does not count; (ii) the five final-battery commands with exit codes; (iii) covcheck SOURCE-LINE figure and the profile producer command (fresh profile generated in the same run, never a reused stale `coverage.out`); (iv) race result; (v) RED/GREEN references (pre-fix failing doc/evidence checks and post-fix passes; historical slice RED/GREEN cited as history, not current proof); (vi) rollback rehearsal result (docs diff reverts cleanly; production untouched); (vii) Gemini observation bound to actual version/policy, or the exact NOT RUN access limitation; (viii) issue-wording application record per R12 (applied text + issue URL, or pending).

## Interfaces and contracts

No code interfaces change. Publications affected: `README.md`, `CHANGELOG.md`, the evidence artifact, and (coordinator lane) GH124/126/127 issue bodies. T3 conditional test changes, if triggered, target only existing focused test files named in the amendment; production files remain prohibited.

## W09E anchored risk evidence

- Lifecycle: producers = GH124–128 wording and README/CHANGELOG; consumers = operators/clients reading advisory hints; invalidation = this slice's substitution. Counterexample considered: a reader following the pin-only defaults opening would conclude an already-shipped unpinned default has no effect, and the later paragraph contradicts it — the fix removes the contradiction at its opening (root), not only the matrix row. Failure transition: if validation (T2) fails, docs edits do not ship with a PASS claim; evidence artifact records the failure verbatim.
- Shared state: single sequential engineer writer for docs+evidence; coordinator is read-only on these files during execution. Counterexample: concurrent coordinator/engineer edits to README would interleave; prohibited by the envelope.
- Contract: R12–R15 added without altering parent R1–R11/AC1–AC13 meanings; every R maps to AC coverage in the projection; wording substitutions are explicitly reconciliations (#138/#162), not claimed literal equivalences.
- Authority: no production write, no parent-spec edit, no #167, no registry/deploy; tracker edits need existing coordinator authority and are recorded, never assumed. Stale-bound state grants nothing.
- Observability: see observability region (documented exception, no runtime change).
- Repair closure: the invariant is “every public statement of built-in/default/exception scope matches shipped wire behavior”; the sweep in fix 6 and the T1 per-site oracle check the class, not only the five listed sentences. Adjacent cases checked: CHANGELOG defaults entry, exceptions entry, built-in entry (scope corrected to six), README defaults opening, README defaults later paragraph incl. pins-less sentence, README risk sentence, README exceptions intro, README exceptions later paragraph. Inapplicable: code-level lifecycle transitions (no code change) — covered by T2's unchanged test battery.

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
      "acceptanceIds": ["AC2", "AC3", "AC4", "AC6", "AC12"],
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

- Objective: apply the six design fixes to `README.md`/`CHANGELOG.md`; record the R12 substitution table verbatim in the task handoff for the coordinator's tracker lane.
- Dependencies/inputs: none; evidence supplied in this spec (parent spec, ticket digest, shipped-behavior anchors).
- Write set: `README.md`, `CHANGELOG.md` only. Prohibited: any `.go` file, `.scratch/tool-metadata/spec.md`, config, gate/state files.
- RED/GREEN oracle — **per-site assertions, no line-count claim** (replaces the r1 single-pattern grep, which returned four lines for five fixes because two forbidden phrases share one CHANGELOG line and the exceptions-target phrase matches none of its alternatives):
  - *Absence checks F1–F10* (each must be **present before edits (RED)** and **absent after edits (GREEN)**), run file-scoped with fixed strings (`grep -Fq -- '<phrase>' <file>` wrapped as `! grep -Fq -- '<phrase>' <file>` / if-present-then-FAIL):
    - F1 `CHANGELOG.md`: `The three bridge-owned tools`
    - F2 `CHANGELOG.md`: `open-world discovery (no destructive hint)`
    - F3 `README.md`: `that server's configured pins only`
    - F4 `README.md` (defaults later paragraph): `when declared through \`expose_tools\`; their winning paths report`
    - F5 `README.md` (pins-less sentence): `declared through \`expose_tools\`. **Risk:**`
    - F6 `README.md` (risk sentence): `misclassifies every pinned tool of a`
    - F7 `README.md` (exceptions intro): `for that one pinned tool only`
    - F8 `README.md` (exceptions later paragraph): `when a caller explicitly declares`
    - F9 `CHANGELOG.md` (exceptions entry): `Entries must name tools`
    - F10 `CHANGELOG.md` (defaults entry): `to that server's configured pins only.`
  - *Presence checks P1–P6* (each must be **absent before edits (RED)** and **present after edits (GREEN)**), run as plain `grep -Fq -- '<phrase>' <file>` requiring exit 0:
    - P1 `CHANGELOG.md`: `six bridge-owned tools`
    - P2 `CHANGELOG.md` built-in entry: `openWorldHint:false` (supporting check only; hunk mapping below is primary because other entries may contain the token)
    - P3 `README.md` defaults later paragraph: `consistently in \`describe_tool\` and \`search_tools\``
    - P4 `README.md` risk sentence: `pinned and default-eligible unpinned tools`
    - P5 `README.md` exceptions intro/later paragraph: `eligible unpinned tool` and `consistently in \`describe_tool\` and \`search_tools\``
    - P6 `CHANGELOG.md` defaults entry: `eligible unpinned`
  - *Exit-code handling (normative):* plain `grep` exits 1 when nothing matches. For absence checks that exit 1 is the **expected GREEN outcome** and must be inverted by the wrapper (`! grep -Fq …` or if-then-fail) so the check's overall exit is 0 on pass and non-zero on failure; a bare grep exit 1 is never recorded as task failure for an absence check, and never as success for a presence check. For presence checks exit 0 is required and exit 1 is FAIL. The identical wrappers are run pre-edit (expected: every F-wrapper and P-check fails = RED, captured as EV-T1-red-grep with a per-site PASS/FAIL table, not a bare line count) and post-edit (expected: every check passes). Any site whose pre-edit state contradicts this table (phrase already absent/present) is recorded verbatim and the oracle basis for that site is the `git diff` hunk mapping instead — never silently dropped. Post-edit, the engineer additionally maps each diff hunk to its site (F/P ids) in the handoff; hunk mapping is primary for the built-in entry's per-tool classifications.
- Deliverable: minimal docs diff limited to the sites above (built-in entry incl. six-tool scope, defaults opening + later paragraph + risk sentence, exceptions intro + later paragraph, CHANGELOG exceptions entry, CHANGELOG defaults entry); EV-T1-docs-diff = `git diff --stat` + diff with per-hunk site ids.
- Validation: the per-site RED/GREEN oracle above, re-run post-edit with all sites PASS; `git diff --check` exit 0. Failure mode: any F-phrase still present, any P-phrase missing, a site found post-edit that contradicts shipped behavior, or an edit touching code — task fails, docs revert to HEAD, no partial PASS. Rollback: `git checkout -- README.md CHANGELOG.md` in the engineer's working tree before delivery (coordinator lane owns any committed revert).
- Decisions log: `[AUTO-DECISION]` entries from the evidence region are recorded by the coordinator in the authorized decisions log; the engineer reports failures/blockers verbatim, never silent scope cuts.
- Acceptance: AC1, AC4, AC5, AC9, AC13. Success requires every required check exit 0; otherwise the task is unsuccessful/blocked, not conversationally passed.

## T2 — Final validation battery and AC1–AC13 evidence artifact (engineer/integration owner, verification)

- Objective: run the focused set then the final battery, map every AC/GH item to current results **with the specific assertion(s) relied on**, and write the evidence artifact.
- Dependencies: T1 complete (EV-T1-docs-diff).
- Focused commands (exact patterns): `go test ./cmd/mcp-bridge -run '^TestServeHybridMetadata' -count=1`; `go test ./internal/config ./internal/service -run '^TestProgressiveMetadata' -count=1`; `go test ./internal/service -run '^(TestMetadataPinViewDescription|TestMetadataPinViewAbsentForOtherServer)' -count=1`; `go test ./internal/config -run '^TestProgressiveMetadataEligibility' -count=1`; `go test ./internal/storage -run '^(TestSnapshotV1|TestSnapshotV2MetadataIntegrity)' -count=1`. A focused failure is recorded verbatim and routes to T3 only if it demonstrates an uncovered AC (test defect vs shipped defect distinguished in the artifact; a shipped-code defect is BLOCKED to the coordinator/planner, never fixed by production edits in this slice).
- Final battery (exact, sequential, each exit recorded): `go test ./...`; `go test -race ./...`; `go vet ./...`; `go test -coverpkg=./... -covermode=atomic -coverprofile=coverage.out ./...`; `go run ./cmd/covcheck`. The coverage profile is generated fresh in this run; covcheck must prove SOURCE-LINE ≥90%.
- Gap analysis: for each AC1–AC13 and each GH124–128 item, cite the asserting test(s) by exact name **and the assertion(s) that cover the claimed sub-obligation**. Any AC/sub-obligation with no asserting test is a demonstrated gap (EV-T2-gap-demonstrated) triggering T3; “code exists” without an assertion does not count as coverage. Two presumptive gaps T2 must confirm or refute with an assertion quote: (i) AC2 durable-**restart** preservation end-to-end (no restart test was identified at HEAD in planner evidence; storage save/load and pinned wire tests do not assert a process restart); (ii) AC4 `describe_tool`/`search_tools` effective application to a never-exposed eligible unpinned tool on the wire (unit-level derivation parity and exposed-projection tests do not assert that wire path). `TestProgressiveMetadataEligibility` may be cited only for config retention of a pins-less exact selector, never for application.
- Rollback proof: record `git diff --stat` showing only README/CHANGELOG changed, and rehearse docs revert on a disposable copy (`git show HEAD:README.md` diff) without altering the delivered tree.
- Gemini: record actual client version/policy observation if safe access exists; otherwise the exact NOT RUN limitation. Never claim prompt reduction.
- Write set: the evidence artifact (W14 fresh naming) and the disposable `coverage.out`. Delete `coverage.out` after covcheck if it is untracked clutter; retain its producer command and numeric result in the artifact.
- Failure modes: any battery command non-zero, covcheck <90%, stale profile reused, or an AC mapped without an asserting test — the artifact records FAIL for that AC and closure is BLOCKED (or routes to T3 under its trigger); no weakened assertions to obtain GREEN.
- Acceptance: AC1–AC13. Success requires all commands exit 0 and SOURCE-LINE ≥90% in the current run.

## T3 — Conditional test additions (engineer, implementation; dormant unless triggered)

- Trigger (explicit, both required): (a) EV-T2-gap-demonstrated names a specific AC/GH item or sub-obligation with no asserting test in the current battery — including the presumptive AC2-restart and AC4-unpinned-describe/search gaps if T2 confirms them — and (b) DEC-T3-amendment: a coordinator amendment naming exact test file(s)/test name(s) from the existing focused set (e.g. the named `serve_hybrid_metadata_*_test.go`, `tool_metadata_test.go`, `snapshot_v1_compat_test.go` files). Without both, T3 closes as not-triggered citing EV-T2-battery; `effects.paths` stays empty until the amendment supplies exact paths. The stale pre-`6be54ae` test-file claim is not reopened.
- RED/GREEN: the new/strengthened test must fail on current shipped behavior for the right reason before any test-only edit counts as progress (doc/evidence slice: RED is the failing AC-mapping check in T2); same test GREEN after; no weakened assertions, no production edits.
- Forbidden: production code changes of any kind; if the gap proves to be a shipped-code defect, T3 stops and reports BLOCKED with the failing assertion — fixing it needs a new planner revision and owner authority.
- Acceptance: AC2, AC3, AC4, AC6, AC12 (as narrowed by the amendment). Failure mode: amendment absent, trigger absent, or RED not observed — task unsuccessful/not-triggered as applicable, never silently expanded.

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
Status: DRAFT. Spec `tool-metadata-closure`, revision **r2**. Objective: close GH124–128 by reconciling wording/docs to shipped #138/#162 behavior and certifying unchanged AC1–AC13 with one current evidence battery — no production rewrite.
<!-- specdd:status:end -->

<!-- specdd:acceptance:start -->
# Acceptance criteria (parent AC1–AC13, meanings unchanged)

- **AC1** (R1,R7,R8,R12): built-ins list correct classifications; discovery/description cause zero upstream operations. Observable: `TestServeHybridMetadataBuiltinAnnotations` passes and docs state explicit false/false — verified by T2 wire test + T1 docs.
- **AC2** (R2,R3,R9): every server/path preserves supported description/title/icons/annotations/_meta/output schema through catalog/persist/restart/describe/direct pins. Asserting tests cited **per sub-obligation**: pinned wire preservation — `TestServeHybridMetadataSourceRoundTrip` (tools/list + describe for pinned `alpha__read`); durable save/load verbatim + tamper rejection — `TestSnapshotV2MetadataIntegrity` (and `TestStoreMetadataAtomicUpgrade`, snapshot-v1 compat tests for strict legacy reading); derivation fidelity/precedence incl. unmutated source and schemas — `TestProgressiveMetadataParity`; pin-view effective description/provenance — `TestMetadataPinViewDescription`, `TestMetadataPinViewAbsentForOtherServer`. **Restart sub-obligation: no asserting test identified at HEAD** (none of the above restarts the process/bridge); unless T2 cites another test with its restart assertion quoted, this is a demonstrated gap (EV-T2-gap-demonstrated) routed to T3 — AC2 is not claimed PASS on storage save/load alone.
- **AC3** (R2,R3,R4,R7,R12): scalar normalization disclosed; pointer nil/false/true and annotation absence retained; omitted patches inherit, explicit false overrides — metadata/progressive parity test tables pass.
- **AC4** (R4,R7,R12,R13): one server's defaults affect only its pins and eligible unpinned tools; exact mixed-service exception wins; other server/unpinned-or-built-in/generic scope per R12. Asserting tests cited **per sub-obligation**: pinned defaults/exceptions on the wire incl. reload removal — `TestServeHybridMetadataServerDefaults`, `TestServeHybridMetadataExactToolExceptions` (both assert pinned tools/list + describe; neither asserts an unpinned wire target); unpinned derivation equals pinned derivation, cross-server and unknown-target rejection, no revelation by config alone — `TestProgressiveMetadataParity`; effective metadata preserved through unpin/repin in the exposed projection — `TestProgressiveMetadataUnpinPreservesEffectiveMetadata`; pin-view provenance — `TestMetadataPinViewDescription`, `TestMetadataPinViewAbsentForOtherServer`; config retention for a pins-less exact selector only — `TestProgressiveMetadataEligibility` (asserts parse retains the patch with `pins: []`; it asserts **no application** and must not be cited for application). **Wire `describe_tool`/`search_tools` application to a never-exposed eligible unpinned tool: no asserting test identified at HEAD in planner evidence**; unless T2 cites one with its assertion quoted, this sub-obligation is a demonstrated gap (EV-T2-gap-demonstrated) routed to T3. Docs no longer say pin-only or exposure-only (T1 F3–F8, P3–P5).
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

VERIFIED (r2 repair evidence, HEAD `5c685b2`, read-only): (TM2-1) the r1 grep pattern matches only four lines — `README.md` defaults-opening and exceptions-intro lines, `CHANGELOG.md` defaults “pins only” line, and the single built-in line carrying both `open-world discovery` and `no destructive hint` — and misses the CHANGELOG exceptions-target sentence (“Entries must name tools pinned on the same server”); plain grep exit 1 on no-match is the expected GREEN outcome for absence checks and must be wrapper-inverted (T1 oracle F1–F10/P1–P6). (TM2-2) README defaults later paragraph conditions unpinned application on declaration through `expose_tools` (incl. the pins-less sentence and the “every pinned tool” risk sentence), and the exceptions later paragraph likewise conditions layering on explicit declaration; shipped code applies configured patches to unpinned bindings in `describe_tool` (`internal/service/tools.go` unpinned `deriveToolMetadata` branch) and in `search_tools` read-only derivation (`effectiveReadOnlyHint`, `internal/service/tool_metadata.go`) regardless of exposure, with the same derivation projected on exposure (`internal/service/projection.go`). (TM2-3) `TestProgressiveMetadataEligibility` (`internal/config/tool_metadata_test.go:484`) asserts only that a pins-less exact selector is retained by Parse with `pins: []`; `TestProgressiveMetadataParity` (`internal/service/tool_metadata_test.go:484`) asserts pinned-vs-revealed derivation equality, layer precedence, cross-server/unknown rejection, and unmutated source/schemas at unit level; `TestServeHybridMetadataSourceRoundTrip` asserts pinned wire tools/list+describe with no restart; `TestSnapshotV2MetadataIntegrity` asserts storage Save/Load verbatim + tamper rejection, not a process restart; `TestMetadataPinViewDescription`/`TestMetadataPinViewAbsentForOtherServer` assert generation pin-view effective description/provenance; `TestProgressiveMetadataUnpinPreservesEffectiveMetadata` asserts effective metadata in the exposed projection through unpin/repin, not wire describe/search for a never-exposed unpinned tool; `TestServeHybridMetadataServerDefaults`/`TestServeHybridMetadataExactToolExceptions` assert pinned wire targets incl. reload removal. No restart test and no never-exposed-unpinned wire describe/search test was identified in planner evidence. (TM2-4) `renderBuiltinDescriptors` (`internal/service/tools.go:335`) returns six annotated descriptors (`search_tools`, `describe_tool`, `call_tool`, `retrieve_result`, `expose_tools`, `list_catalog`); the CHANGELOG built-in entry's “three bridge-owned tools” scope is therefore wrong, and README itself elsewhere enumerates the same six built-ins.

[AUTO-DECISION]: Per-site oracle phrases F1–F10/P1–P6 (incl. required exact phrases “six bridge-owned tools”, “consistently in `describe_tool` and `search_tools`”, “pinned and default-eligible unpinned tools”) — why: planner-selected to make T1 RED/GREEN falsifiable per site without a line-count claim; consequence: engineer wording must contain those phrases at the named sites, and any pre-edit mismatch is recorded verbatim with hunk mapping as fallback for that site.
[AUTO-DECISION]: Evidence artifact path is `.omp/artifacts/tool-metadata-closure-ac1-13-evidence.md` with W14 fresh-name fallback — why: planner-selected, single consolidated artifact per R14; consequence: actual filename recorded in receipt when the discriminator applies.
[AUTO-DECISION]: Correspondence anchors target `06-integrated-acceptance-and-release-evidence.md#AC-1`…`#AC-13` in the lint tickets directory — why: that ticket is the existing AC1–AC13 coverage ticket; consequence: the coordinator must supply a tickets directory whose file carries line-lead `AC-n` anchors (materialize/rename before bind-time lint admission; gating `ticket-correspondence-unanchored` otherwise) — flagged for critic/coordinator, not an engineeer task.
[AUTO-DECISION]: Tracker (GH issue) wording edits are a coordinator-lane external effect, recorded in the evidence artifact — why: engineer write set is repo files; consequence: closure claim requires the recorded applied text/URL.
[AUTO-DECISION]: Observability is a documented exception (no runtime surface changes) — see observability region; consequence: no new signals, existing reporting verified unchanged by the battery.

UNKNOWN (non-blocking unless T2 proves otherwise): (1) AC2-restart and AC4-unpinned-wire-describe/search assertion completeness — planner evidence identifies no asserting test for either sub-obligation; resolved by T2 either citing an asserting test with its assertion quoted or emitting EV-T2-gap-demonstrated triggering T3; an unmapped AC triggers T3 or BLOCKED. (2) Evidence freshness — resolved only by the T2 current run at its recorded HEAD; historical claims never substitute. (3) Gemini safe access/version/policy — recorded as observation or exact NOT RUN in T2; never a core-test waiver. (4) Lint tickets-directory materialization (see AUTO-DECISION above) — coordinator resolves before admission.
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

1. Shipped-behavior accuracy of the reconciled scope sentences (R12/126.4, 127.1/127.3/127.5): defaults/exceptions apply to pinned and eligible unpinned tools via describe/search regardless of exposure, and via the projected descriptor on explicit exposure (#162), including pins-less servers. Counterexample to probe: any path (generic `call_tool`, built-ins, other servers) where the new wording overclaims.
2. Built-in sentence (fix 1): six annotated built-ins per `renderBuiltinDescriptors`; search/describe are closed-world false/false per #138 and the README table; `call_tool` open-world wording must survive untouched, and the other three built-ins must not be given search/describe classifications.
3. Evidence freshness and mapping (R14): T2 must cite an asserting test per AC/sub-obligation from the current run; “code present” (matrix C) is not coverage. Probe stale-profile reuse and race/coverage sufficiency.
4. Correspondence materialization: the lint tickets directory must contain `06-integrated-acceptance-and-release-evidence.md` with line-lead AC-1…AC-13 anchors before bind-time admission; verify the coordinator lane supplies it (evidence region AUTO-DECISION).
5. T3 dormancy: conditional tests only on a demonstrated gap plus amendment; a shipped-code defect must BLOCK, not be patched or silently scoped out.
6. Observability exception adequacy: no-runtime-change claim must be proved by the docs-only diff; AC8/AC12/AC13 bindings checked.

Repair dispositions (r1 CodeReviewer findings; planner-claimed, not independently closed):

| Finding | Root invariant | Change in r2 | Falsifiable oracle |
|---|---|---|---|
| TM2-1 [HIGH] | RED/GREEN oracle must decide each contradiction site | T1 single grep replaced by per-site absence F1–F10 + presence P1–P6 with wrapper-inverted exit handling and hunk mapping; covers all five fixes, both later paragraphs, risk sentence, exceptions-target entry, six-builtins scope | Pre-edit: every F present / P absent (recorded per site); post-edit: every F absent / P present, all wrappers exit 0 |
| TM2-2 [MEDIUM] | No public scope statement may condition defaults/exceptions on exposure while shipped describe/search apply them unconditionally | Design fix 2(b)(c) and 3(b) rewrite later defaults/exceptions paragraphs + pins-less and risk sentences to describe/search scope | F4, F5, F6, F8 absent and P3, P4, P5 present post-edit; diff hunks map to those sites |
| TM2-3 [MEDIUM] | An AC may be claimed only on tests asserting its sub-obligations | AC2/AC4 rewritten per sub-obligation (`TestProgressiveMetadataParity`, `TestMetadataPinView*`, progressive projection/wire tests); `TestProgressiveMetadataEligibility` demoted to config-retention only; AC2-restart and AC4-unpinned-wire gaps routed to T3 demonstrated-gap trigger | T2 artifact quotes the assertion for each sub-obligation or emits EV-T2-gap-demonstrated for restart / unpinned-describe-search |
| TM2-4 [MEDIUM] | Built-in scope statements must match the shipped descriptor set | Fix 1 and R13(a) corrected to all six built-ins with per-tool classifications preserved | F1 absent, P1 present; hunk shows six-tool scope without folding classifications |

Missing-coverage targets: per-AC/sub-obligation assertion mapping (T2), post-edit contradiction sweep (T1), rollback rehearsal record (T2), Gemini NOT RUN exactness (T2). Review targets: the six design fixes verbatim, the task projection's stage/status/effects conformance, and review-task graph shape (`blockedBy []` on both, sequence-gated ordering).
<!-- specdd:critic:end -->

<!-- specdd:ledger:start -->
- History ledger: .omp/plans/spec-history/tool-metadata-closure.jsonl
<!-- specdd:ledger:end -->
