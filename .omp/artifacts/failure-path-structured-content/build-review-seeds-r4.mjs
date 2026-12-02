import { writeFileSync, readFileSync } from 'node:fs';
import { createHash } from 'node:crypto';
import path from 'node:path';

const root = '/home/opencode/projects/default/mcp-bridge';
const feature = 'failure-path-structured-content';
const revision = 'r4';
const artifactDir = path.join(root, '.omp', 'artifacts', feature);
const statePath = path.join(root, '.omp', 'plans', 'execution-state.json');
const specRel = `.scratch/${feature}/spec-${revision}.md`;
const ticketRel = `.scratch/${feature}/issues/01-failure-path-structured-content.md`;
const specSha = createHash('sha256').update(readFileSync(path.join(root, specRel))).digest('hex');
const ticketSha = createHash('sha256').update(readFileSync(path.join(root, ticketRel))).digest('hex');
const packetDigest = '570a2e4f0de070273b99801cc6d29cc7fd4755489ccf6793989ca67324ad913f';
const candidateId = `${feature}-${revision}`;

const shared = `# Shared review packet — feature ${feature}, revision ${revision} (repair pass)

Repo: /home/opencode/projects/default/mcp-bridge (Go MCP bridge). Read-only: no edits, no mutating commands.
Candidate: \`${candidateId}\` (author planner), spec \`${specRel}\` sha256 ${specSha}, packet digest ${packetDigest}.
Ticket: \`${ticketRel}\` sha256 ${ticketSha} — owner acceptance A1–A3 verbatim.

## Authoritative intake
- GitHub issue #183: failure-path results lose structuredContent and surface as an unattributed caller-side error.
- Refinement r0 READY: \`.omp/artifacts/${feature}/refinement-r0.json\` (A1–A3 binding).
- Root-cause r0: \`.omp/artifacts/${feature}/root-cause-r0.md\`.
- Round-3 CodeReviewer observation (r3): verdict REQUEST CHANGES, findings CR3-01..CR3-09. The r4 spec claims every finding amended; verify the claims, not the prose.

## What changed r3 -> r4 (planner's claimed dispositions)
- Owner authorization recorded: targeted suppression is the A2 delivery (2026-11-30). No blocker.
- CR3-01: per-member guarantee classification replaces the sample proof; schemas constraining free-text members beyond type are unrepairable and suppressed.
- CR3-02: proof validates the full superset candidate incl. property_path/lookup_miss/miss_segment; AC7(iv) added.
- CR3-03: projection.go added to T3; sdkToolDescriptor gains server id; AC8(vii) added.
- CR3-04: AC7(iii) expects backend_unavailable (reason backend_busy).
- CR3-05: bounded fallback applies the full AD3 fill table incl. const; over-ceiling const oracle added.
- CR3-06: oracle pins MaxUpstreamCodeBytes=512 and production fit predicate; names capped by escaped length; escaped-name oracle.
- CR3-07: large-body fixture uses '<' (6x escaping).
- CR3-08: AC5 Fixture A asserts delivered r4 map plus omission_reason upstream.
- CR3-09: projection anchor corrected to applyRegistryDelta/:1042 and union reuse :498-499.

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
- Round-3 observation (r3): REQUEST CHANGES with CR3-01..CR3-09 (ledger \`.omp/artifacts/${feature}/ledger.md\`).
- \`.omp/artifacts/${feature}/refinement-r0.json\`, \`.omp/artifacts/${feature}/root-cause-r0.md\`.

# Focus (repair pass, W09D)
1. Verify each claimed closure CR3-01..CR3-09 against the r4 text and the actual source anchors; a prose claim is not closure.
2. Report regressions and new HIGH/MEDIUM findings introduced by the r4 delta (new write paths: \`tool_metadata.go\`, \`tools.go\`, \`tool_metadata_test.go\`); do not re-enumerate resolved LOWs.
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
- Round-3 CodeReviewer observation (CR3-01..CR3-09) and the r4 claimed dispositions; the ledger.
- \`.omp/artifacts/${feature}/refinement-r0.json\`, \`.omp/artifacts/${feature}/root-cause-r0.md\`.

# Focus
1. Verify the r4 candidate resolves the root invariant and the CR1 findings without weakening A1–A3 or r9 preservation.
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

writeFileSync(path.join(artifactDir, `cr-seed-${revision}.json`), JSON.stringify(mkSeed('ReviewFailurePathStructuredContentR4', 'code-reviewer', 'CR1', crTask, 'independent repair-pass verification of r2 closures and regressions'), null, 2) + '\n');
writeFileSync(path.join(artifactDir, `ct-seed-${revision}.json`), JSON.stringify(mkSeed('CritiqueFailurePathStructuredContentR4', 'critic', 'CT1', ctTask, 'independent SpecDD gate on the r2 repair: root invariant, authority and falsifiability'), null, 2) + '\n');

writeFileSync(path.join(artifactDir, `candidate-request-${revision}.json`), JSON.stringify({
  candidateId,
  revision,
  authorIds: ['planner'],
  inputs: [
    { path: specRel, sha256: specSha },
    { path: ticketRel, sha256: ticketSha },
  ],
  reviewers: [
    { name: 'ReviewFailurePathStructuredContentR4', taskId: 'CR1', reviewerId: 'code-reviewer', payloadPath: `.omp/artifacts/${feature}/cr-payload-${revision}.json` },
    { name: 'CritiqueFailurePathStructuredContentR4', taskId: 'CT1', reviewerId: 'critic', payloadPath: `.omp/artifacts/${feature}/ct-payload-${revision}.json` },
  ],
}, null, 2) + '\n');
console.log(JSON.stringify({ specSha, ticketSha, candidateId }));
