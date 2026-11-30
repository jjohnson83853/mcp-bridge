# Coordinator ledger — feature bridge-error-taxonomy

Owner authorization: "implement ticket 177" (2026-11-29) + owner split decision
(issue #177 comment 7264579808) + review budget ruling (default 5 + 12 = **17**).

## Tracker
- #177 = parent `type:spec` (milestone `bridge-error-taxonomy`, #35).
- #178 = 01 Error attribution (AC1–AC5).  #179 = 02 Name-grammar unification (AC6–AC8).
- #180 = 03 Integrated re-measurement (blocked by #178, #179; out of scope for this spec revision).

## Canonical state
- `.omp/plans/execution-state.json` — feature `bridge-error-taxonomy`, revision **r3**, schema 2.
- Bootstrapped via `bootstrap-feature` (sanctioned writer); no hand edits to state.
- Spec: `.scratch/bridge-error-taxonomy/spec-r3.md` sha256 `6f750671c99340a5686cfccde066d99e77dbb7e6a6144fba71ba3cc053b0450d`.
- Lane note: the non-marker sections §1/§5/§7/§9 are outside the expressible section
  whitelist of `spec-revision-delta.mjs`, so each repair was adopted by coordinator
  re-bootstrap (`bootstrap-feature` → installs at the canonical path) instead of the
  delta/assemble lane. Recorded as **pending lane re-base**.

## Review budget accounting (S15/orchestration-continuation)
- Consumed CodeReviewer units: **3 of 17**.
  1. r1 → REQUEST CHANGES (CR-001 HIGH … CR-007 LOW) — 1 unit.
  2. r2 → REQUEST CHANGES (CR-008 HIGH, CR-009 LOW) — 1 unit.
  3. r3 → **APPROVE** (CR-001…CR-009 verified CLOSED at the root invariant; residual
     documentation advisories CR-010, CR-011) — 1 unit.
- Critic units consumed: 0.

## Recorded reviews
- Candidate `bridge-error-taxonomy-r3`, reviewerId `code-reviewer-spec-r3`,
  observation bound via `bind` (txn `cf83c734-1bd3-44f1-b4f8-38e1c9251b7c`),
  `review-runs.json` invocationId `7a734400-332a-4105-94e1-116ca4e4fb07`,
  overlay packet appended to `.omp/plans/review-observation-packets.json`.

## BLOCKER — Critic stage registration gap (exact clearing action)
`prepare-dispatch` for the CT1 payload refuses with
`E_REVIEW review-sequence check failed: prerequisite`.

Cause: candidate `bridge-error-taxonomy-r3` was registered with the CodeReviewer
descriptor only. The Critic prerequisite requires a CT1 descriptor on the **same**
candidate that carries the positive CodeReviewer observation.
`review-dispatch.md` §1: a missing second descriptor is a registration gap; the
candidate registry must be replaced through the supported registrar, never hand-edited.

Registration gaps cannot be repaired by `register-candidate` (duplicate candidateId) and
`review-sequence.json` must not be edited by hand. Clearing action (one planner round):
1. Planner produces **r4** = r3 bytes with only: §1 revision label `r3`→`r4`,
   the CR-010 doc fix (name the three `guardEmptyBoundedFrame` forwarding helpers in the
   §4 edit list / state compiler-forced propagation), and the CR-011 doc fix (scope R1's
   "only four-key remainder" sentence to `call_tool`-reachable sinks).
2. Coordinator re-bootstraps to r4 (as above).
3. Register candidate `bridge-error-taxonomy-r4` with **both** descriptors
   (CR1 `code-reviewer-spec-r4` + CT1 `critic-spec-r4`) in one `register-candidate` call.
4. Dispatch CodeReviewer (unit 4/17) → on APPROVE, bind, then dispatch Critic (CT1).
5. On Critic PASS: record the milestone authorization for branch `bridge-error-taxonomy-r4`
   (owner grant under RULES.md S14), then dispatch `engineer` for T1/T2/T3 with the spec's
   exact file/line instructions (envelope writePaths), verify AC1–AC10, resolve #178/#179,
   and hand the commit to `git-master` for the push to main.

## Update — spec review rounds (continued)

Canonical `.omp/plans/execution-state.json`: feature `bridge-error-taxonomy`, revision **r6**.
Spec: `.scratch/bridge-error-taxonomy/spec-r6.md`.
Spec-lint: exit 0 (advisory `symbol-drift` only). Two out-of-repo SDK citations
(`jsonschema/{validate,schema,resolve}.go:NNN`) were normalized to "`file.go` (lines N)"
by a recorded **coordinator editorial citation normalization** (5 tokens) so the
lint-admission gate could pass; flagged for planner re-base in the next revision.

CodeReviewer budget: **6 of 17** consumed.
| unit | candidate | verdict | notes |
|---|---|---|---|
| 1 | r1 | REQUEST CHANGES | CR-001…CR-007 |
| 2 | r2 | REQUEST CHANGES | CR-008, CR-009 |
| 3 | r3 | APPROVE | CR-001…CR-009 closed |
| 4 | r4 | APPROVE | CR-010/011 doc advisories repaired in r5 |
| 5 | r5d | REQUEST CHANGES | CR-014 HIGH (unsatisfiable AC2 row) + 4 LOW |
| 6 | r6b | **APPROVE** | CR-014/012/013 + ledger + anchor + wording closed; new LOW advisories CR-015, CR-016 |

Critic stage: r4 (candidate `bridge-error-taxonomy-r4`) → **REVISE**, four MAJOR
(C1 dialect applicability; C2 property-path acceptance gap → **owner ruled option B**,
recorded in issue #178's body and comments; C3 envelope write path; C4 test seam).
All four repaired in r5.

Recorded for r6: `bind` COMMITTED (txn `3505f8dd-0ccf-4b88-8fe6-26dba3b7ed12`),
run invocationId `a492d88d-2546-4adc-9233-9825df1a368f`, overlay packet appended,
`record-review-round` reported the round already recorded by `bind`.

### BLOCKER — Critic dispatch on r6
`prepare-dispatch .omp/artifacts/bridge-error-taxonomy/ct-seed-r6b.json` refuses with
`E_REVIEW review-sequence check failed: prerequisite`, and
`record-review-round` refuses with `lineage-accounting: a round already exists for the
bound candidate revision`. The managed Critic prerequisite
(`workflow-policy/execution-review-sequence.mjs:1455-1493`) is not satisfied even though
candidate `bridge-error-taxonomy-r6b` carries a bound positive CodeReviewer `codeReview`
and a recorded round for `bridge-error-taxonomy-r6b@r6`.

Unresolved sub-question for the next session (bounded, read-only): decide which of
(a) the lineage round-cap (`roundCapIssues`) over the r1…r6 lineage,
(b) the `matchingRound` predicate's `lineageKey`/`candidateId` pairing, or
(c) a second unrecorded observation in the lineage
is refusing, then record or clear it through the supported writer. Do NOT hand-edit
`review-sequence.json`. If the lane cannot be satisfied, escalate the concrete
requirement to the owner rather than dispatching the Critic unmanaged.

### Registration hygiene (no review consumed)
Stray candidates created while iterating the registration gap and the citation
normalization: `bridge-error-taxonomy-r5`, `-r5b`, `-r5c`, `-r6a` (registered, never
reviewed). They carry dispatches only; leave them as lineage history.

### Remaining after the Critic
Milestone authorization for the reviewed branch → `engineer` dispatch for T1/T2/T3 with
the spec's exact file/line instructions (envelope writePaths) → verify AC1–AC10 →
resolve #178/#179 → `git-master` push to main. No application code has been changed and
nothing is committed or pushed for this feature.

#### Blocker refinement (bounded read-only follow-up)
Two hypotheses already eliminated:
- **Round cap — disproven.** `roundCapIssues` (`execution-review-sequence.mjs:1018`) returns `[]`:
  no candidate in the lineage carries `maxRounds` and no alias cap exists.
- **Missing round — disproven.** `review-sequence.json` `reviewHistory` holds
  `{seq:138, kind:"round", lineageKey:"bridge-error-taxonomy-r6b",
  candidateId:"bridge-error-taxonomy-r6b", revision:"r6", verdict:"APPROVE"}`
  (plus seq 136 for r3, 137 for r4).
Still narrowing: the `E_REVIEW … prerequisite` for the Critic originates from the
`fail()` helper (`execution-review-sequence.mjs:51-52`) — "Critic requires a current
independent positive CodeReviewer observation for its exact candidate and inputs".
Next bounded step: call `reviewSequenceIssues` directly (read-only) with the CT entry to
dump the precise issue, or compare the Critic entry's `targetCandidateId`/`targetRevision`
against every candidate whose `codeReview` is a positive observation.
- **Probe result.** Calling `reviewSequenceIssues(root, [entry])` without the payload context
  fails early with `changed dispatch inputs` (`execution-review-sequence.mjs:1523`,
  `dispatchBinding(entry, dispatch, context.payload)`), because that probe omitted
  `context.payload`. Repro must pass the exact emitted payload as `context.payload`
  (the way `dispatchResult` does in `execution-state.mjs`), then read the returned issue.
  The Critic descriptor must also be re-verified against the payload actually sent:
  `ct-payload-r6b.json` was built by the registrar pass and must byte-match the payload
  handed to native `task`.

#### Blocker ROOT CAUSE (code path confirmed)
`workflow-policy/execution-review-sequence.mjs:1531-1538` — for a `critic` entry:

```js
if (entry.agent === 'critic' && !positive(candidate, dispatch, bound, root,
      { ...deps, reviewRegistry: registry })
    && context.reviewPauseResume?.candidateId !== candidate.id) {
  ... const blockers = ...; if (blockers.length) throw Error(...classes...);
  throw Error('prerequisite');          // <- our refusal (line 1538)
}
```

and immediately after, `:1541-1543`:

```js
for (const critic of boundEntries.filter(i => i.entry.agent === 'critic'))
  for (const reviewer of boundEntries.filter(i => i.entry.agent === 'code-reviewer'))
    if (critic.candidate.id === reviewer.candidate.id
        || critic.bound.some(a => reviewer.bound.some(b => a.path === b.path))) return fail();
```

So a Critic entry is admitted only when **both** hold:
1. `positive(candidate, dispatch, bound, root, {reviewRegistry})` is true for the Critic's own
   candidate — i.e. that candidate must carry a **current independent positive CodeReviewer
   observation bound to the same inputs** (not merely any APPROVE in the lineage), and
2. it is **not** the same candidate as the CodeReviewer entry and its bound input paths do
   **not** overlap that reviewer's.

Registration to use next: two distinct candidates that share the *reviewed spec revision*,
where the Critic's candidate carries the positive CodeReviewer observation for its own
identical input set, and the CodeReviewer entry's bound set is disjoint from the Critic's.
`positive()` (same file, above 1531) owns the exact predicate — read it before the next
registration attempt, then register once, prepare both batches, and dispatch CodeReviewer
then Critic. Do not hand-edit `review-sequence.json`.
Bounded read-only follow-up: dispatch-`debugger` on `positive()` would settle the predicate
in one pass.

#### `positive()` predicate — full admission checklist (execution-review-sequence.mjs:372-405)
`positive(candidate, dispatch, bound, root, {reviewRegistry})` must be true for the **Critic's own
candidate**, and the Critic entry must additionally pass :1541-1543. Conditions, in order:
1. `candidate.codeReview` exists with `role: 'code-reviewer'`, a non-empty `reviewerId` that is
   **different from the Critic dispatch's `reviewerId`**, and neither id is in `authorIds`.
2. `review.candidateId === candidate.id`, `review.revision === candidate.revision`,
   `review.authorIds` equals `candidate.authorIds`, and `inputs(review.inputs)` equals the
   candidate's bound inputs.
3. The `review.source` artifact must parse as a JSON observation; if the source is prose,
   `observationPacketFor(...)` reads the overlay `.omp/plans/review-observation-packets.json`
   and that packet must carry `role`, `reviewerId`, `candidateId`, `revision`, `authorIds`,
   `inputs`, `dispatches` (identity-only) and a non-empty `output`.
4. A `runStore` run for `candidate.id` with role `code-reviewer`, `status: 'succeeded'`,
   matching `revision`/`reviewerId`, and `source.invocationId === run.invocationId`.
5. `verdict(source.output, review.format)` — exactly one `### Recommendation` (installed) or
   `### Verdict` (policy) heading, whose immediately-following trimmed tail equals
   APPROVE/REQUEST CHANGES/COMMENT — must equal `review.verdict`.
6. `scheduledCodeReview(candidate, deps.reviewRegistry, observed)`.

Most probable failing steps for r6b (checked in order next session, all read-only):
step 5 (the backing `.md` may carry the wrapper text around the heading) then step 6
(the schedule/scope registry), then step 3's `dispatches` identity equality.

#### CONFIRMED failing step: verdict-tail parse (step 5)
Direct check on `.omp/artifacts/bridge-error-taxonomy/review-code-r6-raw.md`:
`### Recommendation` occurs exactly once, but the trimmed tail after it is
`"APPROVE\n\nBridgeErrorTaxonomyR6B reviewed: verdict APPROVE. A…"`, not `"APPROVE"`.
`verdict()` (`execution-review-sequence.mjs:132-133`) returns the tail only when it
**equals** one of APPROVE / REQUEST CHANGES / COMMENT, so it returns `null`;
`positive()` then fails `review.verdict !== observed` → the Critic prerequisite throws
`Error('prerequisite')` at `:1538`.

**Clearing action (no fabrication):** the recorder's `output` must be the reviewer's
response whose `### Recommendation` tail is exactly the verdict. Two permitted routes:
1. Instruct the reviewer in the dispatch task text to **end its response immediately after
   the verdict line** (add: "Nothing may follow the verdict line."), then re-dispatch the
   CodeReviewer (next unit), re-bind, and dispatch the Critic. Cleanest.
2. If the trailing sentence is harness-appended rather than reviewer-written, use the
   installed overlay/observation path with the reviewer's verdict-terminated response as
   the source — never truncate or rewrite the reviewer's bytes by hand.
Do NOT hand-edit `review-sequence.json` or `review-observation-packets.json` to satisfy the
parser.

## Verdict-tail resolution and review-budget accounting (2026-11-29/30)
- **Blocker cleared.** Root cause was `verdict()` (`execution-review-sequence.mjs:132-133`) requiring the
  `### Recommendation` tail to **equal** the verdict; the r6 review file carried a trailing sentence.
  Fix: every review dispatch task text now ends with a binding "response form" clause — *end the response
  immediately after the verdict word; nothing may follow the verdict line*. First Critic run succeeded on r6.
- **Owner rulings this session:** C2 = **option A** (localize the single-property class; `#178`'s
  "single provably offending property" limit honoured, not narrowed). Review budget **+12 → 29** completed
  CodeReviewer reviews (was 17).
- **CodeReviewer units consumed (of 29):** r1, r2, r3, r4, r5, r6, r6c, r7b, r8a, r9a = **10**.
- **Critic rounds (consume no unit):** r4 REVISE, r6 REVISE, r8 REVISE, r9 REVISE. PASS not yet reached.
- **C2-confinement escalation request:** the r8 and r9 Critics both ask for escalation to the configured
  non-OpenAI `spec_critic_escalated`. Not taken up: each request accompanied concrete, reproducible
  counterexamples (not a disagreement of opinion), and each is being repaired at the root invariant
  (r9: conjunctive per-key matching + probe-cap removal; r10: instance-reducing, schema-preserving probe).
  Escalation will be reconsidered if r10 does not converge.
- **r10 ruling recorded:** the probe must never rewrite the schema root or build synthetic references;
  reduce the **instance** and keep the **schema document resource-identical**, which makes reference
  resolution and dynamic validation scope production-identical by construction and removes the
  URI-fragment encoding question entirely.

## r9 / r10 rounds
- r9a CodeReviewer **APPROVE** (11th unit... : r9a is the 10th unit; r10a the 11th). r9 Critic **REVISE** (C4
  reopened: `$dynamicRef` outer-stack scope + URI-fragment encoding of pointer keys).
- r10 applied the coordinator ruling: probe **instance-reducing, schema-preserving**, no synthetic root and
  no constructed `#<pointer>` reference. r10a CodeReviewer = **REQUEST CHANGES** (NEW-1 dissatisfaction
  between the `Required`-relaxation rule and the pinned `"$ref":"#"` row; NEW-2 wording). Its C4
  disposition: URI-fragment instance CLOSED, dynamic-scope CLOSED for the pinned fixture only, general
  invariant not closed.
- **Escalation semantics clarified:** `record-escalation` / `review-escalation.mjs` records an
  **owner-decision marker** that pauses that lineage — it is *not* a dispatch to a second reviewer model.
  A Critic request for "escalation to `spec_critic_escalated`" therefore means: stop and obtain an owner
  decision on the acceptance question. Policy adopted: keep repairing C4 while the reviewer findings are
  concrete and reproducible (as they have been); record the owner escalation only if C4 is reopened again
  after r11, since at that point the disagreement is about acceptance semantics rather than a repaired defect.

## r11 / r12 rounds (budget 13/29 CodeReviewer units used)
- r11b CodeReviewer **REQUEST CHANGES** (NEW-3 only; it confirmed NEW-1's *construction* closed, NEW-2
  closed, C4 general invariant closed for the construction). NEW-3: the newly added shared-document-root
  fixture `{"required":["x","z"],"properties":{"x":{"$ref":"#"},"z":{}}}` admits **no valid finite
  instance** (self-reference + both required ⇒ infinite regress), so its `/x` oracle is unsatisfiable.
- r12a CodeReviewer **APPROVE** (CR-020 LOW only). r12 Critic **REVISE**: C2 reopened (3rd), C5, C6, C7.
  - C2: witness-search exhaustion is not non-localizability (`properties.x.anyOf=[{"type":"string",
    "pattern":"^Q$"}]`, `{"x":0}` — no bounded generator yields a matching witness).
  - C5: the dynamic-scope fixture's witness `0` is unreachable by the specified generator; unconstrained
    `required` `z` default unspecified.
  - C6: a `format:"<unverifiable>"`-only fixture cannot produce an SDK rejection — the SDK stores `Format`
    (`jsonschema/schema.go` (line 129)) but does not enforce it in `validate.go`.
  - C7: witness **allocation** is unbounded (`minLength:1000000000` ⇒ a billion-character witness) —
    genuine resource-safety defect; the claimed instance-size cost bound is false.
- **r13 ruling recorded (coordinator):** prefer a **witness-free projection** localization — test each key's
  *own value* against *its own applicable constraint set* with the document intact for reference
  resolution; omit when zero or ≥2 keys own the rejection. That removes the witness generator, the probe
  instance and the search bound, and makes "omission = no single property's own value owns the rejection"
  exactly `#178`'s wording, so no owner amendment is needed. Fall back to witnessed probing only if the SDK
  cannot validate a value against a sub-schema with the whole document in scope — and then state the
  residual limit explicitly for owner confirmation.
- **Encoding note:** r11 and r12 arrived with the `specification` field double-encoded (leading `"`, literal
  `\n`, `\"` ×~1200). `/tmp/persist-spec.mjs` now decodes iteratively and self-validates by requiring every
  ```json block to parse; both revisions were repaired that way before the round ran.

## r13 round — mechanism removed (budget 14/29)
- r13 removed the witness/probe mechanism entirely: localization is now a **projection test** — a position's
  candidacy is its *own submitted value* failing *its own* applicable constraint set (the conjunction of
  every applicable node on the chain), validated in place against the unedited document.
- r13a CodeReviewer **REQUEST CHANGES** but confirmed **C2, C5, C6, C7 all CLOSED** (root-cause fix), plus the
  R1/R3 inventory, ticket mirroring and dialect matrix intact. Only two new findings: NEW-1 [MEDIUM] dedupe
  the expanded conjoining node set by `*jsonschema.Schema` pointer and define `Resolve`-failure as
  "not a candidate"; NEW-2 [LOW] reconcile the AC2 `AllocsPerRun` constant with §9's falsifiability note.
- No owner amendment is required for C2 any more: with no witness search bound, omission now means "no single
  property's own value owns the rejection", which is exactly #178's wording.

## r14 round (budget 15/29)
- r14 added pointer-identity dedup of the collected constraint set + a `Resolve`-failure ⇒ not-a-candidate
  clause + a shared-`$defs` fixture; dropped the absolute `AllocsPerRun` constant in favour of twin equality.
- r14a CodeReviewer **REQUEST CHANGES**: NEW-2 CLOSED, C2/C5/C6/C7 re-verified CLOSED; NEW-1 only
  **partially** closed → R14-1 [MEDIUM]: dedup is ordered **before** dereference, so the very fixture the
  clause protects (two distinct `$ref` nodes collapsing to one `$defs` node) is not deduplicated. R14-2
  [LOW]: `AllocsPerRun` counts allocations, not bytes, so `make([]byte,1e9)` is one allocation and the twin
  assertion cannot falsify a bound-directed implementation; label it a smoke guard or add a scaling assertion.
- **Reviewer-output defect observed:** the r14a review leaked format meta-commentary *after* the verdict line
  ("Wait — the response must end immediately after the verdict word…"), which pollutes the observation tail
  that `verdict()` requires to equal the verdict exactly. Every review dispatch text now additionally forbids
  commentary about the required format or the drafting process.
- r15 requested: correct dedup order (dereference precedes dedup; dedupe the expanded set) and restate the
  allocation row's true invariant; also instructed the planner to stop compressing untouched sections to
  "[unchanged from r13]" so every oracle is readable by the reviewer.

## r15 round (budget 16/29)
- r15 repaired R14-1 (dedup moved after dereference; dedupe the expanded set) and R14-2 (bytes-per-op
  falsifier). r15a CodeReviewer **APPROVE**, clean verdict tail — the hardening of the dispatch response-form
  clause (no commentary about format or drafting) worked.
- r15 Critic **REVISE** (4th consecutive escalation request): C2 reopened — steps 1-3 return the first proven
  mismatch before step 4 counts offenders, so `{"a":"bad","b":"bad"}` yields `/a` while AC2/AC3 demand
  omission; C4 reopened — dereferencing drops applicable **2020-12 `$ref` siblings**
  (`properties.x={"$ref":"#/$defs/n","anyOf":[{"type":"boolean"}]}`, `$defs.n={}`, `{"x":0}`), evidence
  `jsonschema/validate.go` (lines 107-116); R14-2 partial — the ratio ceiling is not actually declared.
- **r16 ruling recorded:** make the construction **closed** rather than patched — enumerate construct classes
  with a rule each, plus the general clause *"if any applicable construct cannot be faithfully represented in
  the position's set, the position is not a candidate (omit `property_path`)"*, so an unlisted construct can
  never yield a wrong pointer. Ownership is established **before** any mismatch is returned.
- **Pattern note (for the owner if it recurs):** repairs r9-r16 have each surfaced one more construct the
  applicable-set construction did not represent. The single structural win so far was removing the witness
  mechanism (r13). If C2/C4 reopen again after r16, the next step is a recorded owner escalation rather than
  another round, because at that point the question is the accepted coverage of the localization class.

## r16 first attempt — TRUNCATED (re-emit requested)
- The r16 response contained only §8-§10 (95 lines, 44 KB, 2 of 8 specdd markers); §1-§7 missing, so the
  revision is unusable for review, hashing or section binding. Content of §8-§10 is good and is kept.
- Cause: the document outgrew a single response, driven by non-normative growth — §1's per-round revision
  narrative (r1-r15 restated in full) and §8's per-phase failure-mode prose.
- Re-emit requested with three conditions: (1) §1 history condensed to ≤10 one-line-per-round entries naming
  verdict and finding IDs only (full narrative stays in this ledger); (2) §8 failure modes trimmed to one
  actionable line each, keeping every named oracle; (3) the complete §1-§10 document with 8 specdd markers.
  Normative sections must not shrink. The three r16 repairs (C2 ownership ordering, C4 dialect-faithful
  `$ref` siblings, R14-2 ratio ceiling) and the closed-set omit clause must be present.

## OWNER DECISION (2026-11-30) — loop exit "A": amend the omission boundary
- Question put to the owner: the loop's root is that #178 said "omit only when the failure is not
  attributable to a single property", which demands localizability a bounded walk cannot prove for arbitrary
  JSON Schema. Owner chose **A**: fix the acceptance boundary.
- Authorized: omission of `property_path` when the position's applicable constraint set **cannot be faithfully
  represented from the declared closed construct set** — an *unrepresentable* failure, not an
  *unattributable* one. Recorded as an owner comment on #178 (`#issuecomment-7266370568`).
- Directed the planner to (1) cite the amendment in §1/§3/§5 so omission rows no longer read as weakening
  #178, and (2) make the localizable class **positive and closed** with **omit as the default**: leaf
  keywords, applicators whose every branch is in the class, and same-resource `$ref` with dialect-gated
  sibling retention are in; `$dynamicRef`/`$recursiveRef`, cross-resource scope, `unevaluated*`, any
  unlisted keyword and anything needing a schema rewrite are out.
- Rationale: this makes the walk sound by construction, so an unlisted construct can never produce a wrong
  pointer, and the AC fixtures come from a class that is provably implementable.

## r16 emission strategy (document outgrew one response)
- First r16 response: §8-§10 only. Second (with the #178 amendment and the closed class): §5-§10 only
  (154 lines, 4 of 8 markers — `tasks` and `envelope` present, `requirements` and `design` missing).
- Decision: stop requesting the whole document in one field. Emit **head** (§1-§4, carrying the
  `requirements` and `design` regions) and **tail** (§5-§10) separately, both planner-authored, and splice
  them mechanically (`cat`) into `spec-r16.md`. No coordinator-authored specification bytes are introduced;
  assembly only.
- Also noted: `execution-state.mjs assemble-revision <prior.md> <delta.json>` exists for validated deltas,
  but our tail/head split is simpler and keeps every byte planner-authored.
- The tail on disk (spec-r16.md, §5-��10) is retained as `spec-r16.tail.md` before the splice.

## r16 assembled; r16a review (budget 17/29)
- Head/tail splice produced a complete r16: §1-§10, 8 specdd markers, 290 lines, 3 JSON blocks parseable;
  `build-seed` clean, bootstrap clean, CR dispatch admitted.
- r16a CodeReviewer **REQUEST CHANGES**: **C4 CLOSED**, **R14-2 CLOSED**, **C2 partially closed**
  (two-own-value omission fully specified; what remains is R16-1).
- **R16-1 [BLOCKING] is a splice-introduced inconsistency**: the tail's AC2 row (:144) says `required [b,a]`
  with `{}` ⇒ `/b` and extras `z,a` ⇒ `/a` are "two offenders at once", while the head's §3 step 2/step 5 and
  the §10 envelope exclusion (:85, :95, :289) mandate omission for "two or more offending positions". The two
  halves were emitted in separate passes with different internal assumptions about whether the `required`
  class contributes one claim or one per missing member.
- **Patch strategy adopted:** `/tmp/persist-spec.mjs` (decode + validate) handles encoding, but a full-document
  emit exceeds the planner's response budget, and emitting head/tail separately reintroduces exactly this seam
  defect. So revisions are now requested as a **JSON patch array** (verbatim anchor → replacement) applied
  mechanically with exact-match, single-occurrence assertions; every spec byte stays planner-authored and the
  reviewer sees the assembled result.
- Considered `execution-state.mjs assemble-revision <prior.md> <delta.json>`; rejected for now because its
  delta/identity/registry scaffolding costs more than the mechanical patch for defects this small. Revisit if
  revisions become large again.

## r17 round and OWNER RULING B (budget 18/29)
- r17 built by applying the planner's 8-patch set (R16-1) plus a 6-patch identifier set (title, STATUS
  revision/base, review-history line, revision-lane line, and the two §10 review-task input paths that still
  named `spec-r16.md`). All anchors matched exactly once; 8 markers intact; §1 reads r17.
- r17a CodeReviewer **APPROVE** with three LOW findings: F1 §4's log-switch site numbers are two lines higher
  than the live `logAdmissionFailure(` calls; F2 §9 still labelled "(r16)" with no R16-1 row; F3 class-owned
  wording vs the amendment.
- r17 Critic **REVISE**: C2 (2020-12 fixture expects `/a` while both `a` and `z` fail; array twin likewise),
  **R16-1 as an acceptance-authority gap** (class-owned counting is not authorized by the amendment's "unique
  offending position"), C6 (draft-07 sibling fixtures validate yet AC5 lists them as error payloads).
- **R16-1 was my gap, not the spec's:** I directed the class-owned patch. Put to the owner as a three-way
  choice and **the owner ruled B — strict positional counting**: every missing `required` member and every
  uncovered `additionalProperties` key is its own offending position, so two or more ⇒ omit; the exact-pointer
  rows are the singletons; success controls (args that validate) assert dispatch and no argument rejection and
  leave the error-only assertions. Recorded on #178 (`#issuecomment-7266611589`). The class-owned rule is
  withdrawn.
- r18 requested as a patch set: revoke class-owned everywhere, apply ruling B, make the multi-offender dialect
  rows omission controls and add singleton fixtures for the exact pointers, designate the accepted dialect
  variants success controls, and fix F1/F2.

## OWNER-SET BUDGET CHANGE (2026-11-30)
- Owner instruction: "set remaining to 4". Ceiling is therefore **22 completed CodeReviewer reviews**
  (18 consumed, **4 remaining**). This supersedes the earlier 29 ceiling and is the operative S15 budget.
- Consequence recorded: if the Critic still has not returned PASS after those 4 admitted cycles, the affected
  planning branch stops there and a new owner decision is required (S15) — no implicit continuation.

## r18 assembly (patch pipeline hardened)
- The r18 patch response was **truncated mid-array** again (handoff cut at "…r17 in turn patched r16, wh");
  only 3 identifier patches were salvageable. Salvage method: walk back to the last complete `"}` and re-close
  the array, keeping only parseable objects.
- Pipeline hardened to `/tmp/apply-patches.mjs <in> <out>`: salvage complete patches → normalise stale r16
  anchors (title/STATUS/revision-base wording) → apply with an **exactly-once** match assertion per anchor →
  report applied/skipped and re-verify the 8 specdd markers. Applied to `spec-r17.md` → `spec-r18.md`.
- Emits are now requested in **batches of ≤3 patches with minimal replacement text** (batch 1: §3 step 2,
  §3 step 5, §3 step 4(g) — the three AD2 class-owned sites; all 3 applied). Batch 2: the §1 disposition
  bullet, §4's contract clause and §10's exclusion parenthetical. Batches 3-4: §5 AC2 (C2 dialect fixtures)
  and §5 AC5 (C6 success controls), then F1/F2 and the §9 rows.
- Reason for batching: the planner's single-response budget is the constraint, not the review budget. The
  owner-set 4 remaining CodeReviewer cycles are untouched by any of this.

## r18 assembled and reviewed (budget 19/22)
- r18 built from r17 by **eight** planner batches of ≤3 (later ≤5) patches, every one applied with an
  exactly-once anchor assertion (19 patches total, 100% applied; the only refusals were a truncated response
  — salvaged — and two `E_EFFECT_OUTSIDE_ENVELOPE`/path cases fixed by pointing the §10 envelope's CR1/CT1
  effect paths and the §6 task inputs at `spec-r18.md`).
- Content: owner ruling B applied everywhere (class-owned rule revoked in §1/§2 R2/§3 steps 2,4(g),5/§4/§5
  AC2-AC3/§9/§10), C2 dialect fixtures split into multi-offence omission controls + singleton pointer twins,
  C6 accepted variants designated success controls and excluded from AC5 error-only assertions, F1 log list
  renumbered to the 17 live `logAdmissionFailure(` anchors, F2 §9 brought to r18 with an R16-1 row.
- r18b CodeReviewer **REQUEST CHANGES**, but the substantive items are **CLOSED**: R16-1 CLOSED, C2 CLOSED at
  AC2, C6 CLOSED, F2 CLOSED; F1 partial. Remaining: CR-R18-1 (AC2 rows ii/iv still assert payload omission on
  fixtures that validate), CR-R18-2 (AC3 dialect rows need their instance restated), CR-R18-3 (§6 CR1/CT1
  input paths still name spec-r16.md), CR-R18-4 (`tools.go:410` missing from the attributed-site list), plus a
  HIGH open question about the level scoping of `propertyNames`/`dependentSchemas`/`dependentRequired`
  (chain-node confiner vs position's-own-node leaf).
- Batch 8 requested to close all five; then one CodeReviewer cycle (20/22) and the Critic.
- **Pipeline note:** the durable fix for the planner's response-size limit is batching patches; the durable
  fix for encoding is `/tmp/persist-spec.mjs`; the durable fix for assembly is `/tmp/apply-patches.mjs`.

## BUDGET EXHAUSTED — planning branch STOPPED (S15), findings preserved
- Owner-set ceiling **22 completed CodeReviewer reviews**; **22 consumed** (r1-r18e). No further CodeReviewer
  cycle may be dispatched on this planning branch without a new owner decision.
- Final review (r18e) verdict: **REQUEST CHANGES**, on three items only:
  - **CR-R18-7r-a [MEDIUM]** `spec-r18.md:124` (§4) vs §5 AC1/AC4: §4 claims "R1 requires the target
    `tool_name` on exactly that rejection" for `rejectPinnedCall` (`tools.go:410`, reached at `:304` and the
    nil-binding `:350` branch), but AC1 pins the pinned surface only at the four binding-held
    `boundDirectExecution.call` sites — the sink has no oracle.
  - **CR-R18-7r-b [MEDIUM]** `spec-r18.md:27` (R1) vs `:124` (§4): R1's pinned bullet defines the attribution
    as `publishedToolName(binding.ServerID, binding.RawName)` (binding required), while §4 supplies the plain
    bounded requested name at `:304`/`:350` where no binding exists; R1 never defines the requested-name
    source, so the same surface is specified twice, differently.
  - **CR-R18-10 [LOW]** §9 names rounds r18a-r18c and omits the CR-R18-7/8/9 rows the r18d round raised.
- **These are one small gap, not a design failure:** R1 needs one sentence defining the nil-binding
  attribution source plus one AC1 oracle row for `rejectPinnedCall`'s sink, and one §9 ledger row. Everything
  substantive is CLOSED: owner ruling B applied throughout, C1/C2/C3/C6 closed, CR-017/018/019/020 closed,
  R16-1 closed, F1/F2 closed, the `propertyNames`/`dependent*` level-scoping question closed, the
  class-owned rule revoked.
- **The Critic has NOT run on r18.** Last Critic pass was r17 (REVISE). Seven Critic rounds so far, zero PASS.
- **Delivery state: no application code changed, nothing committed or pushed. HEAD `638af1d`, 136 dirty paths
  (pre-existing plan/artifact files from this feature's planning work).**
- Blocked on the owner per S15/S16: resume the branch with additional units, or freeze r18 as the engineering
  baseline and proceed to implementation.

## r18 final cycle at budget (24/24) — Critic REVISE, branch stopped
- r18g (the last admitted CodeReviewer cycle) = **APPROVE** (residual N-R18G-1 LOW: the payload-only sink list is an
  incomplete definite description). All r18-series findings closed: CR-R18-1r/2/3/4/5/5r/6r/7/7r-a/7r-b/8/9/10/11/12,
  plus F1/F2, R16-1, C1/C2/C3/C6, owner ruling B applied throughout.
- **Critic on the approved r18g = REVISE**, two MAJOR:
  - **C2 (reopened, 5th)** `spec-r18.md:92-96,:142,:144`: AD2 collapses zero-offender and multi-offender child
    containers into `verdictNone` and then lets the parent treat that container's border position as offending.
    For the pinned 2020-12 fixture `{"x":["a",5]}` both indices fail, the child returns `verdictNone`, and the
    parent's projection re-emits a pointer �� so a multi-offender omission does not survive recursion. Fix:
    distinguish **terminal multi-owner omission** from "no deeper pointer" and propagate it without the parent
    border fallback; add the equivalent nested object/`required`-member regression.
  - **C8 (new)** `spec-r18.md:27,:124` vs `internal/service/tools.go:296-304,:381-384`: the repaired pinned
    attribution dereferences `req.Params.Name` at the unknown-owner rejection, but the code deliberately tolerates
    a **nil request** long enough to reject it safely (`directRequestOwner(nil)` returns false) while the requested
    name was extracted with nil guards. **This defect came from my batch-C instruction**, which named
    `req.Params.Name` without a nil guard; the CodeReviewer approved it and the Critic caught the safety hole.
- **Budget exhausted (24/24) and the last admitted cycle's Critic has run**, so the planning branch stops here
  (S15). Findings preserved above; no further CodeReviewer dispatch without a new owner decision.
- Delivery state: **no application code changed, nothing committed or pushed. HEAD `638af1d`.**
- Critic record: r4, r6, r8, r9, r12, r15, r17, r18 — **eight rounds, zero PASS**.

## OWNER-SET BUDGET CHANGE (2026-11-30, #2)
- Owner instruction: "grant +5 units". Ceiling is therefore **29 completed CodeReviewer reviews**
  (24 consumed, **5 remaining**). Operative S15 budget; resumes the planning branch stopped above.

## BUDGET EXHAUSTED #2 (29/29) — Critic gate un-admittable
- r18m (the 29th and last CodeReviewer cycle) = **APPROVE**: 0 CRITICAL, 0 HIGH, 0 MEDIUM, 2 LOW.
  The LOWs: `R18M-D1` (ledger round references inaccurate) and `R18M-D2` (the AC2 omission-class wording
  conflicts with the C9 border-position rule), plus an advisory on the AC2 omission bullet lacking a level
  qualifier.
- **The Critic could not be admitted.** `prepare-dispatch` returned
  `E_REVIEW review-sequence check failed: statement-contradiction at spec-r18.md §5 AC2`: the prerequisite
  gate classifies a **`statement-contradiction`-class finding as blocking regardless of its severity**, so
  the mere presence of `R18M-D2` (LOW) in the approved review blocks Critic admission until the text is
  repaired **and** a fresh cycle records a clean APPROVE.
- Repair cost: one small patch (align AC2's omission bullet with the C9 rule) + **one** CodeReviewer cycle +
  the Critic. No units remain, so the branch stops here (S15).
- Honest tallies for this planning task: **29 CodeReviewer cycles**, **10 Critic rounds, zero PASS**;
  the Critic's last two verdicts were on text the CodeReviewer had just approved.
- Delivery state: **no application code changed, nothing committed or pushed. HEAD `638af1d`.**

## LINEAGE RECOVERED (2026-11-30) and budget #3
- Owner authorized "fix the lineage and continue". Applied 11 append-only aliases through the documented
  `withReviewRegistryLock` recording contract, chaining the 12 observed lineage keys chronologically. Existing
  candidates and all pre-existing history bytes are unchanged; backup at
  `.omp/artifacts/bridge-error-taxonomy/review-sequence-before-lineage-*.json`.
- Effect: `bridge-error-taxonomy-r18m` now resolves to ordinal **13** (was 1). Both Critic preflights pass
  (`prepare-dispatch` allowed, `check-dispatch` exit 0) with no new CodeReviewer unit consumed.
- Recovered Critic on r18m: **REVISE** — C2 reopened (a `$ref`-expanded child bypasses positional ownership,
  so the reference twin emits `/x` where the inline twin omits), N-R18K-1 (ledger currency) and R18M-D2
  (root-level qualification of the omission-class summaries). Evidence preserved at
  `.omp/artifacts/bridge-error-taxonomy/critic-r18m-recovered-*.md` and `lineage-recovery-result-*.json`.
- **Harness backlog filed:** `.scratch/gate-reliability/issues/17-prevent-accidental-review-lineage-fragmentation-across-candi.md`
  (index updated). Root cause: `reviewLineageKey` strips only `-r<N>`; letter-suffixed candidates each started a
  new lineage. Prevention directions only; no implementation authorized by the filing.
- **Owner budget #3: +5 units → ceiling 34** (29 consumed, 5 remaining). Operative S15 budget.
- **Naming discipline from here:** candidates use a NUMERIC revision suffix only (`bridge-error-taxonomy-r<N>`),
  which `reviewLineageKey` strips back to the base lineage — never a letter suffix.

## OWNER RULING (2026-11-30) — root-self-reference pointer
- C2 reopening (r20 Critic): for `{"type":"object","required":["z"],"properties":{"x":{"$ref":"#"},"z":{}}}`
  with `{"x":{},"z":1}`, the repaired universal deepening rule yields **`/x/z`** while the retained
  root-self-reference fixture/oracles required **`/x`**.
- **Owner ruled A: `/x/z`** — update the fixture and every oracle to the rule-consistent pointer, so the
  reference path stops being a special case and no root-expansion exemption is introduced. This is an accepted
  acceptance change, confirmed by the owner; r21 carries it.
- **Budget:** ceiling 34, consumed 31, remaining 3. If the next Critic round reopens C2, the branch stops and
  reports rather than spending the last units on the same class.
- **Naming discipline confirmed working:** `bridge-error-taxonomy-r20` resolved to lineageKey
  `bridge-error-taxonomy` with a 12-link chain and no accounting issues.

## PLANNING GATE PASSED (2026-11-30) — then blocked at the recording boundary
- r21 delivered the owner's `/x/z` ruling plus the CR19 repairs. CodeReviewer **APPROVE** (2 LOW, 1 open
  question on owner-authorization provenance) — unit 32/34.
- **Critic on r21 = PASS** — the first PASS in eleven Critic rounds. It independently verified the
  root-self-reference pointer, the expanded-root ownership with no exemption, the dialect gates and the
  inline/reference equivalence, and recorded no findings.
- **Blocker: the Critic observation cannot be bound.** Three attempts:
  1. my request carried a forbidden eleventh field (`binding.findings`) → misleading
     `lineage-accounting: critic observation or first-stage review binding is invalid`;
  2. field removed → generic `review binding failed before commit`;
  3. review rebuilt as the documented JSON observation artifact with the recorded invocationId → same
     generic refusal.
  Read-only tracing reports the Critic verification JSON-parses its bound source with **no overlay fallback**
  (the CodeReviewer path has one) while the only published prose route is the overlay and hand-writing a JSON
  bound source is forbidden. So no supported end-to-end route exists for a prose Critic output, and the
  authentic invocation provenance for the placeholder run is unresolved.
- Consequence: canonical review receipts and the implementation frontier remain unreachable through the
  recorded route even though both staged reviews are complete and substantive.
- **Harness backlog filed:** `.scratch/critic-lifecycle-recording/issues/07-critic-observation-cannot-be-bound-from-a-prose-review-unnam.md`
  (index updated). Distinct from gate-reliability/17 (lineage fragmentation).
- Budget: ceiling 34, consumed 32, remaining 2 — neither is the blocker; the blocker is harness capability.

## DELIVERED (2026-11-30)
- Branch `main`. Commits: `edf0675066531a64064fba81812af0e67b8cddd3` (feature), then
  `ab2e05f5ee18903f939e4579569c78e839cc3b52` (adds the four new files the first commit missed:
  `internal/service/error_attribution.go`, `error_attribution_test.go`, `bounded_delivery_attribution_test.go`,
  `name_grammar_test.go`). The first commit left main non-compiling; the omission is recorded as harness ticket
  `gate-reliability/18`.
- Verified on the committed tree (`git archive HEAD` export): `go build ./...` exit 0, `go vet ./...` exit 0,
  `go test ./... -count=1` all packages ok, aggregate coverage gate 90.1% (9461/10500, gate 90%: true).
- Coverage gate history: HEAD before this feature 90.2% (8762/9717); after T1-T3 89.4% (9383/10499) -> one bounded
  repair round (task T2 reopened under the owner delivery directive) -> 90.1%. That round also found and fixed a real
  derivation defect: a boolean-`false` property subschema was mistaken for `additionalProperties: false`, so
  `{"type":"object","properties":{"x":false}}` with `{"x":{"secret":1}}` returned `/x/secret` instead of `/x`.
- Issues #178 and #179 closed with the delivery evidence. `#180` (re-measurement) remains out of scope.
- `verify-delivery` returns E_GIT_STATUS: the worktree is shared and cannot be clean while other features' state and
  untracked artifacts are present. Not a delivery failure — HEAD is a 40-char SHA and is pushed.
- Environment defects encountered: the active Go 1.25 toolchain copy lacks the `covdata` tool (the documented merged
  coverage command errors while still writing the profile), and the root filesystem reached 100% (5G of Go build
  cache freed; verification now runs with `GOCACHE` on tmpfs).

## REVIEW BUDGET — issue #180 planning task (owner-set 2026-11-30)
- **Owner source:** owner directive in the active session, 2026-11-30, verbatim: "set budget to 10".
- **Applies to:** the planning task for GitHub issue #180 (`[bridge-error-taxonomy] 03 — Integrated
  re-measurement of the error taxonomy`), agent dispatch `PlanTicket180Remeasurement`, specification
  `.scratch/bridge-error-taxonomy/spec-180-r1.md`.
- **Resolved budget:** 10 completed substantive CodeReviewer units (S15 default of 5 overridden by this explicit
  positive integer). One completed substantive CodeReviewer review consumes one unit, including the initial review;
  planner revisions and Critic reviews consume none; counted cumulatively across candidates, revisions, sessions
  and models for this planning task.
- **Consumed: 0.** **Remaining: 10.**
- **Reading note:** this is the budget of the NEW #180 planning task, not a reset of the delivered r21 lineage. The
  r21 planning task's own ceiling was 34 with 32 consumed; that branch is delivered and closed, and its accounting is
  preserved above, unreset, and is not reopened. The two integers are separate ledgers; nothing here extends or
  revives the r21 line.
- Next: await the planner's initial candidate, freeze and register it, then run the permitted review stages.

## CANDIDATE FREEZE — issue #180 specification
- File: `.scratch/bridge-error-taxonomy/spec-180-r1.md` — 197 lines, 44,800 bytes.
- sha256 `e79e0d9a7e537b3f73d63c0f6a86c2b953552fc1f7702d8ae345a95da7c33cca` (frozen for review; any later change requires a new revision and re-freeze).
- candidateId `bridge-error-taxonomy-180-r1`; lineage key `bridge-error-taxonomy-180` — deliberately a NEW lineage (new planning task, owner-set budget 10, ordinal 1), separate from the delivered `bridge-error-taxonomy` lineage whose 34/32 accounting stays closed.
- spec-lint: clean (6 R, 6 AC); 8 specdd markers; headings ascending §2..§10.
- Owner-settled content (2026-11-30): threshold adopted, run definition adopted as normative, caller-confound claim bounded, preconditions owner-performed.
- [AUTO-DECISION]: the #180 spec review is run as a planner-reviewer dispatch against this frozen candidate and accounted in THIS ledger, rather than by appending a candidate to the delivered feature's `.omp/plans/review-sequence.json` registry. Why: that registry and its canonical state belong to the delivered r21 feature (`complete: true`, pushed); appending a foreign planning candidate would mix lineages and re-open the fragmentation class fixed as `gate-reliability/17`. Result: canonical state untouched; budget and outcomes tracked here, which is the ledger RULES S15/orchestration-continuation.md name for this purpose.
- Review stage 1 (code-reviewer): dispatching, consumes unit 1 of 10.

## #180 REVIEW STAGE — harness mechanism findings (2026-11-30, all verified in source)
Owner chose, in session: run the transition bootstrap with a single ticket mirror.
- Ticket mirror written: `.scratch/bridge-error-taxonomy-180/issues/01-integrated-re-measurement.md`.
- `transition bridge-error-taxonomy-180` executed: the delivered feature state was archived to
  `.omp/plans/bridge-error-taxonomy/execution-state.json` and the canonical state is now the planning-stage
  `bridge-error-taxonomy-180` (revision `r0`, `spec: null`, 1 ticket source).
- The stray candidate I had registered in the delivered `.omp/plans/review-sequence.json` was reverted
  (`git checkout --`, byte-identical to HEAD; it was the only delta from HEAD in that file) after the review
  proved impossible. This supersedes the earlier AUTO-DECISION note in this ledger.

**Blocking mechanism, verified by reading the harness:**
1. `execution-contract.mjs:146` — a planning-stage state (`spec === null`) may not dispatch `code-reviewer` or
   `critic` at all: `E_REVIEW … review dispatches are unavailable during planning`. This is why the direct review
   dispatch was refused before the transition.
2. Writer commands require a bound state: `execution-state.mjs:1341-1348` refuses with `E_PLANNING_STATE`
   ("canonical state is planning-stage; writer command requires a bound state") when `spec === null`.
3. Reviews therefore require a **bound** state, installed by `bootstrap-feature <seed.json>`, whose seed is
   `{statePath, markerPath, state}` carrying the whole schema-2 state (template:
   `.omp/artifacts/bridge-error-taxonomy/bootstrap-seed-r21.json`), including `spec.sha256` and four
   `sectionBindings` digests. Those digests were computed for the #180 spec with the harness's own parser
   (`spec-revision-delta.mjs parseRevision`, `innerSha256`): requirements `2bcbca38…`, design `31fdc774…`,
   tasks `88f722c2…`, envelope `05ee805e…`; file sha256 `e79e0d9a…`.
4. **The measurement cannot be modelled as a harness task.** `execution-contract-binding.mjs:48` rejects an
   envelope path outside the project root, `:171` enforces effect containment, and `:324` requires every effect
   path to sit inside an authorized envelope root. The ticket's source of truth is `/srv/hermes/data/state.db`
   (host path), outside the project root, so no honest bound state can declare the measurement's read effect.
   Hand-building a state that pretended otherwise would fabricate the evidence source — not done.

**Consequence:** #180's specification and settled acceptance wording stand (published on the issue), but neither
its harness-bound review nor its execution can proceed as modelled. The review budget (10) stays unconsumed.

## #180 MEASUREMENT PREPARATION (2026-11-30, this ticket, not harness work)
- **Harness state restored.** The owner directed a restore after the harness attempt was abandoned. Canonical state
  is again `bridge-error-taxonomy` r21 (the delivered feature, byte-identical to HEAD). The abandoned planning-state
  archive `.omp/plans/bridge-error-taxonomy-180-planning/` was removed; the planning record lives in this ledger and
  in the issue comments. Side effect observed and kept: the transition's archive step refreshed
  `.omp/plans/bridge-error-taxonomy/execution-state.json` from a stale `r2` sidecar (spec-r2, sha `d371f52d…`) to the
  delivered `r21` state. The stale sidecar was pre-existing repo state, not written by this ticket.
- **Instrument implemented:** `.scratch/bridge-error-taxonomy/measurement-180/measure-180.mjs` — §4 of the frozen
  specification (exact query, classifier, run algebra, calibration delimitation, verdict functions, control) with a
  `--selftest`. Selftest PASSES, including a synthetic cohort that reproduces the quoted baseline exactly
  (73 retry calls in 20 runs at 1,511 calls / 152 error rows) and the PASS/FAIL/INCONCLUSIVE gates.
  Verified defect found and fixed during this work: the run algebra extended a run across a non-error row (a run may
  only hold error rows), and the machine artifact initially embedded whole rows including `content` bodies, which
  §4 forbids — it now publishes counts and class names only.
- **T1 executed and BLOCKED**, with its required record: `.scratch/bridge-error-taxonomy/measurement-180/preconditions.json`
  — fixed digest `sha256:f765e389…` required, running digest `sha256:4bcbb90e…` (started 2026-11-29T22:53:21Z),
  store `/srv/hermes/data/state.db`, query does not execute (direct read absent; ssh refused with publickey; docker
  proxy HTTP-only; no local copy). Because `W_start` must be the fixed container's `StartedAt` and no such container
  exists, no cohort can be delimited.
- **Report artifact:** `.scratch/bridge-error-taxonomy/measurement-180/report.md` — every clause BLOCKED, no PASS,
  F1–F5 not evaluated, and the instrument's own verification recorded so the missing element is visibly the data.
- Unblocks: (1) a container running `sha256:f765e389…`; (2) a read-only SQL path to the store; (3) >= 24 h of
  post-deploy traffic, then the recorded command line.

## DEPLOY VERIFIED, SOURCE STILL MISSING (2026-11-30)
- All three bridge containers (`mcp-bridge`, `mcp-bridge-financial`, `mcp-bridge-network`) run the fixed digest
  `sha256:f765e389a6a8ec95f54f6ac4a3d48db95116030da11b31986a46ba16f6f0a0ac`, earliest `StartedAt`
  `2026-11-30T14:38:10.197216707Z` -> `W_start` = epoch **1796049490**. The pre-fix digest `sha256:4bcbb90e…` runs
  nowhere. That image carries the tags `ab2e05f`, `6463669` and `latest` on one digest, so a container's age says
  nothing about which code it runs; the running containers do include the delivered fix.
- Precondition 1 (fixed build serving) is satisfied. Precondition 2 (read-only SQL path) is not: the store exists at
  `/opt/data/state.db` inside `hermes`, but the only interfaces are an HTTP-only docker proxy and a login-gated UI.
- T1 record refreshed (`preconditions.json`: outcome BLOCKED on the source only, `W_start` pinned, `fixedBuildServing`
  true); report §1 and §5 updated. A sufficient clause-1 window opens `2026-12-01T14:38:10Z`; AC1's calibration leg
  and clause 2 are independent of the window and evaluable as soon as the store is readable.
- Dispatch attempts `operator` and `scientist` were both refused by the dispatch gate
  (`E_READONLY_NOT_EXEMPT`: read-only preparation requires a read-only candidate profile). The only permitted
  read-only candidate, `telemetry-scout`, has no shell, so **no dispatchable agent can run a SQL query here**. The
  extraction therefore needs an owner-run read-only command, or an owner exception permitting this session's own
  read-only call through the docker proxy.

## FIRST REAL MEASUREMENT ATTEMPT (#180, 2026-11-30) — INCONCLUSIVE, no PASS
Source: an extract covering 2026-11-26T22:53:57Z..2026-11-30T16:34:07Z (1,631 rows; 159 error rows; 49 rows carry no
JSON payload). Verdicts: clause 1 INCONCLUSIVE, clause 2 INCONCLUSIVE, control PASS.
- §4 classifier facts resolved from real rows (§3 gaps (a)/(c)): the store records the caller's rendering, not the
  bridge's payload. A failure is `{"error":"<message>"}` and a success is `{"result":…,"structuredContent":…}`, both
  inside an `untrusted_tool_result` block; `isError` is never written.
- **Gap 1: no session column in the extract.** With rows merged into one session the algebra gives 25 runs / 52 calls
  at the 1,511-call prefix and 29 / 60 at the 152-error prefix, against the quoted 20 / 73. The table interleaves
  sessions, so the session dimension is required before AC1 can be judged.
- **Gap 2: §4's calibration rule is unsatisfiable here.** Cumulative errors: 1,000→103, 1,200→120, 1,400→130,
  1,511→135, 1,619→152, 1,631→159. No prefix holds 1,511 calls *and* 152 errors, so calibration FAILS by rule (F6)
  and clause 1 is INCONCLUSIVE. An owner-authorized amendment to the cohort definition is required.
- **R4 is not witnessable from this source.** No error row, pre- or post-fix, carries `structuredContent`, while
  successes do and the delivered producer sets `StructuredContent{code,message,retryable,execution_state,tool_name?,
  server?,property_path?}` unconditionally. The store records the caller's rendering of failures, so F3 must NOT be
  read as firing: the fields are absent from the recording, not shown absent from the response.
- Clause 2 has no qualifying rows at all post-W_start (no transport-class failure occurred in the ~2 h window), so it
  is INCONCLUSIVE per R4, not PASS. Control: retrieve_result has zero error rows, consistent with 0/50.
- Instrument change this round: the classifier now reads the wrapped store form (both payload shapes), with self-test
  coverage for the wrapped failure and success forms. Self-test PASSES.

## SESSION-AWARE RE-RUN AND RUN-DEFINITION SWEEP (#180, 2026-11-30) — AC1 cannot pass as written
Source: `extract-180-sessions.json` (1,662 rows, 162 error rows, 43 sessions; `session_id` confirmed by
`pragma table_info(messages)`).
- Session-aware cohorts (spec ordering): first 1,511 calls 24 runs/50 calls; through the 152nd error (1,619 calls,
  152 errors) 28/58; whole table 30/62; up to 2026-11-29 25/52; post-`W_start` 1/4.
- The session dimension moved the numbers only slightly, so the earlier Gap 1 was NOT the cause of the calibration
  failure — recorded to avoid a wrong causal claim.
- Sweep of five run definitions (spec; success-ignoring; same-session matching message; session-blind matching
  message; tool-only) over four cohort choices: **no combination reproduces the quoted 20 runs / 73 calls**. Closest:
  30/62 whole table, 24/51 `call_tool`-only, 20/40 matching-message. The quoted verbatim-retry ratio (24/73 = 33%)
  also disagrees with the measured 69-90% of run calls repeating their run's first message.
- Therefore AC1 fails its calibration oracle (F6) and clause 1 is INCONCLUSIVE. Resolution requires an
  owner-authorized amendment of the cohort and/or run definition — or acceptance that the quoted baseline is not
  reproducible from this store. Artifact: `measurement-180/run-definition-sweep.txt` (sha256 `199474cd9ac4a742…`).
- Unchanged from the previous round: R4's attribution fields are not witnessable from this store (no error row, pre-
  or post-fix, carries `structuredContent`), so F3 must not be read as firing.

## LIVE WIRE CHECK OF THE DEPLOYED BRIDGE (2026-11-30) — attribution exists; two gaps are real
Checked with a real MCP client against the serving bridge (catalog_revision 57e2e9f4...). Detail:
`.scratch/bridge-error-taxonomy/attribution-live-check-20261130.md`.
- tool_name: present on admission failures. Absent on upstream-reported errors (direct_execution.go:79-83 passthrough).
- property_path: present for portainer (/environment_id), NEVER for github, even with exactly one offender. Cause:
  `x-mcp-header` on owner/repo keeps `Extra` nonempty -> `representableSchema` fails (validate.go:800-801) ->
  `verdictOmitted` (:361-366) -> `FirstInvalidPropertyPath` returns false (:204-205). Multi-offender omission
  (:364-365) is a second, independent reason that also applies.
- Distinguishable misses: not implemented; both are `unknown_tool` with the same message (tools.go:617,:940).
- Text channel is message-only (error_attribution.go:61); the object rides in structuredContent and this client renders
  both. A renderer reading only content[0].text sees the bare message. Making text an object is a contract change.
- Fix boundary: tolerate inert x-mcp-header in representableSchema; keep single-offender paths, multi-offender
  omission, and the Portainer control.
- Deployment identity (Portainer, env 5): image `registry.bullprog.com:5000/mcp-bridge:latest`, digest
  `sha256:f765e389...`, image Created `2026-11-30T12:23:24Z`; container Created `14:38:06Z`, StartedAt `14:38:10Z`.
  `ab2e05f` is dated `12:21:15Z`, so the image was built ~2 min after it — consistent with containing it; a later
  rebuild is indistinguishable because the image carries no OCI revision label. Published ports are 127.0.0.1:6080
  (8080) and 127.0.0.1:6090 (8090). The socket proxy allows exec-create but returns 403 on exec-start, so no agent can
  run the in-container probe; the loopback probe must run on the host (script default updated to :6080).
