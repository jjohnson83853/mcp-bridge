import { writeFileSync, readFileSync } from 'node:fs';
import { createHash } from 'node:crypto';
import path from 'node:path';

const root = '/home/opencode/projects/default/mcp-bridge';
const feature = 'failure-path-structured-content';
const revision = 'r42';
const artifactDir = path.join(root, '.omp', 'artifacts', feature);
const statePath = path.join(root, '.omp', 'plans', 'execution-state.json');
const specRel = `.scratch/${feature}/spec-${revision}.md`;
const ticketRel = `.scratch/${feature}/issues/01-failure-path-structured-content.md`;
const specSha = createHash('sha256').update(readFileSync(path.join(root, specRel))).digest('hex');
const ticketSha = createHash('sha256').update(readFileSync(path.join(root, ticketRel))).digest('hex');
const packetDigest = '2eef5aafce40313e2d862b5f22d6552210f599e948a0bc4a341b4d4fbdc129d5';
const candidateId = `${feature}-${revision}`;

const shared = `# Shared review packet — feature ${feature}, revision ${revision}

Repo: /home/opencode/projects/default/mcp-bridge (Go MCP bridge). Read-only: no edits, no mutating commands.
Candidate: \`${candidateId}\` (author planner), spec \`${specRel}\` sha256 ${specSha}, packet digest ${packetDigest}.
Ticket: \`${ticketRel}\` sha256 ${ticketSha} — owner acceptance A1–A3 verbatim.

## Authoritative intake
- GitHub issue #183: failure-path results lose structuredContent and surface as an unattributed caller-side error.
- Refinement r0 READY: \`.omp/artifacts/${feature}/refinement-r0.json\` (A1–A3 binding).
- Root-cause r0: \`.omp/artifacts/${feature}/root-cause-r0.md\`.
- Ledger rounds r38 (seq 181), r39 (seq 182), r40 (seq 183) are recorded in \`.omp/artifacts/${feature}/ledger.md\`.
- r41 closes the twelve CR40 findings (2 HIGH, 6 MEDIUM, 4 LOW) with no scope increase: same two behaviors, AC1–AC3, same write set.

## r41 delta
- Merge-failure fallback split: real bridge object + labeled block when the merged object fails validation; maxObject only when the real object fails.
- Duplicate frames keyed on the stored frame's delivery ceiling so a repeated under-ceiling failure reproduces the original object.
- Alias invariant restated as no delivery-site mutation of nested containers.
- Build/validate-before-ceiling flow stated; over-ceiling validation claim removed; AC1(g) preview ceiling set below the maxObject frame.
- Describe suppression resolved from the stored publication verdict keyed by {serverID, rawName}; no residual.
- AC2(vi) labelled RED; provenance quotes the recorded "narrow" message; anchors corrected.
- Deferred non-goals remain R4.

## Verification honesty
RED/GREEN specified, not run. Pinned suites (\`progressive_direct_execution_test.go:704-790\`, \`bounded_delivery_test.go:206,452,1590\`, \`tool_metadata_test.go:170-178\`, \`service_edge_test.go:759\`) must pass unmodified.
`;

const crTask = `# Target
INDEPENDENT Stage-1 CodeReviewer review (specification mode) of candidate \`${candidateId}\` revision ${revision} for issue #183. Read-only.

# Inputs
- \`${specRel}\` sha256 ${specSha} — candidate under review.
- \`${ticketRel}\` sha256 ${ticketSha} — owner acceptance A1–A3.
- \`.omp/artifacts/${feature}/reviews/r40-code-reviewer.md\` — the twelve findings r41 claims to close.
- \`.omp/artifacts/${feature}/ledger.md\` — rounds r38–r40 and owner directives.

# Focus
1. Verify each CR40 finding is closed by the spec bytes, not merely named; cite the deciding line.
2. Independence: spot-check the AD3 split, duplicate-ceiling keying, build-before-ceiling flow, describe verdict lookup, and AC1/AC2 fixtures against live source bytes.
3. Report regressions and new HIGH/MEDIUM findings introduced by the r41 delta.

# Output
Exactly one \`### Verdict\` heading followed by a line containing only PASS, REVISE, or BLOCKED. Include \`Spec ID: ${candidateId}\`, \`Revision: ${revision}\`, \`Findings by ID: ...\`. <=3072 UTF-8 bytes. Do not implement.`;

const ctTask = `# Target
Independent SpecDD Critic gate on candidate \`${candidateId}\` revision ${revision}: contract conformance, acceptance falsifiability, risk matrix, compatibility. Read-only.

# Inputs
- \`${specRel}\` sha256 ${specSha}.
- \`${ticketRel}\` sha256 ${ticketSha} — owner acceptance A1–A3.
- Ledger rounds r38–r40 and owner directives.

# Focus
1. Falsifiability of AC1–AC3: each must fail before the change and pass after, on named fixtures.
2. Authority: the narrowed scope, R4 deferrals, provenance; no claim the record lacks.
3. Compatibility and preservation: r4/r9 bytes, pinned suites.

# Output
One \`### Verdict\` heading, then PASS, REVISE, or BLOCKED with cited defects. <=3072 UTF-8 bytes.`;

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

writeFileSync(path.join(artifactDir, `cr-seed-${revision}.json`), JSON.stringify(mkSeed('ReviewFailurePathStructuredContentR42', 'code-reviewer', 'CR1', crTask, 'independent scoped-plan verification: CR40 closure, live anchors, falsifiability'), null, 2) + '\n');
writeFileSync(path.join(artifactDir, `ct-seed-${revision}.json`), JSON.stringify(mkSeed('CritiqueFailurePathStructuredContentR42', 'critic', 'CT1', ctTask, 'independent SpecDD gate on the scoped plan: root invariant, falsifiability, authority'), null, 2) + '\n');
writeFileSync(path.join(artifactDir, `candidate-request-${revision}.json`), JSON.stringify({
  candidateId,
  revision,
  authorIds: ['planner'],
  inputs: [
    { path: specRel, sha256: specSha },
    { path: ticketRel, sha256: ticketSha },
  ],
  reviewers: [
    { name: 'ReviewFailurePathStructuredContentR42', taskId: 'CR1', reviewerId: 'code-reviewer', payloadPath: `.omp/artifacts/${feature}/cr-payload-${revision}.json` },
    { name: 'CritiqueFailurePathStructuredContentR42', taskId: 'CT1', reviewerId: 'critic', payloadPath: `.omp/artifacts/${feature}/ct-payload-${revision}.json` },
  ],
}, null, 2) + '\n');
console.log(JSON.stringify({ specSha, ticketSha, candidateId }));
