#!/usr/bin/env node
// Measurement instrument for issue #180 — implements `.scratch/bridge-error-taxonomy/spec-180-r1.md`
// §4 exactly: the query, the classifier, the run algebra, the verdict functions and the report artifact.
//
// Read-only by construction: the store is opened with sqlite3's `-readonly` flag, and nothing here writes
// outside the measurement artifact directory.
//
// Usage:
//   node measure-180.mjs --selftest
//   node measure-180.mjs --precondition [--image-digest <d>] [--started-at <iso>] [--store <path>]
//   node measure-180.mjs --store <state.db> --w-start <epoch-seconds> [--image-digest <d>] [--started-at <iso>]
//   node measure-180.mjs --rows <rows.json> --w-start <epoch-seconds>        # offline, from a frozen extract
//
// Options:
//   --session-column <name>   session identifier column; default `session_id`. If absent from the extract,
//                             every row is treated as one session and the deviation is recorded (§4).
//   --error-key <name>        serialized error indicator; default `isError` (§3 gap (c): unverified until a
//                             real row is read — the classifier also accepts `is_error` and `error`).
//   --calibration-end <ts>    override the derived calibration cutoff (§4 defines it deterministically).
//   --out <dir>               artifact directory; default `.scratch/bridge-error-taxonomy/measurement-180`.
//
// The verdicts are pure functions of the row set, so a frozen extract can be re-evaluated without the store.

import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';

// ---------------------------------------------------------------- spec constants (§4)
const CALIBRATION_LOWER_BOUND = 1795720000; // #177's `timestamp > 1795720000`
const CALIBRATION_CALLS = 1511;             // #177 quoted
const CALIBRATION_ERRORS = 152;             // #177 quoted
const CALIBRATION_RUNS = 20;                // #177 quoted
const CALIBRATION_RETRY_CALLS = 73;         // #177 quoted
const P0 = 0.48;                            // baseline retry-run share 73/152
const THRESHOLD_SHARE = 0.24;               // "materially reduced": >= 50% relative reduction
const ALPHA = 0.05;
const MIN_ERROR_ROWS = 25;
const MIN_WINDOW_SECONDS = 24 * 60 * 60;
const TRANSPORT_MESSAGES = [
  'the upstream call did not complete',
  'the server of this tool is not available',
];
const DRAINING_MESSAGE = 'the server of this tool is draining';
const BRIDGE_OWNED_MESSAGES = [
  "arguments do not satisfy the tool's stored input schema",
  'no such tool in the published catalog',
];
const CALLER_OWNED_PREFIXES = [
  'top_k is outside the configured bounds',
  'MCP server \'Tool\' rejected the last N calls',
];
const CONTROL_TOOL = 'retrieve_result';
const FIXED_IMAGE_DIGEST = 'sha256:f765e389'; // prefix; full digest pinned by T1's precondition record

function queryFor(where) {
  return `select tool_name, content, timestamp, rowid\nfrom messages\nwhere role='tool' and tool_name like 'mcp__Tool__%'\n  and ${where}\norder by timestamp, rowid;`;
}

// ---------------------------------------------------------------- math: exact one-sided binomial test
function logGamma(x) {
  const g = [676.5203681218851, -1259.1392167224028, 771.32342877765313, -176.61502916214059,
    12.507343278686905, -0.13857109526572012, 9.9843695780195716e-6, 1.5056327351493116e-7];
  if (x < 0.5) return Math.log(Math.PI / Math.sin(Math.PI * x)) - logGamma(1 - x);
  const z = x - 1;
  let a = 0.99999999999980993;
  const t = z + 7.5;
  for (let i = 0; i < g.length; i += 1) a += g[i] / (z + i + 1);
  return 0.5 * Math.log(2 * Math.PI) + (z + 0.5) * Math.log(t) - t + Math.log(a);
}

function logBinomCoefficient(n, k) {
  return logGamma(n + 1) - logGamma(k + 1) - logGamma(n - k + 1);
}

