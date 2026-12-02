import { writeFileSync, readFileSync } from 'node:fs';
import { createHash } from 'node:crypto';
import path from 'node:path';

const root = '/home/opencode/projects/default/mcp-bridge';
const feature = 'failure-path-structured-content';
const revision = 'r9';
const artifactDir = path.join(root, '.omp', 'artifacts', feature);
const statePath = path.join(root, '.omp', 'plans', 'execution-state.json');
const specRel = `.scratch/${feature}/spec-${revision}.md`;
const ticketRel = `.scratch/${feature}/issues/01-failure-path-structured-content.md`;
const specSha = createHash('sha256').update(readFileSync(path.join(root, specRel))).digest('hex');
const ticketSha = createHash('sha256').update(readFileSync(path.join(root, ticketRel))).digest('hex');
const packetDigest = 'null';
const candidateId = `${feature}-${revision}`;

const shared = `# Shared review packet — feature ${feature}, revision ${revision} (repair pass)

Repo: /home/opencode/projects/default/mcp-bridge (Go MCP bridge). Read-only: no edits, no mutating commands.
Candidate: \`${candidateId}\` (author planner), spec \`${specRel}\` sha256 ${specSha}, packet digest ${packetDigest}.
Ticket: \`${ticketRel}\` sha256 ${ticketSha} — owner acceptance A1–A3 verbatim.

## Authoritative intake
- GitHub issue #183: failure-path results lose structuredContent and surface as an unattributed caller-side error.
- Refinement r0 READY: \`.omp/artifacts/${feature}/refinement-r0.json\` (A1–A3 binding).
- Root-cause r0: \`.omp/artifacts/${feature}/root-cause-r0.md\`.
- Round-8 CodeReviewer observation (r8): verdict REQUEST CHANGES. The r9 spec claims the arithmetic and all CR8 findings amended; verify the budget derivation numerically.

## What changed r8 -> r9 (planner's claimed dispositions)
- CR8-01: explicit budget derivation (1536 - 512 reservation - 105 wrapper - 170 duplicate metadata - 100 reference keys = 649 variable escaped bytes); caps code 96, message 144, result 144, tool_name 128, server 32; proof and ladder share constants; docker fixture repairable.
- CR8-02: pinned maximal seeds and AC9 builder equality; 2048-char const size subtest.
- CR8-03: AC9 corrected for always-present upstream_code (empty in maximal maps).
- CR8-04: AC8(i) result x keyword rows.
- CR8-05: AD5 fallback result sentinel for flagless required result; AC4 subtest.
- CR8-06: const rule scoped to multi-valued/open-varying; tool_name/server const proven with real values.
- LOWs: cross-references, AC4(vi), store-bounds reconciliation.
- Envelope unchanged.

## W09E risk packet
- Lifecycle: under-ceiling pass-through, commit, duplicate, preview, terminal, TTL-retire, page/retrieval carve-out.
- Shared state: resultMu-guarded store; fresh repaired maps; entry.reference never written; descriptor-key consistency on targeted non-advertisement.
- Contract: R1 AC1/AC2/AC7; R2 AC3; R3 AC4; R4 AC5; R5 AC6/AC8; exact-ceiling vs 8193 boundary.
- Authority: A1–A3 verbatim; AD4/AD5/AD6 declarations; no blanket removal.
- Observability: existing backend_complete/mcp_complete warn + structured_content_substituted; no new vocabulary.
- Repair closure: root invariant across every branch, not only CR1 findings.

## Verification honesty
RED/GREEN specified, not run. Pinned suites (\`progressive_direct_execution_test.go:704-790\`, \`bounded_delivery_test.go:206,452,1590\`, \`tool_metadata_test.go:170-178\`, \`service_edge_test.go:759\`) must pass unmodified.
`;

