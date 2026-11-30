# Issue #180 — integrated re-measurement: report

**Status: BLOCKED — no verdict has been produced, and none may be reported as PASS.**
Task T1 terminates BLOCKED, and by the specification every dependent task (T2–T5) is blocked with it.

Specification: `.scratch/bridge-error-taxonomy/spec-180-r1.md` (sha256
`e79e0d9a7e537b3f73d63c0f6a86c2b953552fc1f7702d8ae345a95da7c33cca`, `spec-lint: clean (6 R, 6 AC)`).
Instrument: `measure-180.mjs` in this directory (implements §4: the query, classifier, run algebra and verdict
functions). Precondition record: `preconditions.json`.

## 1. Preconditions (T1, AC6)

| Item | Value |
|---|---|
| Fixed image digest required | `sha256:f765e389…` (tag `mcp-bridge:ab2e05f`, built 2026-11-30T12:23:24Z) |
| Digest actually running | `sha256:4bcbb90ec63a10d5c53f4a500835dcd521411c9e94dd31a541ec0f0fe8dd032d` (built 2026-11-28) |
| Running container `StartedAt` | `2026-11-29T22:53:21Z` |
| Store path | `/srv/hermes/data/state.db` (host), `/opt/data/state.db` inside container `hermes` |
| Query executes? | **No** |

Blocking facts, each observed: no container has ever started the fixed digest (a `GET /containers/json` filtered by
that ancestor returns empty, and `:latest` resolves to it while the running container was not recreated); the store
is unreachable from a read-only session — a direct read returns `Path '/opt/data/state.db' not found`, SSH to the
host is refused (`claude@docker-lxc.localdomain: Permission denied (publickey)`, our key offered and rejected), and
the docker proxy is HTTP-only with no file or exec channel. There is no local copy of the store.

Because `W_start` must be the fixed container's `StartedAt`, and no such container exists, `W_start` is undefined
and no post-deploy cohort can be delimited. This is precisely AC6's "an empty window is not a pass" case.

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

## 5. To unblock

1. A container running image digest `sha256:f765e389…`, so `W_start` exists.
2. A read-only SQL path to `/srv/hermes/data/state.db` for the measuring session.
3. Then >= 24 h of post-deploy traffic, and the command in §2.