// P(X <= k) for X ~ Binomial(n, p0) — the one-sided exact test §4 requires.
export function binomialLowerTail(n, k, p0) {
  if (k < 0) return 0;
  if (k >= n) return 1;
  const logs = [];
  for (let i = 0; i <= k; i += 1) {
    logs.push(logBinomCoefficient(n, i) + i * Math.log(p0) + (n - i) * Math.log(1 - p0));
  }
  const max = Math.max(...logs);
  const sum = logs.reduce((acc, value) => acc + Math.exp(value - max), 0);
  return Math.min(1, Math.exp(max) * sum);
}

// ---------------------------------------------------------------- classifier (§4)
// Extracts the payload the store actually records: the caller wraps tool results in an `untrusted_tool_result`
// block and puts the JSON payload after the header paragraph (spec §3 gaps (a)/(c), resolved from real rows on
// 2026-11-30: failures serialize as `{"error": "<string>"}` and successes as `{"result":…,"structuredContent":…}`;
// `isError` is never written by the store).
export function embeddedPayload(text) {
  if (typeof text !== 'string') return null;
  const end = text.lastIndexOf('</untrusted_tool_result>');
  const body = end === -1 ? text : text.slice(0, end);
  const blank = body.indexOf('\n\n');
  const candidate = (blank === -1 ? body : body.slice(blank + 2)).trim();
  try {
    const parsed = JSON.parse(candidate);
    return parsed && typeof parsed === 'object' ? parsed : null;
  } catch {
    return null;
  }
}

export function classifyRow(row, options = {}) {
  const errorKey = options.errorKey ?? 'isError';
  const raw = row.content ?? '';
  let parsed = null;
  try {
    const direct = JSON.parse(raw);
    parsed = direct && typeof direct === 'object' ? direct : null;
  } catch {
    parsed = embeddedPayload(raw);
  }
  if (!parsed) return { unclassifiable: true, row };
  const primitiveError = parsed[errorKey];
  const isError = primitiveError === true || parsed.is_error === true
    || parsed.error !== undefined
    || (parsed.isError !== undefined && parsed.isError !== false);
  if (!isError) return { error: false, row, parsed };
  const bare = typeof parsed.error === 'string' ? parsed.error : undefined;
  const structured = parsed.structuredContent ?? parsed.structured_content ?? {};
  const firstText = Array.isArray(parsed.content) && parsed.content[0] && typeof parsed.content[0].text === 'string'
    ? parsed.content[0].text
    : (typeof parsed.text === 'string' ? parsed.text : undefined);
  const message = typeof structured.message === 'string' ? structured.message : (bare ?? firstText);
  const target = typeof structured.tool_name === 'string' ? structured.tool_name : row.tool_name;
  const server = typeof structured.server === 'string' && structured.server.length > 0 ? structured.server : null;
  const propertyPath = typeof structured.property_path === 'string' && structured.property_path.length > 0
    ? structured.property_path
    : null;
  return { error: true, row, parsed, structured, message, target, server, propertyPath };
}

// ---------------------------------------------------------------- run algebra (§4, normative)
// Within each session, walk rows in (timestamp, rowid) order maintaining a current run. A run starts at the
// first row and after each of: a session change, a tool_name change from the previous row, a non-error previous
// row, and at the window start. The run extends when the current row is an error row with the run's tool_name.
export function runAlgebra(ordered, options = {}) {
  const sessionOf = row => (options.sessionColumn ? row[options.sessionColumn] : row.session_id) ?? '<all>';
  const runs = [];
  let current = null;
  for (const row of ordered) {
    const session = sessionOf(row);
    // A non-error row cannot extend a run and cannot start one: it closes whatever is open.
    if (row.__error !== true) {
      if (current) { runs.push(current); current = null; }
      continue;
    }
    const boundary = current === null
      || current.session !== session
      || current.toolName !== row.tool_name;
    if (boundary) {
      if (current) runs.push(current);
      current = { session, toolName: row.tool_name, rows: [], calls: 0, start: row.timestamp };
    }
    current.rows.push(row);
    current.calls += 1;
    current.end = row.timestamp;
  }
  if (current) runs.push(current);
  // Every run holds only error rows by construction, so a retry run is simply one of length >= 2.
  const retryRuns = runs.filter(run => run.rows.length >= 2);
  return {
    runs,
    retryRuns: retryRuns.length,
    retryCalls: retryRuns.reduce((total, run) => total + run.rows.length, 0),
  };
}

