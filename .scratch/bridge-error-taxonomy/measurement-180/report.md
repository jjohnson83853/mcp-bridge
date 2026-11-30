# Issue #180 — integrated re-measurement: report

**Status: INCONCLUSIVE — first real attempt completed (§5).** Clause 1 INCONCLUSIVE, clause 2 INCONCLUSIVE,
control PASS. Precondition 1 holds (the fixed build is serving and `W_start` = 1796049490), and the store has been
read once. **No PASS is claimed and no verdict is final.** §5 records the measured numbers and the two gaps, §6
what remains. No PASS may be reported for a clause whose verdict is INCONCLUSIVE.

Specification: `.scratch/bridge-error-taxonomy/spec-180-r1.md` (sha256
`e79e0d9a7e537b3f73d63c0f6a86c2b953552fc1f7702d8ae345a95da7c33cca`, `spec-lint: clean (6 R, 6 AC)`).
Instrument: `measure-180.mjs` in this directory (implements §4: the query, classifier, run algebra and verdict
functions). Precondition record: `preconditions.json`.

## 1. Preconditions (T1, AC6)

| Item | Value |
|---|---|
| Fixed image digest required | `sha256:f765e389a6a8ec95f54f6ac4a3d48db95116030da11b31986a46ba16f6f0a0ac` (tags `ab2e05f`, `6463669`, `latest`; built 2026-11-30T12:23:24Z) |
| Digest actually running | the same digest — containers `mcp-bridge`, `mcp-bridge-financial`, `mcp-bridge-network` all report it |
| Earliest fixed-build `StartedAt` = `W_start` | `2026-11-30T14:38:10.197216707Z` = epoch **1796049490** |
| Pre-fix digest `sha256:4bcbb90e…` | not running anywhere |
| Store path | `/srv/hermes/data/state.db` (host), `/opt/data/state.db` inside container `hermes` |
| Query executes? | **No** |

Precondition 1 now **holds**: the fixed build is serving, so `W_start` exists. Precondition 2 does not: the store exists
at `/opt/data/state.db` inside `hermes` (a `HEAD /containers/hermes/archive?path=/opt/data/state.db` succeeds where a
control path returns HTTP 404), but no read-only SQL channel to it is available from a measuring session — a direct
read returns not-found, SSH to the host is refused (`Permission denied (publickey)`), the docker proxy is HTTP-only
and the only live UI is login-gated. Nothing was written to the store.

Because `W_start` is `2026-11-30T14:38:10Z`, a sufficient window (>= 24 h) begins at `2026-12-01T14:38:10Z`. Running
the measurement before then yields INCONCLUSIVE for clause 1 by the specification's own window rule; clause 2 and the
control can still be evaluated, and the calibration leg (AC1) is independent of the window and evaluable as soon as
the store is readable.

## 2. Procedure that will be executed (recorded now, for reproducibility)

Query (calibration and post-deploy cohorts differ only in the time predicate):

```sql
select tool_name, content, timestamp, rowid
from messages
where role='tool' and tool_name like 'mcp__Tool__%'
  and timestamp >= <W_start>
order by timestamp, rowid;
```

Command line, run read-only, writing this report:

```
node .scratch/bridge-error-taxonomy/measurement-180/measure-180.mjs \
  --store /srv/hermes/data/state.db --w-start <fixed container StartedAt, epoch seconds> \
  --image-digest sha256:f765e389… --started-at <ISO> --out .scratch/bridge-error-taxonomy/measurement-180
```

Classifier: a row is an error row iff its `content` parses as JSON with the serialized error indicator true; the
message is the failure structured content's `message`, else the first text block; the target is its `tool_name`,
else the row's `tool_name` column; the server attribution is its `server` when present and non-empty. Two
specification gaps (§3 (a) and (c)) remain open until a real row is read and are parameterised here:
`--session-column` (default `session_id`) and `--error-key` (default `isError`, with `is_error` and a truthy
`error` also accepted). If the session column is absent, every row is one session and the deviation is recorded.

