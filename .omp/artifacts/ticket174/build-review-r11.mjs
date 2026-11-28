// Build BOTH reviewer dispatches (CodeReviewer CR1 + Critic CT1) for candidate
// bounded-result-schema-compat-r11 as one registered candidate, so the Critic
// stage is admissible on the exact dispatch set its first stage was observed under.
import { readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { createHash } from 'node:crypto';

const root = '/home/opencode/projects/default/mcp-bridge';
const feature = 'bounded-result-schema-compat';
const revision = 'r13';
const candidateId = `${feature}-${revision}`;
const specRel = '.scratch/bounded-result-schema-compat/spec-r13.md';
const ticketRel = '.scratch/bounded-result-schema-compat/issues/01-bounded-structured-content-schema-compat.md';
const ownerRel = '.omp/artifacts/ticket174/owner-cause-comment.md';
const shaFile = rel => createHash('sha256').update(readFileSync(path.join(root, rel))).digest('hex');
const specSha = shaFile(specRel);
const statePath = path.join(root, '.omp', 'plans', 'execution-state.json');
const crName = 'ReviewBoundedResultSchemaCompatRound12';
const ctName = 'CritiqueBoundedResultSchemaCompatR13';
const crPayloadRel = '.omp/artifacts/ticket174/cr-payload-r13.json';
const ctPayloadRel = '.omp/artifacts/ticket174/ct-payload-r13.json';

const shared = [
  `# Shared review packet - feature ${feature}, revision ${revision}`,
  '',
  `Repo: ${root} (Go MCP bridge). Read-only: no edits, no mutating commands.`,
  `Candidate: \`${candidateId}\`, revision ${revision}, author planner.`,
  `Spec: \`${specRel}\` sha256 ${specSha}. Ticket: \`${ticketRel}\`.`,
  '',
  '## Authoritative intake',
  `- Owner cause determination (GOVERNS): \`${ownerRel}\`.`,
  '- Owner contract: bounded-path `structuredContent` upstream-verbatim-or-absent; paging envelope under `_meta["mcp-bridge/paging"]`; AC2 = bridge substitution log; AC1 (caller fallback/warning) is OUT of this repository; AC3 (bridge hard-fail boundary) belongs to the bridge; paging, handle retrieval and DIRECT-path fidelity preserved; SEP-2106 structured output preserved where the upstream object is available.',
  '- Prior review history for this lineage: `.omp/artifacts/ticket174/review-code-r2.md` .. `review-code-r10.md` (all findings through CR9-* are closed).',
  '',
  '## Advisory mechanical findings',
  '- `stale-citation` is a REAL non-repo anchor (go-sdk module source) and is labeled as such.',
  '- `shared-oracle` and `ticket-mirror-drift` are FALSE POSITIVES (distinct test names per AC; the ticket carries AC1-AC8).',
].join('\n');

const crTask = [
  '# Target',
  `Perform an INDEPENDENT specification-mode review of candidate \`${candidateId}\` (revision ${revision}). Read-only.`,
  '',
  '## Inputs',
  `- \`${specRel}\` (sha256 ${specSha}) - candidate under review.`,
  `- \`${ticketRel}\`, \`${ownerRel}\`, \`.omp/artifacts/ticket174/evidence.md\`,`,
  '- `.omp/artifacts/ticket174/review-code-r10.md` - the immediately preceding round (APPROVE on r10) and its residual advisories.',
  '',
  '## Focus',
  'Apply W09E. Stage 1 spec compliance before Stage 2 quality. Trace R1-R6 -> AC1-AC8 -> T1-T4; check observability under the observability contract; confirm the owner contract is preserved verbatim and no acceptance weakened; verify the design against live source anchors (bounded delivery sizing/fit sites including the duplicate path, `_meta` relocation, observe vocabulary extension, DIRECT pass-through).',
  'This revision (r11) is a coordinator-side administrative re-cut of r10 for dispatch-registry reasons: the specification content is intended to be identical to r10 apart from the revision label. Verify that claim and report any content difference as a finding.',
  '',
  '## Output',
  'Report subject mode (specification) and pass (initial); give a clear verdict (APPROVE / REQUEST CHANGES / COMMENT) as a `### Recommendation` heading followed by exactly one of those words; every finding needs a stable id, class, severity, confidence, a file:line anchor and a concrete fix; `handoff` <=3072 UTF-8 bytes.',
].join('\n');

const ctTask = [
  '# Target',
  `Perform the independent Critic review of candidate \`${candidateId}\` (revision ${revision}). Read-only.`,
  '',
  '## Inputs',
  `- \`${specRel}\` (sha256 ${specSha}) - candidate under review.`,
  `- \`${ticketRel}\`, \`${ownerRel}\`, \`.omp/artifacts/ticket174/evidence.md\``,
  '- `.omp/artifacts/ticket174/` review history (`review-code-r*.md`).',
  '',
  '## Focus',
  '1. R1-R6 -> AC1-AC8 -> T1-T4 coverage, falsifiability and task boundedness; flag any requirement without acceptance coverage and any AC without a distinct oracle. 2. Design feasibility against live source (bounded delivery path, `_meta` relocation, all sizing/fit sites including the duplicate path, observe vocabulary extension, DIRECT pass-through). 3. No acceptance weakened relative to the owner contract; no non-goal quietly violated. 4. Observability plan meets the observability contract and the AC set verifies it. 5. Highest-risk assumptions the engineer could get wrong; any UNKNOWN that must close before implementation.',
  '',
  '## Output',
  'Give your verdict as a `### Verdict` heading followed by exactly one of PASS, REVISE or BLOCKED, with evidence-backed findings (stable ids, class, severity, confidence, file:line anchors) and a <=3072 UTF-8 `handoff`.',
].join('\n');

const mkSeed = (name, taskId, agent, task, intent) => {
  const request = { name, taskId, agent, effects: { kind: 'read', paths: [specRel] }, targetCandidateId: candidateId, targetRevision: revision };
  return {
    request,
    seed: { intent, instructions: shared, workflowDispatch: { statePath, schemaVersion: 1, projectRoot: root, feature, revision, requests: [request] }, tasks: [{ name, agent, task, solutionSpace: `${agent} review of ${candidateId}` }] },
  };
};
const cr = mkSeed(crName, 'CR1', 'code-reviewer', crTask, `Review specification ${candidateId}`);
const ct = mkSeed(ctName, 'CT1', 'critic', ctTask, `Critic review of specification ${candidateId}`);
const payloadFor = seed => ({ context: JSON.stringify({ instructions: seed.instructions, workflowDispatch: seed.workflowDispatch }), i: seed.intent, tasks: seed.tasks });

writeFileSync(path.join(root, '.omp/artifacts/ticket174/cr-seed.json'), `${JSON.stringify(cr.seed, null, 2)}\n`);
writeFileSync(path.join(root, crPayloadRel), `${JSON.stringify(payloadFor(cr.seed))}\n`);
writeFileSync(path.join(root, '.omp/artifacts/ticket174/ct-seed.json'), `${JSON.stringify(ct.seed, null, 2)}\n`);
writeFileSync(path.join(root, ctPayloadRel), `${JSON.stringify(payloadFor(ct.seed))}\n`);

const candidateRequest = {
  candidateId,
  revision,
  authorIds: ['planner'],
  inputs: [
    { path: specRel, sha256: specSha },
    { path: ticketRel, sha256: shaFile(ticketRel) },
    { path: ownerRel, sha256: shaFile(ownerRel) },
  ],
  reviewers: [
    { name: crName, taskId: 'CR1', reviewerId: 'code-reviewer', payloadPath: crPayloadRel },
    { name: ctName, taskId: 'CT1', reviewerId: 'critic', payloadPath: ctPayloadRel },
  ],
};
writeFileSync(path.join(root, '.omp/artifacts/ticket174/candidate-request.json'), `${JSON.stringify(candidateRequest, null, 2)}\n`);
writeFileSync(path.join(root, '.omp/artifacts/ticket174/candidate-request-ct.json'), `${JSON.stringify({ ...candidateRequest, payloadPath: ctPayloadRel, reviewers: [candidateRequest.reviewers[1]] }, null, 2)}\n`);
console.log(JSON.stringify({ candidateId, specSha, reviewers: candidateRequest.reviewers.map(r => `${r.reviewerId}:${r.taskId}`) }));
