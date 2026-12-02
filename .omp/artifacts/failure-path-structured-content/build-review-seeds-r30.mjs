import { writeFileSync, readFileSync } from 'node:fs';
import { createHash } from 'node:crypto';
import path from 'node:path';

const root = '/home/opencode/projects/default/mcp-bridge';
const feature = 'failure-path-structured-content';
const revision = 'r30';
const artifactDir = path.join(root, '.omp', 'artifacts', feature);
const statePath = path.join(root, '.omp', 'plans', 'execution-state.json');
const specRel = `.scratch/${feature}/spec-${revision}.md`;
const ticketRel = `.scratch/${feature}/issues/01-failure-path-structured-content.md`;
const specSha = createHash('sha256').update(readFileSync(path.join(root, specRel))).digest('hex');
const ticketSha = createHash('sha256').update(readFileSync(path.join(root, ticketRel))).digest('hex');
const packetDigest = 'b682e5131bec932f84f800c2848268a05457973a7afcebbf24d4b408a150f308';
const candidateId = `${feature}-${revision}`;

const shared = `# Shared review packet — feature ${feature}, revision ${revision} (scope-cut repair (r30: CR29 consistency fixes))

Repo: /home/opencode/projects/default/mcp-bridge (Go MCP bridge). Read-only: no edits, no mutating commands.
Candidate: \`${candidateId}\` (author planner), spec \`${specRel}\` sha256 ${specSha}, packet digest ${packetDigest}.
Ticket: \`${ticketRel}\` sha256 ${ticketSha} — owner acceptance A1–A3 verbatim.

## Authoritative intake
- GitHub issue #183: failure-path results lose structuredContent and surface as an unattributed caller-side error.
- Refinement r0 READY: \`.omp/artifacts/${feature}/refinement-r0.json\` (A1–A3 binding).
- Root-cause r0: \`.omp/artifacts/${feature}/root-cause-r0.md\`.
- Owner decision 2026-12-01: **SCOPE-CUT** — keep the core advertised-schema failure path (the #183 pinned/proxied case); prune the tuple/hot-reload machinery to two declared residuals; ONE engineer task.

## What r24 is
- Pruned (must NOT re-enter): registeredTool tuple and threading; registryDelta.add type changes/consumer rework; handoff ACs (const old/new, testBeforeRegistryAdd pauses); stale-handler special-casing at tools.go:316-337; AC7(vii); fallback AC rows; caller-enumeration claims.
- Kept: advertised schema ⇒ bridge-detected failure returns validator-gated structuredContent satisfying the served schema; served tool_name; server from binding when present; upstream body preserved (144-escaped message prefix + full body in content[]); unrepairable ⇒ no advertisement (AD3 publication verdict); direct/bounded machinery unchanged.
- Residuals (no AC, no test): publication-handoff stale-handler window; no-binding rejections keep the r4 envelope (tool_name, no server).
- Acceptance is now AC1–AC4, all owned by T1; envelope shrunk to one engineer task.

## W09E risk packet
- Lifecycle: under-ceiling pass-through, commit, duplicate, preview, terminal, TTL-retire, page/retrieval carve-out.
- Shared state: resultMu-guarded store; fresh repaired maps; entry.reference never written; descriptor-key consistency on targeted non-advertisement.
- Contract: R1→AC1/AC2; R2→AC3; R3→AC4; R4 pinned by AC2(c); failure frames only.
- Authority: A1–A3 verbatim; A1 message-prefix amendment; the two declared residuals.
- Observability: existing backend_complete/mcp_complete warn + substitution event; no new vocabulary.
- Prune fidelity is a first-class review target: nothing from the prune list may reappear.

## Verification honesty
RED/GREEN specified, not run. Pinned suites (\`progressive_direct_execution_test.go:704-790\`, \`bounded_delivery_test.go:206,452,1590\`, \`tool_metadata_test.go:170-178\`, \`service_edge_test.go:759\`) must pass unmodified.
`;