const crTask = `# Target
INDEPENDENT Stage-1 CodeReviewer repair review (specification mode) of candidate \`${candidateId}\` revision ${revision} for issue #183. Read-only.

# Inputs
- \`${specRel}\` sha256 ${specSha} — candidate under review.
- \`${ticketRel}\` sha256 ${ticketSha} — owner acceptance A1–A3.
- Round-8 observation (r8): REQUEST CHANGES with the size-feasibility HIGH and CR8-02..CR8-06 (ledger \`.omp/artifacts/${feature}/ledger.md\`).
- \`.omp/artifacts/${feature}/refinement-r0.json\`, \`.omp/artifacts/${feature}/root-cause-r0.md\`.

# Focus (repair pass, W09D)
1. Verify the r9 budget derivation and every CR8 closure against the r9 text and the actual source anchors; a prose claim is not closure.
2. Report regressions and new HIGH/MEDIUM findings introduced by the r9 delta (new write paths: \`tool_metadata.go\`, \`tools.go\`, \`tool_metadata_test.go\`); do not re-enumerate resolved LOWs.
3. Attack the highest-risk amended decisions: validator-gated conformance and its failure fallback; targeted non-advertisement vs A2/A3 and descriptor-key churn; \`rejectPinnedCall\` contract threading; wrap-flag gating; AC4 key formula.
4. Trace R1–R5 → AC1–AC8 → T1–T3 for ownership, falsifiability and envelope feasibility.
5. Report unavailable evidence as a review limit.

# Output
Findings with class, severity, confidence, exact anchors and concrete fix. End with one verdict: APPROVE, REQUEST CHANGES, or COMMENT. Do not implement.`;

const ctTask = `# Target
INDEPENDENT Critic review (specification mode, repair pass) of candidate \`${candidateId}\` revision ${revision} for issue #183. Read-only. Load skill://observability-contract.

# Inputs
- \`${specRel}\` sha256 ${specSha} — exact candidate.
- \`${ticketRel}\` sha256 ${ticketSha} — owner acceptance A1–A3.
- Round-8 CodeReviewer observation (size-feasibility HIGH, CR8-02..CR8-06) and the r9 claimed dispositions; the ledger.
- \`.omp/artifacts/${feature}/refinement-r0.json\`, \`.omp/artifacts/${feature}/root-cause-r0.md\`.

# Focus
1. Verify the r9 candidate resolves the root invariant and the CR1 findings without weakening A1–A3 or r9 preservation.
2. Independently spot-check validator-gated conformance, targeted non-advertisement, rejectPinnedCall inclusion, wrap-flag semantics, bounded-frame ladder and AC5 fixture reasons.
3. Apply W09E with the same candidate-bound risk packet; CodeReviewer verdict is not closure evidence.
4. Report stable findings C1... with severity, anchor, consequence, confidence, minimal amendment; no quotas.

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

writeFileSync(path.join(artifactDir, `cr-seed-${revision}.json`), JSON.stringify(mkSeed('ReviewFailurePathStructuredContentR9', 'code-reviewer', 'CR1', crTask, 'independent repair-pass verification of r2 closures and regressions'), null, 2) + '\n');
writeFileSync(path.join(artifactDir, `ct-seed-${revision}.json`), JSON.stringify(mkSeed('CritiqueFailurePathStructuredContentR9', 'critic', 'CT1', ctTask, 'independent SpecDD gate on the r2 repair: root invariant, authority and falsifiability'), null, 2) + '\n');

writeFileSync(path.join(artifactDir, `candidate-request-${revision}.json`), JSON.stringify({
  candidateId,
  revision,
  authorIds: ['planner'],
  inputs: [
    { path: specRel, sha256: specSha },
    { path: ticketRel, sha256: ticketSha },
  ],
  reviewers: [
    { name: 'ReviewFailurePathStructuredContentR9', taskId: 'CR1', reviewerId: 'code-reviewer', payloadPath: `.omp/artifacts/${feature}/cr-payload-${revision}.json` },
    { name: 'CritiqueFailurePathStructuredContentR9', taskId: 'CT1', reviewerId: 'critic', payloadPath: `.omp/artifacts/${feature}/ct-payload-${revision}.json` },
  ],
}, null, 2) + '\n');
console.log(JSON.stringify({ specSha, ticketSha, candidateId }));
