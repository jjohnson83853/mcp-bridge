import { writeFileSync, readFileSync } from 'node:fs';
import { createHash } from 'node:crypto';
import path from 'node:path';

const root = '/home/opencode/projects/default/mcp-bridge';
const feature = 'failure-path-structured-content';
const revision = 'r1';
const artifactDir = path.join(root, '.omp', 'artifacts', feature);
const statePath = path.join(root, '.omp', 'plans', 'execution-state.json');
const specRel = `.scratch/${feature}/spec-${revision}.md`;
const ticketRel = `.scratch/${feature}/issues/01-failure-path-structured-content.md`;
const specSha = createHash('sha256').update(readFileSync(path.join(root, specRel))).digest('hex');
const ticketSha = createHash('sha256').update(readFileSync(path.join(root, ticketRel))).digest('hex');
const packetDigest = '8a4b65d43ec8b7e18f8cf5461d0b77979b8648068d36acf51572efe486c5e041';
const candidateId = `${feature}-${revision}-lintfixed`;

const shared = `# Shared review packet — feature ${feature}, revision ${revision}

Repo: /home/opencode/projects/default/mcp-bridge (Go MCP bridge). Read-only: no edits, no mutating commands.
Candidate: \`${candidateId}\` (author planner), spec \`${specRel}\` sha256 ${specSha}, packet digest ${packetDigest}.
Ticket: \`${ticketRel}\` sha256 ${ticketSha} — owner acceptance A1–A3 verbatim.

## Authoritative intake
- GitHub issue #183: failure-path results lose structuredContent and surface as an unattributed caller-side error.
- Refinement r0 READY: \`.omp/artifacts/${feature}/refinement-r0.json\` (A1–A3 binding; do not blanket-remove outputSchema; r4 pass-through vs bridge-built distinction).
- Root-cause r0: \`.omp/artifacts/${feature}/root-cause-r0.md\` — the quoted literal is the Python SDK SERVER normalization error (\`isError:true\`, no structuredContent), most likely arriving from the upstream; live env-5 shape unproven.

## The spec's key decisions to attack
- AD1: guarantee scoped to the DIRECT invocation surface only (multiplexed \`call_tool\` advertises no schema).
- AD2: new failure code \`upstream_tool_error\` + \`execution_state:"executed"\`.
- AD3: repairable-schema support set; number/integer/enum/const/oneOf/anyOf/allOf/not/$ref/absent-type ⇒ unrepairable, r4/r9 preserved; fill sentinel for non-result strings.
- AD4: absent-S SUCCESS normalization to {\"result\": <upstream text>} supersedes r9 R3 for that class only; bounded success frames untouched.
- AD5: bounded failure-frame fallback ladder (repaired reference → bounded attribution object → nil + existing substitution event), message cap 1024 bytes.
- AD6: A2 operationalized as static bridge-native advertisement guarantee + R1–R3; unrepairable schemas are a documented residual.

## W09E risk evidence supplied by the planner
- Lifecycle: commit→duplicate→preview→terminal→TTL-retire all route through the same three renderers.
- Shared state: single resultMu-guarded store; repaired maps built fresh, entry.reference never written.
- Contract: R1 AC1/AC2/AC7; R2 AC3; R3 AC4; R4 AC5; R5 AC6; exact-ceiling vs 8193-byte boundary called out.
- Authority: A1–A3 verbatim; AD4/AD5 supersessions declared; AD1 is a scope decision.
- Observability: existing backend_complete/mcp_complete warn + structured_content_substituted; no new vocabulary.
- Repair closure: root invariant "a schema-advertised failure delivery is never text-only-without-attribution" across all branches.

## Verification honesty
RED/GREEN commands are specified, not run. The r4 pin \`progressive_direct_execution_test.go:704-790\` and r9 suites must pass unmodified in the full suite.
`;

