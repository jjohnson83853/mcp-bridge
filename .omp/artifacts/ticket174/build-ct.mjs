// Build the Critic (CT1) dispatch for candidate bounded-result-schema-compat-r10,
// and add its planned dispatch descriptor to that candidate in the review
// registry (the registry is the coordinator-owned review sidecar; the Critic
// observation binds only after an actual result).
import { readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { canonicalJson, sha } from '/home/opencode/.omp/agent/workflow-policy/execution-contract-binding.mjs';

const root = '/home/opencode/projects/default/mcp-bridge';
const feature = 'bounded-result-schema-compat';
const revision = 'r10';
const candidateId = `${feature}-${revision}`;
const specRel = '.scratch/bounded-result-schema-compat/spec-r10.md';
const specSha = sha(readFileSync(path.join(root, specRel)));
const name = 'CritiqueBoundedResultSchemaCompatR10';
const payloadRel = '.omp/artifacts/ticket174/ct-payload-r10.json';
const statePath = path.join(root, '.omp', 'plans', 'execution-state.json');

const instructions = [
  `# Shared review packet - feature ${feature}, revision ${revision} (Critic stage)`,
  '',
  `Repo: ${root} (Go MCP bridge). Read-only: no edits, no mutating commands.`,
  `Candidate: \`${candidateId}\`, revision ${revision}, author planner. Spec: \`${specRel}\` sha256 ${specSha}.`,
  '',
  'The first stage (CodeReviewer, specification mode) returned APPROVE on this exact candidate;',
  'its findings history is `.omp/artifacts/ticket174/review-code-r2.md` .. `review-code-r10.md`.',
  '',
  '## Owner contract (authoritative)',
  '- Owner cause comment: `.omp/artifacts/ticket174/owner-cause-comment.md`.',
  '- Bounded-path `structuredContent` upstream-verbatim-or-absent; paging envelope under `_meta["mcp-bridge/paging"]`; AC2 = bridge substitution log; AC1 caller-side/out of repo; AC3 bridge failure boundary; paging/retrieval/DIRECT fidelity; SEP-2106 preserved.',
  '',
  'Apply your complete independent SpecDD/TDD assessment against these inputs.',
].join('\n');

const task = [
  '# Target',
  `Perform the independent Critic review of candidate \`${candidateId}\` (revision ${revision}) for the Go MCP bridge at ${root}. Read-only: no edits, no implementation.`,
  '',
  '## Inputs to read',
  `- \`${specRel}\` (sha256 ${specSha}) - the candidate under review.`,
  '- `.scratch/bounded-result-schema-compat/issues/01-bounded-structured-content-schema-compat.md` - the tracer-bullet ticket.',
  '- `.omp/artifacts/ticket174/owner-cause-comment.md` - the owner cause determination (governs).',
  '- `.omp/artifacts/ticket174/review-code-r10.md` - the first-stage APPROVE and its residual LOW advisories; earlier rounds in the same directory.',
  '',
  '## Focus',
  '1. Trace R1-R6 -> AC1-AC8 -> T1-T4 for coverage, falsifiability and task boundedness; flag any requirement without acceptance coverage and any AC without a distinct oracle.',
  '2. Test the design against live source: the bounded delivery path, the `_meta` relocation, the sizing/fit sites (including the duplicate path), the observe vocabulary extension, and the DIRECT-path pass-through.',
  '3. Verify no acceptance is weakened relative to the owner contract and no non-goal is quietly violated.',
  '4. Confirm the observability plan meets the contract (event vocabulary, counter, labels, truncation) and that the AC set verifies it.',
  '5. Report highest-risk assumptions the engineer could get wrong, and any unresolved UNKNOWN that must be closed before implementation.',
  '',
  '## Output',
  'Give your verdict in the installed Critic form: a `### Verdict` heading followed by exactly one of PASS, REVISE or BLOCKED. Support it with evidence-backed findings (stable ids, class, severity, confidence, file:line anchors) and a <=3072 UTF-8 `handoff`.',
].join('\n');

const seed = {
  intent: `Critic review of specification ${candidateId}`,
  instructions,
  workflowDispatch: {
    statePath,
    schemaVersion: 1,
    projectRoot: root,
    feature,
    revision,
    requests: [{ name, taskId: 'CT1', agent: 'critic', effects: { kind: 'read', paths: [specRel] }, targetCandidateId: candidateId, targetRevision: revision }],
  },
  tasks: [{ name, agent: 'critic', task, solutionSpace: `independent Critic assessment of ${candidateId}; verify acceptance coverage, design feasibility and observability against the owner contract` }],
};
const payload = {
  context: JSON.stringify({ instructions, workflowDispatch: seed.workflowDispatch }),
  i: seed.intent,
  tasks: seed.tasks,
};
writeFileSync(path.join(root, '.omp/artifacts/ticket174/ct-seed.json'), `${JSON.stringify(seed, null, 2)}\n`);
writeFileSync(path.join(root, payloadRel), `${JSON.stringify(payload)}\n`);

// Bind the planned Critic descriptor to the existing candidate.
const registryPath = path.join(root, '.omp/plans/review-sequence.json');
const registry = JSON.parse(readFileSync(registryPath, 'utf8'));
const candidate = registry.candidates.find(c => c.id === candidateId);
if (!candidate) throw new Error(`candidate missing: ${candidateId}`);
if (candidate.dispatches.some(d => d.agent === 'critic')) throw new Error('critic dispatch already registered');
const requestEntry = seed.workflowDispatch.requests[0];
candidate.dispatches.push({
  ...requestEntry,
  reviewerId: 'critic',
  targetCandidateId: candidateId,
  targetRevision: revision,
  taskSha256: sha(task),
  instructionsSha256: sha(instructions),
  requestSha256: sha(canonicalJson(requestEntry)),
});
writeFileSync(registryPath, `${JSON.stringify(registry)}\n`);
console.log(JSON.stringify({ candidateId, dispatches: candidate.dispatches.map(d => `${d.agent}:${d.taskId}`), payloadRel }));