// ---------------------------------------------------------------- cohorts and verdicts (§4)
export function delimitateCalibration(rows) {
  const within = rows.filter(row => row.timestamp > CALIBRATION_LOWER_BOUND)
    .sort((a, b) => (a.timestamp - b.timestamp) || (a.rowid - b.rowid));
  let calls = 0;
  let errors = 0;
  for (let index = 0; index < within.length; index += 1) {
    calls += 1;
    if (within[index].__result?.error === true) errors += 1;
    if (calls === CALIBRATION_CALLS && errors === CALIBRATION_ERRORS) {
      return { end: within[index].timestamp, rows: within.slice(0, index + 1), calls, errors };
    }
  }
  return null;
}

export function calibrationVerdict(calibration) {
  if (!calibration) return { verdict: 'FAIL', reason: 'no cutoff reproduces 1,511 calls / 152 error rows' };
  const algebra = runAlgebra(calibration.rows);
  const ok = algebra.retryCalls === CALIBRATION_RETRY_CALLS && algebra.retryRuns === CALIBRATION_RUNS;
  return {
    verdict: ok ? 'PASS' : 'FAIL',
    observed: { retryCalls: algebra.retryCalls, retryRuns: algebra.retryRuns },
    expected: { retryCalls: CALIBRATION_RETRY_CALLS, retryRuns: CALIBRATION_RUNS },
  };
}

function stratumOf(message) {
  if (typeof message !== 'string') return null;
  if (BRIDGE_OWNED_MESSAGES.includes(message)) return 'bridge-owned';
  if (CALLER_OWNED_PREFIXES.some(prefix => message.startsWith(prefix))) return 'caller-owned';
  return null;
}

