// Build the failure-path-structured-content r24 (owner scope-cut) bootstrap seed.
// Persistence only: R/AC/T content comes from `.scratch/.../spec-r24.md`.
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import path from 'node:path';
import { createHash } from 'node:crypto';
import { canonicalJson } from 'file:///home/opencode/.omp/agent/workflow-policy/execution-contract-binding.mjs';

const root = '/home/opencode/projects/default/mcp-bridge';
const feature = 'failure-path-structured-content';
const revision = 'r27';
const sha = value => createHash('sha256').update(value).digest('hex');
const specPath = path.join(root, '.scratch', feature, `spec-${revision}.md`);
const content = readFileSync(specPath, 'utf8');

const section = name => {
  const start = `<!-- specdd:${name}:start -->`;
  const end = `<!-- specdd:${name}:end -->`;
  const a = content.indexOf(start);
  const b = content.indexOf(end);
  if (a < 0 || b < a) throw new Error(`missing section ${name}`);
  return content.slice(a + start.length, b);
};
const sectionBindings = {};
for (const name of ['requirements', 'design', 'tasks', 'envelope']) {
  sectionBindings[name] = { revision, sha256: sha(section(name)) };
}
const specSha = sha(readFileSync(specPath));

const specRead = { kind: 'read', paths: [`.scratch/${feature}/spec-${revision}.md`] };
const requirements = [
  { id: 'R1', summary: 'Scoped failure-path schema-valid attribution (A1): for a tool with a repairable advertised outputSchema, every bridge-detected failure delivery (under-ceiling upstream error, over-ceiling failure frames, pre-dispatch rejection with a live binding) carries IsError:true, structuredContent validating via catalog.ValidateSchema against the schema tools/list serves, served tool_name, server from the binding, full attribution, preserved upstream body (bounded 144-escaped message prefix, full body in content[]), and the upstream_tool_error code.' },
  { id: 'R2', summary: 'Suppression (A3): a tool whose schema is unrepairable under AD3 (including validator/decode failure at publication) stops advertising outputSchema in tools/list and describe_tool, per-tool, with stored definitions/digests/catalog_revision unchanged; repairable schemas stay advertised.' },
  { id: 'R3', summary: 'Preservation: tools without a repairable advertised schema keep the r4 delivered contract byte-for-byte; success bounded frames keep the r9 verbatim-or-absent contract; r9 paging/store/byte-prefix invariants and the substitution event are untouched; failure-frame amendments only.' },
  { id: 'R4', summary: 'Declared residuals (owner-scoped): the publication-handoff stale-handler window (no repair, no AC, no test; runbook + ticket comment) and no-binding rejections keeping the r4 envelope with tool_name present and server absent (pinned as declared behavior).' },
];
const acceptance = [
  { id: 'AC1', requirementIds: ['R1'], ownerTaskIds: ['T1'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC2', requirementIds: ['R1', 'R4'], ownerTaskIds: ['T1'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC3', requirementIds: ['R2'], ownerTaskIds: ['T1'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC4', requirementIds: ['R3'], ownerTaskIds: ['T1'], method: 'test', requiredEvidenceKinds: ['test'] },
];

const writePaths = [
  'internal/config/bounds.go',
  'internal/service/direct_execution.go',
  'internal/service/error_attribution.go',
  'internal/service/bounded_delivery.go',
  'internal/service/tool_metadata.go',
  'internal/service/projection.go',
  'internal/service/tools.go',
  'internal/service/progressive_direct_execution_test.go',
  'internal/service/bounded_delivery_test.go',
  'internal/service/tool_metadata_test.go',
  'internal/service/tools_test.go',
  'docs/runbooks/upstream-tool-errors.md',
];
const envelope = {
  id: 'env-failure-path-structured-content-implementation',
  root,
  allowedTaskIds: ['CR1', 'CT1', 'T1'],
  readPaths: [
    `.scratch/${feature}`,
    `.omp/artifacts/${feature}`,
    '.omp/artifacts/token-eff05',
    '.scratch/bounded-result-schema-compat',
    'internal/service',
    'internal/core',
    'internal/config',
    'internal/observe',
    'internal/catalog',
    'docs',
    'go.mod',
  ],
  writePaths,
  allowedEffects: ['read', 'write', 'test'],
  forbiddenEffects: ['network', 'publish', 'deploy', 'schedule', 'credentials', 'infrastructure'],
  decisionPolicy: { technicalDecisionIds: [], ownerCategories: [] },
  retryPolicy: { maxAttempts: 1, resetOn: ['owner-signal', 'material-evidence'] },
};

const tasks = [
  { id: 'CR1', stage: 'research', status: 'pending', blockedBy: [], requires: [], effects: specRead, acceptanceIds: [], evidenceIds: [], agentRoles: ['code-reviewer'] },
  { id: 'CT1', stage: 'research', status: 'pending', blockedBy: [], requires: [], effects: specRead, acceptanceIds: [], evidenceIds: [], agentRoles: ['critic'] },
  {
    id: 'T1', stage: 'implementation', status: 'pending', blockedBy: [], requires: [],
    effects: { kind: 'write', paths: writePaths },
    acceptanceIds: ['AC1', 'AC2', 'AC3', 'AC4'], evidenceIds: [], agentRoles: ['engineer'],
  },
];

const branch = { id: `${feature}-${revision}`, answerIds: [], taskIds: tasks.map(task => task.id), envelopeId: envelope.id, sectionBindings };
const packet = {
  digest: sha(canonicalJson({ feature, projectRoot: root, sectionBindings, branches: [branch] })),
  branches: [branch],
  selectedBranchId: branch.id,
};

const statePath = path.join(root, '.omp', 'plans', feature, `execution-state.${revision}-bootstrap.json`);
const markerPath = path.join(root, '.omp', 'plans', feature, 'marker.json');
const state = {
  schemaVersion: 2,
  feature,
  revision,
  projectRoot: root,
  spec: { path: specPath, sha256: specSha, sectionBindings },
  packet,
  actors: { plannerId: 'planner', implementerIds: ['engineer'] },
  requirements,
  acceptance,
  authorization: null,
  reviews: { specification: null, tasks: null },
  sources: [],
  evidence: [],
  blockers: [],
  capabilities: [],
  decisions: [],
  envelope,
  tasks,
  gate: { markerPath, activationEvidenceIds: [] },
};
const seed = { statePath, markerPath, state };
const seedPath = path.join(root, '.omp', 'artifacts', feature, `bootstrap-seed-${revision}.json`);
mkdirSync(path.dirname(seedPath), { recursive: true });
writeFileSync(seedPath, JSON.stringify(seed, null, 2) + '\n');
console.log(JSON.stringify({ seedPath, specSha, packetDigest: packet.digest, sectionBindings }));