const crTask = `# Target
INDEPENDENT Stage-1 CodeReviewer (specification mode, initial pass) of candidate \`${candidateId}\` revision ${revision} for issue #183. Read-only.

# Inputs
- \`${specRel}\` sha256 ${specSha} — candidate under review.
- \`${ticketRel}\` sha256 ${ticketSha} — owner acceptance A1–A3.
- \`.omp/artifacts/${feature}/refinement-r0.json\`, \`.omp/artifacts/${feature}/root-cause-r0.md\`.
- Source anchors cited by the spec under \`internal/service/\`, \`internal/core/\`, \`internal/config/\`.

# Focus (spec mode)
1. W09E: independently test lifecycle, shared-state, contract, authority, observability and repair-closure evidence.
2. Trace R1–R5 → AC1–AC7 → T1–T3. Flag missing/contradictory acceptance, infeasible anchors, an AC with no distinct oracle, or an envelope path that cannot satisfy the task.
3. Attack the highest-risk decisions: AD1 scope vs A1's repro wording; AD4 supersession of r9 R3 on absent-S successes; AD5 bounded fallback reachability and ceiling containment; AD2's new code value; AD3's repairable set and sentinel.
4. Check preservation claims against the actual r4/r9 code anchors and pinned tests (\`progressive_direct_execution_test.go:704-790\`, \`bounded_delivery_test.go:206,452,1590\`).
5. Check security/data integrity: no upstream mutation, no payload text in logs, bounded messages, path/URL handling.
6. Report unavailable evidence as a review limit, not a pass.

# Output
Findings with class, CRITICAL/HIGH/MEDIUM/LOW severity, confidence, exact file:line/spec anchor and concrete fix. End with one verdict: APPROVE, REQUEST CHANGES, or COMMENT. Do not implement.`;

const ctTask = `# Target
INDEPENDENT Critic review (specification mode) of candidate \`${candidateId}\` revision ${revision} for issue #183. Read-only. Load skill://observability-contract.

# Inputs
- \`${specRel}\` sha256 ${specSha} — exact candidate.
- \`${ticketRel}\` sha256 ${ticketSha} — owner acceptance A1–A3.
- \`.omp/artifacts/${feature}/refinement-r0.json\`, \`.omp/artifacts/${feature}/root-cause-r0.md\`.
- The CodeReviewer observation recorded for this exact candidate (see review-sequence/observation registry), and the planner's W09E evidence above.

# Focus
1. R→AC→T traceability, user scope/non-goals, deterministic RED/GREEN, negative/integration cases, dependencies/feasibility, resolved technical choices, security/data-integrity/compatibility, observability, rollback.
2. Independently spot-check highest-risk assumptions: AD1 direct-surface scope vs A1; AD4 absent-S success supersession; AD5 bounded fallback; AD2 vocabulary; AD3 unrepairable residual.
3. Distinguish new class instances from reopenings; no scenario quotas.
4. Apply W09E with the same candidate-bound risk packet; the CodeReviewer verdict is not closure evidence.

# Output
Stable findings C1... with severity, spec anchor/source, failure consequence, confidence, minimal amendment. Exactly one \`### Verdict\` heading followed by a line containing only PASS, REVISE, or BLOCKED. Include \`Spec ID: ${candidateId}\`, \`Revision: ${revision}\`, \`Findings by ID: ...\`. <=3072 UTF-8 bytes. Do not implement.`;

const mkSeed = (name, agent, task, solutionSpace) => ({
  intent: `${agent} review of ${candidateId}`,
  instructions: shared,
  workflowDispatch: {
    schemaVersion: 1,
    statePath,
    projectRoot: root,
    feature,
    revision,
    requests: [{ name, taskId: name.startsWith('Review') ? 'CR1' : 'CT1', agent, effects: { kind: 'read', paths: [specRel] }, targetCandidateId: candidateId, targetRevision: revision }],
  },
  tasks: [{ name, agent, task, solutionSpace }],
});

writeFileSync(path.join(artifactDir, 'cr-seed.json'), JSON.stringify(mkSeed('ReviewFailurePathStructuredContentV2', 'code-reviewer', crTask, 'independent specification conformance review of failure-path output schema guarantees'), null, 2) + '\n');
writeFileSync(path.join(artifactDir, 'ct-seed.json'), JSON.stringify(mkSeed('CritiqueFailurePathStructuredContentV2', 'critic', ctTask, 'independent SpecDD gate: traceability, risk and acceptance falsifiability for the failure-path output schema spec'), null, 2) + '\n');

writeFileSync(path.join(artifactDir, 'candidate-request-r1-lintfixed.json'), JSON.stringify({
  candidateId,
  revision,
  authorIds: ['planner'],
  inputs: [
    { path: specRel, sha256: specSha },
    { path: ticketRel, sha256: ticketSha },
  ],
  reviewers: [
    { name: 'ReviewFailurePathStructuredContentV2', taskId: 'CR1', reviewerId: 'code-reviewer', payloadPath: `.omp/artifacts/${feature}/cr-payload-r1.json` },
    { name: 'CritiqueFailurePathStructuredContentV2', taskId: 'CT1', reviewerId: 'critic', payloadPath: `.omp/artifacts/${feature}/ct-payload-r1.json` },
  ],
}, null, 2) + '\n');
console.log(JSON.stringify({ specSha, ticketSha, candidateId }));