export function cohortVerdicts(cohortRows, options) {
  const errorRows = cohortRows.filter(row => row.__result?.error === true);
  const ordered = [...cohortRows].sort((a, b) => (a.timestamp - b.timestamp) || (a.rowid - b.rowid));
  const algebra = runAlgebra(ordered, options);
  const share = errorRows.length > 0 ? algebra.retryCalls / errorRows.length : null;
  const windowSeconds = options.windowSeconds ?? 0;
  const pValue = errorRows.length > 0
    ? binomialLowerTail(errorRows.length, algebra.retryCalls, P0)
    : null;

  const classTable = new Map();
  for (const row of errorRows) {
    const key = row.__result?.message ?? '(unclassifiable message)';
    const entry = classTable.get(key) ?? { message: key, calls: 0, errorRows: 0, retryRuns: 0, retryCalls: 0, stratum: stratumOf(key) };
    entry.calls += 1;
    entry.errorRows += 1;
    classTable.set(key, entry);
  }
  const inRun = new Set();
  for (const run of algebra.runs.filter(run => run.rows.length >= 2)) {
    for (const row of run.rows) inRun.add(row);
    const key = run.rows[0].__result?.message ?? '(unclassifiable message)';
    const entry = classTable.get(key);
    if (entry) { entry.retryRuns += 1; entry.retryCalls += run.rows.length; }
  }

  const insufficient = errorRows.length < MIN_ERROR_ROWS || windowSeconds < MIN_WINDOW_SECONDS;
  const reasons = [];
  if (errorRows.length < MIN_ERROR_ROWS) reasons.push(`error rows ${errorRows.length} < ${MIN_ERROR_ROWS}`);
  if (windowSeconds < MIN_WINDOW_SECONDS) reasons.push(`window ${windowSeconds}s < ${MIN_WINDOW_SECONDS}s`);

  let clause1;
  if (calibrationVerdict(options.calibration).verdict !== 'PASS') clause1 = { verdict: 'INCONCLUSIVE', reasons: ['calibration failed (F6): the run definition is uncalibrated'] };
  else if (insufficient) clause1 = { verdict: 'INCONCLUSIVE', reasons };
  else if (share !== null && share <= THRESHOLD_SHARE && pValue < ALPHA) clause1 = { verdict: 'PASS', share, pValue };
  else clause1 = { verdict: 'FAIL', share, pValue, reasons: ['share > threshold or the exact test does not reject 48.0%'] };

  const qualifying = ordered.filter(row => row.timestamp >= (options.wStart ?? 0))
    .filter(row => row.__result?.error === true && TRANSPORT_MESSAGES.includes(row.__result?.message));
  let clause2;
  if (qualifying.length === 0) clause2 = { verdict: 'INCONCLUSIVE', reasons: ['zero qualifying newly emitted transport rows'], count: 0 };
  else {
    const missing = qualifying.filter(row => !row.__result?.server);
    clause2 = missing.length === 0
      ? { verdict: 'PASS', count: qualifying.length, attributed: qualifying.length }
      : { verdict: 'FAIL', count: qualifying.length, unattributed: missing.length };
  }

  const controlErrors = errorRows.filter(row => row.tool_name === CONTROL_TOOL).length;
  const control = controlErrors === 0
    ? { verdict: 'PASS', errorRows: 0, baseline: '0/50' }
    : { verdict: 'FAIL', errorRows: controlErrors, baseline: '0/50' };

  return { errorRows, calls: cohortRows.length, algebra, share, pValue, classTable, inRun, clause1, clause2, control, reasons };
}

// ---------------------------------------------------------------- io
function readRowsFile(file) {
  const parsed = JSON.parse(readFileSync(file, 'utf8'));
  return Array.isArray(parsed) ? parsed : (parsed.rows ?? []);
}

function readStore(storePath, where) {
  const sql = queryFor(where);
  const result = spawnSync('sqlite3', ['-readonly', '-json', storePath, sql], { encoding: 'utf8' });
  if (result.status !== 0) {
    return { ok: false, error: (result.stderr || '').trim() || `sqlite3 exited ${result.status}`, sql };
  }
  const text = (result.stdout || '').trim();
  return { ok: true, rows: text ? JSON.parse(text) : [], sql };
}

function prepare(rows, options) {
  return rows.map(row => ({
    tool_name: row.tool_name,
    content: row.content,
    timestamp: Number(row.timestamp),
    rowid: Number(row.rowid ?? 0),
    session_id: row[options.sessionColumn] ?? row.session_id ?? undefined,
    __result: classifyRow(row, options),
  }));
}

