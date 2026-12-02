import { writeFileSync, readFileSync } from 'node:fs';
import { createHash } from 'node:crypto';
import path from 'node:path';

const root = '/home/opencode/projects/default/mcp-bridge';
const feature = 'failure-path-structured-content';
const revision = 'r18';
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
- Round-17 CodeReviewer observation (r17): verdict REQUEST CHANGES with 1 HIGH, 4 MEDIUM, 1 LOW, plus the owner A1 amendment. The r18 spec claims every finding amended; verify closures and regressions. Do not reopen the owner-recorded A1 interpretation.

## What changed r17 -> r18 (planner's claimed dispositions)
- CR17-01: nil-binding rejection uses registration.descriptor.OutputSchema; :305 decided via coordinator.union descriptor; registration==nil is the true residual.
- CR17-02: AD5 decode-resume claim withdrawn; hard cut yields no text; AC9(d) aligned; byte scanners forbidden.
- CR17-03: inert annotations admitted at property level; AC8 row + control.
- CR17-04: owner A1 amendment cited in R1/AC1/AC4; full body in content; 144-escaped message prefix; cap unchanged.
- CR17-05: AC5 pinned to terminal frames that emit substitutions; AC4(x) scoped to terminal.
- CR17-06: rendered-name width oracle added.
- Open: fit candidate excludes property_path; contract schema retention/lifetime out of scope.
- Envelope unchanged.

Note: the A1 amendment is owner-recorded (2026-12-01); a review must not reopen A1's body-preservation interpretation. This is the final authorized review of the cycle.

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
- Round-17 observation (r17): REQUEST CHANGES with the HIGH/MEDIUM/LOW set plus A1 (ledger \`.omp/artifacts/${feature}/ledger.md\`).
- \`.omp/artifacts/${feature}/refinement-r0.json\`, \`.omp/artifacts/${feature}/root-cause-r0.md\`.

# Focus (repair pass, W09D)
1. Verify every r18 closure and the A1 amendment citation and the actual source anchors; a prose claim is not closure.
2. Report regressions and new HIGH/MEDIUM findings introduced by the r18 delta (new write paths: \`tool_metadata.go\`, \`tools.go\`, \`tool_metadata_test.go\`); do not re-enumerate resolved LOWs.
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
- Round-17 CodeReviewer observation (1 HIGH, 4 MEDIUM, 1 LOW) and the r18 claimed dispositions; the ledger.
- \`.omp/artifacts/${feature}/refinement-r0.json\`, \`.omp/artifacts/${feature}/root-cause-r0.md\`.

# Focus
1. Verify the r18 candidate resolves the root invariant and the CR1 findings without weakening A1–A3 or r9 preservation.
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

writeFileSync(path.join(artifactDir, `cr-seed-${revision}.json`), JSON.stringify(mkSeed('ReviewFailurePathStructuredContentR18', 'code-reviewer', 'CR1', crTask, 'independent repair-pass verification of r2 closures and regressions'), null, 2) + '\n');
writeFileSync(path.join(artifactDir, `ct-seed-${revision}.json`), JSON.stringify(mkSeed('CritiqueFailurePathStructuredContentR18', 'critic', 'CT1', ctTask, 'independent SpecDD gate on the r2 repair: root invariant, authority and falsifiability'), null, 2) + '\n');

writeFileSync(path.join(artifactDir, `candidate-request-${revision}.json`), JSON.stringify({
  candidateId,
  revision,
  authorIds: ['planner'],
  inputs: [
    { path: specRel, sha256: specSha },
    { path: ticketRel, sha256: ticketSha },
  ],
  reviewers: [
    { name: 'ReviewFailurePathStructuredContentR18', taskId: 'CR1', reviewerId: 'code-reviewer', payloadPath: `.omp/artifacts/${feature}/cr-payload-${revision}.json` },
    { name: 'CritiqueFailurePathStructuredContentR18', taskId: 'CT1', reviewerId: 'critic', payloadPath: `.omp/artifacts/${feature}/ct-payload-${revision}.json` },
  ],
}, null, 2) + '\n');
console.log(JSON.stringify({ specSha, ticketSha, candidateId }));