Run algebra: within a session, an error row extends the current run when the run's `tool_name` matches; a session
change, a `tool_name` change, or any non-error row starts a new run. `retryRuns` counts runs of length >= 2 and
`retryCalls` sums their lengths.

Verdict functions: calibration PASS iff `retryCalls == 73 and retryRuns == 20` on the cohort delimited as the
smallest cutoff with exactly 1,511 calls and 152 error rows; clause 1 PASS iff `errorRows >= 25`, window >= 24 h,
`share <= 0.24` and a one-sided exact binomial test of `retryCalls` against `p0 = 0.480` rejects at alpha = 0.05;
clause 2 PASS iff at least one row emitted after `W_start` carries either transport message and every such row has
a non-empty `server`; the control PASSes iff `retrieve_result` shows no error row.

## 3. Verdicts

- Calibration (AC1): **BLOCKED** — no read path, so the 1,511/152 cutoff cannot be derived.
- Clause 1 retry reduction (AC2): **BLOCKED**, and INCONCLUSIVE under any reading, since the window is empty.
- Cohort and confound (AC3): **BLOCKED** — no class table, no class × run cross-tab.
- Clause 2 transport attribution (AC4): **BLOCKED** — the 16 historical rows are outside any window and are never
  counted; zero qualifying new rows could only ever be INCONCLUSIVE.
- Reproducibility and control (AC5): **BLOCKED**.
- Preconditions and build identity (AC6): **BLOCKED** as recorded above.

Falsifiers F1–F5: **not evaluated** (no cohort). F6 (calibration) is not yet determinable. Nothing here is
evidence that the delivered fix works or fails.

## 4. Instrument verification that did run

`node measure-180.mjs --selftest` → PASSED, covering the run algebra (session change, tool change, non-error row,
length-1 runs), the classifier (structured content, first-text-block fallback, target fallback, unparseable rows),
the exact one-sided binomial test (closed-form checks plus reject/no-reject cases), calibration delimitation on a
synthetic cohort that reproduces **73 calls in 20 runs** at exactly 1,511 calls / 152 error rows, and the verdict
gating (PASS on a calibrated reduced cohort, FAIL when a transport row loses its `server`, INCONCLUSIVE for thin
samples and for a failed calibration, PASS for a clean control). The instrument's logic is therefore verified; what
is missing is the data, not the method.

## 5. First attempt on real rows (2026-11-30) — INCONCLUSIVE, with named reasons

An extract covering `2026-11-26T22:53:57Z` .. `2026-11-30T16:34:07Z` was evaluated (1,631 rows, 159 error rows by
the §4 classifier). Outcome: clause 1 **INCONCLUSIVE**, clause 2 **INCONCLUSIVE**, control **PASS**. No PASS is
claimed, and this section is the evidence for the two gaps that must be closed before a verdict is possible.

**Gap 1 — the extract has no session column, and the run algebra needs it.** The store serializes a failure as
`{"error": "<message>"}` and a success as `{"result":…,"structuredContent":{…}}` — both wrapped in an
`untrusted_tool_result` block (§3 gaps (a)/(c) now resolved from real rows: the error key is `error`, never
`isError`). With the rows treated as one session, because no session column was extracted:

| cohort | calls | error rows | retry runs | retry calls |
|---|---|---|---|---|
| first 1,511 calls | 1,511 | 135 | 25 | 52 |
| through the 152nd error | 1,619 | 152 | 29 | 60 |
| whole table | 1,631 | 159 | 30 | 62 |
| up to 2026-11-29 end | 1,534 | 140 | 26 | 54 |
| post-`W_start` | 12 | 7 | 1 | 2 |

The table interleaves sessions, so merged ordering destroys most adjacency; the session dimension is what R1's
run algebra is defined over, and its absence can only under-count runs. Re-extraction with the session column is
required before AC1 can be judged.