// ---------------------------------------------------------------- self-test
function selftest() {
  const failures = [];
  const ok = (name, condition) => { if (!condition) failures.push(name); };

  // exact binomial: P(X<=1) for n=10, p=0.5 == 11/1024
  ok('binomial n=10 k=1', Math.abs(binomialLowerTail(10, 1, 0.5) - 11 / 1024) < 1e-12);
  ok('binomial lower bound', binomialLowerTail(10, -1, 0.5) === 0);
  ok('binomial upper bound', binomialLowerTail(10, 10, 0.5) === 1);
  // a materially reduced cohort must reject 48%
  ok('binomial rejects at 5/100', binomialLowerTail(100, 5, P0) < ALPHA);
  ok('binomial does not reject at 45/100', binomialLowerTail(100, 45, P0) >= ALPHA);
  // boundary: exactly the threshold share is a PASS condition by value, but the test decides
  ok('binomial is monotone', binomialLowerTail(50, 12, P0) < binomialLowerTail(50, 13, P0));

  // run algebra: session change / tool change / non-error row / length-1 runs
  const mk = (tool, ts, error = true, session = 's1') => ({
    tool_name: tool, timestamp: ts, rowid: ts, session_id: session, __error: error,
    __result: { error },
  });
  const rows = [
    mk('call_tool', 1), mk('call_tool', 2),            // run of 2  -> retry run
    mk('call_tool', 3, false), mk('call_tool', 4),      // non-error breaks; run of 1
    mk('search_tools', 5), mk('search_tools', 6), mk('search_tools', 7), // tool change; run of 3
    mk('call_tool', 8, true, 's2'), mk('call_tool', 9, true, 's2'),      // session change; run of 2
  ];
  const algebra = runAlgebra(rows, { sessionColumn: 'session_id' });
  ok('run count', algebra.retryRuns === 3);
  ok('retry calls', algebra.retryCalls === 2 + 3 + 2);

  // classifier shapes
  const withStructured = classifyRow({
    tool_name: 'call_tool',
    content: JSON.stringify({ isError: true, content: [{ type: 'text', text: 'fallback' }], structuredContent: { message: 'the upstream call did not complete', server: 'second-brain', tool_name: 'second_brain__wiki_read_note' } }),
  });
  ok('classifier error', withStructured.error === true);
  ok('classifier message', withStructured.message === 'the upstream call did not complete');
  ok('classifier server', withStructured.server === 'second-brain');
  ok('classifier target from structured content', withStructured.target === 'second_brain__wiki_read_note');
  const textOnly = classifyRow({
    tool_name: 'call_tool',
    content: JSON.stringify({ isError: true, content: [{ type: 'text', text: 'no such tool in the published catalog' }] }),
  });
  ok('classifier falls back to first text block', textOnly.message === 'no such tool in the published catalog');
  ok('classifier target falls back to column', textOnly.target === 'call_tool');
  ok('classifier server absent', textOnly.server === null);
  ok('classifier unparseable', classifyRow({ tool_name: 'x', content: 'not json' }).unclassifiable === true);
  const wrapped = classifyRow({
    tool_name: 'mcp__Tool__call_tool',
    content: '<untrusted_tool_result source="mcp__Tool__call_tool">\nHeader text here.\n\n{"error":"no such tool in the published catalog"}\n</untrusted_tool_result>',
  });
  ok('classifier reads the wrapped store form', wrapped.error === true && wrapped.message === 'no such tool in the published catalog');
  ok('classifier targets the row tool when no structured content',
    wrapped.target === 'mcp__Tool__call_tool' && wrapped.server === null);
  ok('classifier rejects wrapped non-payload text',
    classifyRow({ tool_name: 'x', content: '<untrusted_tool_result source="x">\nHeader.\n\nnot json\n</untrusted_tool_result>' }).unclassifiable === true);
  const wrappedSuccess = classifyRow({
    tool_name: 'mcp__Tool__call_tool',
    content: '<untrusted_tool_result source="mcp__Tool__call_tool">\nHeader.\n\n{"result":"ok","structuredContent":{"server":"portainer","tool_name":"portainer__EndpointList"}}\n</untrusted_tool_result>',
  });
  ok('classifier leaves wrapped successes out of the error set', wrappedSuccess.error === false);

  // (the cutoff search is covered end-to-end below on a cohort of real size)

  // verdict gating: insufficient sample is INCONCLUSIVE, never PASS
  const thin = [{ tool_name: 'call_tool', timestamp: 1, rowid: 1, content: '{}', __result: { error: true, message: 'x' } }];
  const thinVerdicts = cohortVerdicts(thin, { calibration: null, wStart: 1, windowSeconds: 1 });
  ok('insufficient sample is INCONCLUSIVE', thinVerdicts.clause1.verdict === 'INCONCLUSIVE');
  ok('zero qualifying transport rows is INCONCLUSIVE', thinVerdicts.clause2.verdict === 'INCONCLUSIVE');
  ok('control passes with no errors', thinVerdicts.control.verdict === 'PASS');

  // end-to-end: a synthetic cohort that reproduces the quoted baseline, then a materially reduced post-deploy
  // cohort — exercises calibration delimitation, the verdict functions and the control together.
  const errorRow = (ts, tool, message, server) => ({
    tool_name: tool, timestamp: ts, rowid: ts, session_id: 's', __error: true,
    __result: { error: true, message, server: server ?? null },
  });
  const plainRow = (ts, tool = 'call_tool') => ({
    tool_name: tool, timestamp: ts, rowid: ts, session_id: 's', __error: false, __result: { error: false },
  });
  let clock = CALIBRATION_LOWER_BOUND;
  const nextTs = () => (clock += 1);
  const synthetic = [];
  let fillersLeft = CALIBRATION_CALLS - CALIBRATION_ERRORS; // 1359
  const takeFiller = () => { fillersLeft -= 1; synthetic.push(plainRow(nextTs())); };
  const runLengths = [...Array(13).fill(3), ...Array(6).fill(4), 10]; // 20 runs, 73 error rows
  for (const length of runLengths) {
    takeFiller();
    for (let i = 0; i < length; i += 1) synthetic.push(errorRow(nextTs()));
  }
  for (let i = 0; i < CALIBRATION_ERRORS - CALIBRATION_RETRY_CALLS; i += 1) { // 79 isolated errors
    takeFiller();
    synthetic.push(errorRow(nextTs()));
  }
  while (fillersLeft > 0) takeFiller();
  ok('synthetic calibration cohort size', synthetic.length === CALIBRATION_CALLS);
  ok('synthetic filler budget exhausted', fillersLeft === 0);
  const calibrationSynthetic = delimitateCalibration(synthetic);
  ok('synthetic cohort delimitated at 1,511 calls / 152 errors',
    calibrationSynthetic !== null && calibrationSynthetic.calls === CALIBRATION_CALLS
    && calibrationSynthetic.errors === CALIBRATION_ERRORS);
  ok('synthetic calibration reproduces 73 calls in 20 runs',
    calibrationVerdict(calibrationSynthetic).verdict === 'PASS');

  // post-deploy cohort: 40 error rows in 4 runs of 2 (8 retry calls, share 0.20), spread over > 24h,
  // 2 attributed transport rows, and a clean retrieve_result control.
  const wStart = clock + 10;
  const cohort = [];
  let cohortClock = wStart;
  const nextCohortTs = () => (cohortClock += 3600);
  for (let index = 0; index < 4; index += 1) {
    cohort.push(plainRow(nextCohortTs()));
    cohort.push(errorRow(nextCohortTs(), 'call_tool', "arguments do not satisfy the tool's stored input schema", null));
    cohort.push(errorRow(nextCohortTs(), 'call_tool', "arguments do not satisfy the tool's stored input schema", null));
  }
  for (let index = 0; index < 32; index += 1) {
    cohort.push(plainRow(nextCohortTs()));
    cohort.push(errorRow(nextCohortTs(), 'search_tools', 'no such tool in the published catalog', null));
  }
  cohort.push(errorRow(nextCohortTs(), 'call_tool', 'the upstream call did not complete', 'second-brain'));
  cohort.push(plainRow(nextCohortTs()));
  cohort.push(errorRow(nextCohortTs(), 'call_tool', 'the server of this tool is not available', 'github'));
  cohort.push(plainRow(nextCohortTs(), 'retrieve_result'));
  const windowSeconds = Math.max(...cohort.map(row => row.timestamp)) - wStart;
  const verdicts = cohortVerdicts(cohort, {
    calibration: calibrationSynthetic, wStart, windowSeconds, sessionColumn: 'session_id',
  });
  ok(`synthetic cohort has 42 error rows (observed ${verdicts.errorRows.length})`, verdicts.errorRows.length === 42);
  ok(`synthetic retry calls are 8 (observed ${verdicts.algebra.retryCalls})`, verdicts.algebra.retryCalls === 8);
  ok(`synthetic share is 8/42 (observed ${verdicts.share})`, Math.abs(verdicts.share - 8 / 42) < 1e-12);
  ok('synthetic window exceeds 24h', windowSeconds >= MIN_WINDOW_SECONDS);
  ok('clause 1 PASS on a calibrated, reduced cohort', verdicts.clause1.verdict === 'PASS');
  ok('clause 2 PASS when every transport row is attributed', verdicts.clause2.verdict === 'PASS');
  ok('control PASS when retrieve_result has no error rows', verdicts.control.verdict === 'PASS');
  const unattributed = cohort.map(row => (row.__result.message === 'the upstream call did not complete'
    ? { ...row, __result: { ...row.__result, server: null } } : row));
  ok('clause 2 FAIL when a transport row loses its server',
    cohortVerdicts(unattributed, { calibration: calibrationSynthetic, wStart, windowSeconds, sessionColumn: 'session_id' }).clause2.verdict === 'FAIL');
  ok('calibration is the gate for clause 1',
    cohortVerdicts(cohort, { calibration: null, wStart, windowSeconds, sessionColumn: 'session_id' }).clause1.verdict === 'INCONCLUSIVE');

  if (failures.length) {
    console.error(`selftest FAILED (${failures.length}): ${failures.join(', ')}`);
    return 1;
  }
  console.log('selftest PASSED (run algebra, classifier, exact binomial, calibration search, verdict gating)');
  return 0;
}