const crTask = `# Target
INDEPENDENT Stage-1 CodeReviewer review (specification mode) of candidate \`${candidateId}\` revision ${revision} for issue #183. Read-only.

# Inputs
- \`${specRel}\` sha256 ${specSha} — candidate under review.
- \`${ticketRel}\` sha256 ${ticketSha} — owner acceptance A1–A3.
- The owner scope-cut, the live #183 capture, the r29 review (seq 173), and the +3 budget extension (r30 = unit 2 of 3): \`.omp/artifacts/${feature}/ledger.md\`.
- \`.omp/artifacts/${feature}/refinement-r0.json\`, \`.omp/artifacts/${feature}/root-cause-r0.md\`.

# Focus
1. Verify against live bytes: the scoped ladder (AD3/AD4), the served-name rule, the advertisement gate (AD5), and the exact file/line claims. A prose claim is not closure.
2. Prune fidelity: confirm no tuple/registeredTool, registryDelta type change, handoff AC, stale-handler special-casing, fallback row, or caller-enumeration claim re-entered.
3. Falsifiability: AC1/AC2 must name constructible upstream-error and pre-dispatch-rejection states; AC3 must exercise the publication verdict; AC4's preservation set must be byte-unmodified and passing.
4. Envelope: one task T1; every write path listed; no out-of-envelope signature changes (\`pinnedToolHandler\`/\`callPinnedTool\` untouched).
5. Trace R1–R4 → AC1–AC4 → T1 for ownership and feasibility.
6. Report unavailable evidence as a review limit.

# Output
Findings with class, severity, confidence, exact anchors and concrete fix. End with one verdict: APPROVE, REQUEST CHANGES, or COMMENT. Do not implement.`;

const ctTask = `# Target
INDEPENDENT Critic review (specification mode) of candidate \`${candidateId}\` revision ${revision} for issue #183. Read-only. Load skill://observability-contract.

# Inputs
- \`${specRel}\` sha256 ${specSha} — exact candidate.
- \`${ticketRel}\` sha256 ${ticketSha} — owner acceptance A1–A3.
- The r29 CodeReviewer observation (seq 173) and the r30 dispositions; note the planner contradicts the reviewer anchors projection.go:37/43/61 (live: 38/44/64); the ledger.
- \`.omp/artifacts/${feature}/refinement-r0.json\`, \`.omp/artifacts/${feature}/root-cause-r0.md\`.

# Focus
1. Verify the scoped candidate resolves #183's root invariant without weakening A1–A3 or the r9 preservation set.
2. Independence: spot-check the publication-time AD3 candidates, the served-name rule, the AD5 gate, the failure ladder, and AC1/AC3 fixtures against live bytes.
3. Prune fidelity: no pruned mechanism may reappear; the two residuals must be stated as residuals, never claimed as repaired.
4. Apply W09E with the same candidate-bound risk packet; CodeReviewer verdict is not closure evidence.
5. Report stable findings C1... with severity, anchor, consequence, confidence, minimal amendment; no quotas.

# Output
Exactly one \`### Verdict\` heading followed by a line containing only PASS, REVISE, or BLOCKED. Include \`Spec ID: ${candidateId}\`, \`Revision: ${revision}\`, \`Findings by ID: ...\`. <=3072 UTF-8 bytes. Do not implement.`;

const mkSeed = (name, agent, taskId, task, solutionSpace) => ({
  intent: `${agent} review of ${candidateId}`,
  instructions: shared,
  workflowDispatch: {
    schemaVersion: 1,
    statePath,
    projectRoot: root,
    feature,
    revision,
    requests: [{ name, taskId, agent, effects: { kind: 'read', paths: [specRel] }, targetCandidateId: candidateId, targetRevision: revision }],
  },
  tasks: [{ name, agent, task, solutionSpace }],
});

writeFileSync(path.join(artifactDir, `cr-seed-${revision}.json`), JSON.stringify(mkSeed('ReviewFailurePathStructuredContentR30', 'code-reviewer', 'CR1', crTask, 'independent scoped-plan verification: prune fidelity, live anchors, falsifiability'), null, 2) + '\n');
writeFileSync(path.join(artifactDir, `ct-seed-${revision}.json`), JSON.stringify(mkSeed('CritiqueFailurePathStructuredContentR30', 'critic', 'CT1', ctTask, 'independent SpecDD gate on the scoped plan: root invariant, prune fidelity, authority'), null, 2) + '\n');

writeFileSync(path.join(artifactDir, `candidate-request-${revision}.json`), JSON.stringify({
  candidateId,
  revision,
  authorIds: ['planner'],
  inputs: [
    { path: specRel, sha256: specSha },
    { path: ticketRel, sha256: ticketSha },
  ],
  reviewers: [
    { name: 'ReviewFailurePathStructuredContentR30', taskId: 'CR1', reviewerId: 'code-reviewer', payloadPath: `.omp/artifacts/${feature}/cr-payload-${revision}.json` },
    { name: 'CritiqueFailurePathStructuredContentR30', taskId: 'CT1', reviewerId: 'critic', payloadPath: `.omp/artifacts/${feature}/ct-payload-${revision}.json` },
  ],
}, null, 2) + '\n');
console.log(JSON.stringify({ specSha, ticketSha, candidateId }));