**Gap 2 — the calibration delimitation rule is unsatisfiable in this table.** §4 delimits the #177 cohort as the
smallest cutoff with exactly 1,511 calls *and* 152 error rows. Measured cumulative error counts: 1,000→103,
1,200→120, 1,400→130, **1,511→135**, **1,619→152**, 1,631→159. No prefix satisfies both numbers, so calibration
terminates FAILED per §4 ("if no such cutoff exists the baseline is not reproducible") and clause 1 is
INCONCLUSIVE by the F6 rule. This is a premise mismatch between the quotation (1,511 calls, 152 errors) and the
table, not a defect of the delivered fix, and it needs an owner-authorized amended cohort definition — for
example the cohort through the 152nd error, or #177's own window end — before any clause-1 verdict.

**Clause 2 note.** Post-`W_start` the rows contain no transport-class failures at all (zero rows matching either
message literal), so clause 2 is INCONCLUSIVE, not PASS, per R4. Separately, and importantly: **no error row in
this store — before or after the fix — carries `structuredContent`**, while successful rows do, and the delivered
producer sets `StructuredContent{code,message,retryable,execution_state,tool_name?,server?,property_path?}` on
every failure it builds. The store therefore records the caller's rendering of a failure, not the bridge's
payload, so this source cannot witness R4's attribution fields. F3 must not be read as firing on that basis: the
absent fields are absent from the recording, not demonstrably absent from the response. Resolving it requires a
source that captures the bridge's payload (wire capture or bridge-side log), or an owner decision to scope R4 to
what the store can witness.

**Control.** `retrieve_result` shows zero error rows in the window, consistent with its quoted 0/50 baseline.

**Session-aware re-run** (extract with `session_id`, 1,662 rows / 162 error rows / **43 sessions**):

| cohort | calls | error rows | runs | calls in runs |
|---|---|---|---|---|
| first 1,511 calls | 1,511 | 135 | 24 | 50 |
| through the 152nd error | 1,619 | 152 | 28 | 58 |
| whole table | 1,662 | 162 | 30 | 62 |
| up to 2026-11-29 end | 1,534 | 140 | 25 | 52 |
| post-`W_start` | 43 | 10 | 1 | 4 |

The session dimension changed the numbers only slightly, so Gap 1 was **not** the cause of the calibration failure.
A sweep of five plausible run definitions (spec ordering; success-ignoring; same-session matching message;
session-blind matching message; tool-only) across four cohort choices, recorded verbatim in
`run-definition-sweep.txt`, found **no combination reproducing the quoted 20 runs / 73 calls**: the closest are
30 runs / 62 calls on the whole table, 24 / 51 restricted to `call_tool`, and 20 / 40 for matching-message runs. The
quoted verbatim-retry ratio (24 of 73 = 33%) likewise does not match the measured 69–90 % of run calls that repeat
their run's first message. AC1 therefore cannot pass on this table with the pre-registered definition, and F6 fires.



## 6. To unblock

1. ~~A container running image digest `sha256:f765e389…`, so `W_start` exists.~~ **Done** — all three containers
   carry that digest, earliest `StartedAt` `2026-11-30T14:38:10Z` (epoch 1796049490).
2. ~~A read-only SQL path to the store.~~ **Done** — an extract covering both cohorts has been evaluated in §5.
3. ~~The session column.~~ **Done** — `session_id` re-extracted (43 sessions); §5 shows it changed the numbers only
   slightly, so it was not the cause of the calibration failure.
4. **An owner-authorized amendment to the cohort *and* run definitions.** §5 Gap 2: no cutoff holds 1,511 calls and
   152 error rows at once. The sweep additionally shows no plausible run definition reproduces 20 runs / 73 calls on
   any cohort. Both must be settled before AC1 can be judged.
5. **A source that can witness R4's attribution fields** (a wire capture or a bridge-side log), or an owner decision
   to scope R4 to what the store records — §5's clause-2 note.
6. A window of >= 24 h after `W_start` (opens `2026-12-01T14:38:10Z`) for the clause-1 verdict itself.