// ---------------------------------------------------------------- precondition record (T1)
function preconditionRecord(options) {
  const probes = [
    ['direct read of the container path', '/opt/data/state.db', existsSync('/opt/data/state.db')],
    ['direct read of the host path', '/srv/hermes/data/state.db', existsSync('/srv/hermes/data/state.db')],
    ['local sqlite3', 'sqlite3', spawnSync('which', ['sqlite3'], { encoding: 'utf8' }).status === 0],
  ];
  const ssh = spawnSync('ssh', ['-o', 'BatchMode=yes', '-o', 'ConnectTimeout=6', 'docker-lxc.localdomain', 'true'], { encoding: 'utf8' });
  const fixed = options['fixed-digest'] ?? options.fixedDigest ?? null;
  const running = options['running-digest'] ?? options.runningDigest ?? null;
  const startedAt = options['running-started-at'] ?? options.runningStartedAt ?? null;
  const startedEpoch = startedAt ? Math.floor(new Date(startedAt).getTime() / 1000) : null;
  const learnedSourceReachable = options['source-reachable'] ?? options.sourceReachable;
  const sourceReachable = learnedSourceReachable === undefined || learnedSourceReachable === null
    ? null
    : String(learnedSourceReachable) === 'yes';
  const fixedBuildServing = Boolean(fixed && running && fixed === running);
  const ready = fixedBuildServing && sourceReachable === true;
  const blockingFacts = [];
  if (!fixedBuildServing) blockingFacts.push('the running container does not carry the fixed image digest');
  if (sourceReachable !== true) blockingFacts.push('no read-only path to the store exists from this session (direct read absent, ssh refused, docker proxy HTTP-only)');
  return {
    task: 'T1 - precondition and build-identity verification (#180)',
    outcome: ready ? 'READY' : 'BLOCKED',
    fixedImageDigest: fixed,
    runningImageDigest: running,
    runningStartedAt: startedAt,
    fixedBuildServing,
    wStart: startedEpoch,
    storePath: options.store ?? '/srv/hermes/data/state.db',
    sourceReachable,
    queryExecutes: ready,
    probes: {
      directReads: probes,
      sshExitStatus: ssh.status,
      sshError: (ssh.stderr || '').trim().split('\n').slice(-1)[0] ?? '',
    },
    blockingFacts,
    note: ready
      ? 'Preconditions hold: the fixed digest is serving and the store is reachable. The measurement may run; the window is sufficient only >= 24 h after wStart.'
      : 'Every downstream task (T2-T5) is blocked on this record. This is not a measurement result and must never be reported as PASS.',
  };
}

