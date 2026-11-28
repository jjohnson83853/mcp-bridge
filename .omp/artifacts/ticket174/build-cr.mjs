// Build the CodeReviewer dispatch seed and the review-candidate registration
// request for candidate bounded-result-schema-compat-r1 (spec r1).
import { readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { createHash } from 'node:crypto';

const root = '/home/opencode/projects/default/mcp-bridge';
const feature = 'bounded-result-schema-compat';
const revision = 'r10';
const candidateId = `${feature}-${revision}`;
const specRel = '.scratch/bounded-result-schema-compat/spec-r10.md';
const ticketRel = '.scratch/bounded-result-schema-compat/issues/01-bounded-structured-content-schema-compat.md';
const ownerRel = '.omp/artifacts/ticket174/owner-cause-comment.md';
const sha = rel => createHash('sha256').update(readFileSync(path.join(root, rel))).digest('hex');
const specSha = sha(specRel);

const name = 'ReviewBoundedResultSchemaCompatRound9';
const statePath = path.join(root, '.omp', 'plans', 'execution-state.json');
const payloadRel = '.omp/artifacts/ticket174/cr-payload-r10.json';

const instructions = [
  `# Shared review packet - feature ${feature}, revision ${revision} (specification review)`,
  '',
  `Repo: ${root} (Go MCP bridge). Read-only: no edits, no mutating commands.`,
  `Candidate: \`${candidateId}\`, revision ${revision}, author planner.`,
  `Spec: \`${specRel}\` sha256 ${specSha}. Ticket: \`${ticketRel}\`.`,
  '',
  '## Authoritative intake',
  `- Owner cause determination (GOVERNS): \`${ownerRel}\``,
  '- Issue #174: invalid upstream structuredContent failed the whole call (caller-side rejection).',
  '- Owner-selected contract: keep `structuredContent` upstream-shaped on the bounded path; relocate the paging envelope to `_meta["mcp-bridge/paging"]`; AC2 = bridge-side substitution log; AC1 (caller fallback/warning) is OUT of this repository; AC3 (hard-fail boundary) belongs to the bridge.',
  '',
  '## Verified evidence (supplied)',
  '- Ceiling gate `internal/service/bounded_delivery.go:37`; ceilings 8192/1536 at `internal/config/bounds.go:225-226`.',
  '- Substitution renderers `renderResultPreview:184-200` (`StructuredContent: metadata` at :198), `renderResultPage:203-226`, `terminalResult:282-292`; sizing `previewSizingMetadata:297`, `pageSizingMetadata:309`, `boundedResultPrefix:338`, `resultEnvelopeContentBudget:371`.',
  '- Entry `boundedCallToolResultWithIdentity:464` -> `deliverBoundedResultWithIdentity:480`; DIRECT pass-through `direct_execution.go:79`; callers `direct_execution.go:87-92`.',
  '- Live frames: bounded `structuredContent={handle,is_error,paging_required,total_bytes}`; DIRECT = upstream 8-key object; retrieval frame = page metadata.',
  '- go-sdk v1.8.0 `CallToolResult.Meta` (`_meta`) at protocol.go:266-270; built-ins advertise no `outputSchema`.',
  '',
  '## Advisory mechanical findings (advisory, NOT gates)',
  '- `stale-citation`: `v1.8.0/mcp/protocol.go:266` does not resolve under the repo root (it is a module-cache path).',
  '- `shared-oracle`: the lint pairs AC7 with AC2-AC6 oracle lines; verify the spec claim "no two ACs share a test".',
  '- `ticket-mirror-drift`: the ticket file does not carry AC1-AC7 ids.',
  '',
  'Return your verdict for this exact candidate/revision.',
].join('\n');

const task = [
  '# Target',
  `Perform an INDEPENDENT specification-mode review of candidate \`${candidateId}\` (revision ${revision}) for the Go MCP bridge at ${root}. Read-only: no edits, no mutating commands, no implementation.`,
  '',
  '## Inputs to read',
  `- \`${specRel}\` (sha256 ${specSha}) - the candidate under review.`,
  `- \`${ticketRel}\` - the tracer-bullet ticket.`,
  `- \`${ownerRel}\` - the owner cause determination (governs over the first-pass bundle).`,
  '- `.omp/artifacts/ticket174/evidence.md` - evidence bundle + live wire frames.',
  '',
  '## Method',
  'Apply W09E. Stage 1 (spec compliance) before Stage 2 (quality). Trace R1-R6 -> AC1-AC7 -> T1-T4; verify each AC is observable, falsifiable and has a distinct oracle; check the design is feasible against the cited live interfaces; flag contradictions across requirements, design, acceptance and the task ledger; confirm the chosen contract matches the owner decision (upstream-shaped structuredContent, envelope under `_meta["mcp-bridge/paging"]`, AC2 bridge log, AC1 excluded, AC3 bridge guard).',
  '',
  '## Specific review targets',
  '1. AD1 fit rule determinism (pinned maximum widths; `measureResult` inclusion test) - does inclusion ever depend on actual digit widths?',
  '2. The ~10 call-site signature ripple (`direct_execution.go:87-92`, `tools.go:544,696,834,1131-1136`) - can a call site pass the wrong tool contract (built-ins must pass empty required lists)?',
  '3. Uniform relocation across preview, page/retrieval, terminal and duplicate-reference frames, plus the publisher-namespace path.',
  '4. Projected results with `projectionReasonStructuredContentNotMirrorable` - treated as not-mirrorable (omitted, logged per R4)?',
  '5. The owner-accepted wire-visible break (paging clients must read `_meta["mcp-bridge/paging"]`) - is it stated accurately and is any in-repo consumer left un-migrated?',
  '6. Observability (section 7): event fields, low-cardinality labels, counter and its verification ties.',
  '7. Whether the three advisory mechanical findings are real defects or false positives.',
  '',
  '## Output',
  'Report the subject mode (specification) and pass (initial). Give a clear verdict (APPROVE / REQUEST CHANGES / COMMENT). Every finding needs a stable id, class, severity (CRITICAL/HIGH/MEDIUM/LOW), confidence, a file:line anchor and a concrete fix. Note positive observations. `handoff` <=3072 UTF-8 bytes; put the long form in the structured output.',
].join('\n');

const seed = {
  intent: `Review specification ${candidateId}`,
  instructions,
  workflowDispatch: {
    statePath,
    schemaVersion: 1,
    projectRoot: root,
    feature,
    revision,
    requests: [{ name, taskId: 'CR1', agent: 'code-reviewer', effects: { kind: 'read', paths: [specRel] }, targetCandidateId: candidateId, targetRevision: revision }],
  },
  tasks: [{ name, agent: 'code-reviewer', task, solutionSpace: `independent specification review of ${candidateId}; verify the owner-selected bounded-result contract against the fixed acceptance set` }],
};

const candidateRequest = {
  candidateId,
  revision,
  authorIds: ['planner'],
  inputs: [
    { path: specRel, sha256: specSha },
    { path: ticketRel, sha256: sha(ticketRel) },
    { path: ownerRel, sha256: sha(ownerRel) },
  ],
  reviewers: [{ name, taskId: 'CR1', reviewerId: 'code-reviewer', payloadPath: payloadRel }],
};

const payload = {
  context: JSON.stringify({ instructions: seed.instructions, workflowDispatch: seed.workflowDispatch }),
  i: seed.intent,
  tasks: seed.tasks,
};
writeFileSync(path.join(root, payloadRel), JSON.stringify(payload) + '\n');
writeFileSync(path.join(root, '.omp/artifacts/ticket174/cr-seed.json'), JSON.stringify(seed, null, 2) + '\n');
writeFileSync(path.join(root, '.omp/artifacts/ticket174/candidate-request.json'), JSON.stringify(candidateRequest, null, 2) + '\n');
console.log(JSON.stringify({ specSha, candidateId, payloadRel, name }));
