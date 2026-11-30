# 01 — Integrated re-measurement of the error taxonomy

Mirror of GitHub issue #180 (`[bridge-error-taxonomy] 03 — Integrated re-measurement of the error
taxonomy`), which is the tracker of record. This file exists as the planning-stage ticket source for the
feature state `bridge-error-taxonomy-180`; where this file and the issue disagree, the issue wins.

Type: task
Feature: bridge-error-taxonomy-180 (split from #177 by owner decision: three dependent tickets)
Blocked by: #178, #179 — both CLOSED, delivered on `main` at `ab2e05f5ee18903f939e4579569c78e839cc3b52`.

## Purpose

Integrated re-measurement of the error taxonomy against `/opt/data/state.db` (host path
`/srv/hermes/data/state.db`), read-only, after the attribution (#178) and name-grammar (#179) fixes land.
It settles the wording of #177's acceptance bullet 3 and produces the measured verdict for it.

## Specification

`.scratch/bridge-error-taxonomy/spec-180-r1.md` — frozen at sha256
`e79e0d9a7e537b3f73d63c0f6a86c2b953552fc1f7702d8ae345a95da7c33cca`, `spec-lint: clean (6 R, 6 AC)`.
Owner settled the four design decisions on 2026-11-30: adopt the pre-registered threshold; adopt the run
definition as normative; accept a bounded caller-confound claim; owner performs the preconditions.

## Acceptance (settled at planning 2026-11-30)

- **Run definition (pre-registered).** A *run* is a maximal contiguous sequence of error rows within one
  session carrying the same `tool_name`; rows ordered by (`timestamp`, `rowid`); a session change, a
  `tool_name` change, any non-error row, and the window's start/end each begin a new run. **Retry-run
  count** = runs of length >= 2; **retry-run calls** = their summed lengths. Calibration: applied to the
  #177 cohort it must reproduce **73 calls in 20 runs**, else the measurement is INCONCLUSIVE.
- **Cohort.** `select tool_name, content, timestamp from messages where role='tool' and tool_name like
  'mcp__Tool__%' and timestamp >= W_start`, where `W_start` is the `StartedAt` of the container running
  image digest `sha256:f765e389...` and `W_end` is the read time (>= 24 h after `W_start`). A verdict
  requires **>= 25 error rows**.
- **Threshold ("materially reduced").** PASS when the cohort's retry-run share is **<= 24.0%** (a >= 50%
  relative reduction from the 48.0% baseline, 73/152) **and** a one-sided exact binomial test rejects
  48.0% at alpha = 0.05; absolute run count and calls are reported and must be below 20 and 73 when the
  window is at least as long as #177's.
- **Confound.** Stratify errors bridge-owned (`arguments do not satisfy the tool's stored input schema`;
  `no such tool in the published catalog`) versus caller-owned (`top_k is outside the configured bounds`;
  the per-server pause string). The reduction is bridge-attributable only when the caller-owned stratum is
  stable; otherwise the claim is bounded and the limitation stated.
- **Transport attribution (clause 2).** For every row newly emitted after `W_start` whose message is
  exactly `the upstream call did not complete` or exactly `the server of this tool is not available`, the
  failure's structured content must carry a non-empty `server`. The 16 historical transport rows are
  excluded by the window and never counted. Zero qualifying rows => **INCONCLUSIVE**, not PASS.
- **Falsifiers.** F1 retry share threshold fails in a sufficient cohort; F2 a newly emitted transport row
  lacks `server`; F3 a newly emitted argument-schema rejection from a resolved tool lacks `tool_name` or
  `server`; F4 the bridge-owned stratum's share is not reduced; F5 the `retrieve_result` control
  (baseline 0/50) shows an error row.
- **Preconditions (execution blocked until both hold).** (1) A container runs image digest
  `sha256:f765e389...` (tag `mcp-bridge:ab2e05f`); the running container is pre-fix
  (`sha256:4bcbb90e...`, started 2026-11-29T22:53:21Z), so the deploy is pending. (2) A read-only SQL path
  to `/srv/hermes/data/state.db` exists; none is reachable today.

## Open questions the owner must settle

Settled 2026-11-30: threshold adopted; run definition adopted as normative; bounded confound claim
accepted; owner performs the deploy and provisions the SQL path. Outstanding only: when the deploy occurs.

## Reproduce (read-only)

```
select tool_name, content from messages
where role='tool' and timestamp > 1795720000 and tool_name like 'mcp__Tool__%';
```