// ---------------------------------------------------------------- main
function main(argv) {
  const options = {};
  for (let index = 0; index < argv.length; index += 1) {
    const token = argv[index];
    if (!token.startsWith('--')) continue;
    const key = token.slice(2);
    if (key === 'selftest' || key === 'precondition') { options[key] = true; continue; }
    const value = argv[index + 1];
    options[key] = value;
    options[key.replace(/-([a-z])/g, (_, letter) => letter.toUpperCase())] = value;
    index += 1;
  }
  if (options.selftest) return selftest();

  const outDir = options.out ?? '.scratch/bridge-error-taxonomy/measurement-180';
  if (!existsSync(outDir)) mkdirSync(outDir, { recursive: true });

  if (options.precondition) {
    const record = preconditionRecord(options);
    const target = path.join(outDir, 'preconditions.json');
    writeFileSync(target, `${JSON.stringify(record, null, 2)}\n`);
    console.log(JSON.stringify({ ok: true, outcome: record.outcome, artifact: target }));
    return 0;
  }

  if (!options['w-start']) {
    console.error('refusing: --w-start (the fixed container\'s StartedAt as epoch seconds) is required; run --precondition first');
    return 2;
  }

  let raw;
  let sql = null;
  if (options.rows) {
    raw = readRowsFile(options.rows);
  } else if (options.store) {
    const read = readStore(options.store, `timestamp >= ${Number(options['w-start'])}`);
    if (!read.ok) {
      console.error(JSON.stringify({ ok: false, blocked: true, error: read.error, sql: read.sql }));
      return 1;
    }
    raw = read.rows; sql = read.sql;
  } else {
    console.error('refusing: provide --store <state.db> or --rows <rows.json>');
    return 2;
  }

  const rows = prepare(raw, options);
  const calibrationRows = options['calibration-end']
    ? rows.filter(row => row.timestamp > CALIBRATION_LOWER_BOUND && row.timestamp <= Number(options['calibration-end']))
    : rows.filter(row => row.timestamp > CALIBRATION_LOWER_BOUND);
  const calibration = delimitateCalibration(calibrationRows.length ? calibrationRows : rows);
  const cohort = rows.filter(row => row.timestamp >= Number(options['w-start']));
  const timestamps = cohort.map(row => row.timestamp);
  const windowSeconds = timestamps.length ? Math.max(...timestamps) - Number(options['w-start']) : 0;
  const verdicts = cohortVerdicts(cohort, {
    calibration, wStart: Number(options['w-start']), windowSeconds, sessionColumn: options['session-column'],
  });

  const machine = {
    generatedBy: 'measure-180.mjs',
    query: sql ?? queryFor(`timestamp >= ${Number(options['w-start'])}`),
    wStart: Number(options['w-start']),
    wEnd: timestamps.length ? Math.max(...timestamps) : null,
    windowSeconds,
    calls: verdicts.calls,
    errorRows: verdicts.errorRows.length,
    calibration: calibrationVerdict(calibration),
    share: verdicts.share,
    exactTestPValue: verdicts.pValue,
    clause1: verdicts.clause1,
    clause2: verdicts.clause2,
    control: verdicts.control,
    classTable: [...verdicts.classTable.values()],
    sessionColumn: options['session-column'] ?? 'session_id',
    errorKey: options['error-key'] ?? 'isError',
  };
  writeFileSync(path.join(outDir, 'verdicts.json'), `${JSON.stringify(machine, null, 2)}\n`);
  console.log(JSON.stringify({ ok: true, artifacts: [path.join(outDir, 'verdicts.json')], clause1: verdicts.clause1.verdict, clause2: verdicts.clause2.verdict, control: verdicts.control.verdict }));
  return 0;
}

if (import.meta.url === `file://${process.argv[1]}`) process.exit(main(process.argv.slice(2)));
