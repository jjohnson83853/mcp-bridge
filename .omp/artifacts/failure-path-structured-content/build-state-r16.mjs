// Build the failure-path-structured-content r2 bootstrap seed from the planner's
// canonical specification. Persistence only: R/AC/T content comes from the spec.
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import path from 'node:path';
import { createHash } from 'node:crypto';
import { canonicalJson } from 'file:///home/opencode/.omp/agent/workflow-policy/execution-contract-binding.mjs';

const root = '/home/opencode/projects/default/mcp-bridge';
const feature = 'failure-path-structured-content';
const revision = 'r16';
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
  { id: 'R1', summary: 'Every failure delivery on the direct invocation surface (upstream error, dispatch failure, stored-input rejection, pinned-call rejection with binding) carries IsError:true, structuredContent validating against the advertised Def.OutputSchema via catalog.ValidateSchema, full attribution, preserved upstream content and upstream structured members; new code upstream_tool_error for upstream-reported errors.' },
  { id: 'R2', summary: 'Upstream isError:true with absent/non-object/attribution-only/nonconforming S conforms; absent-S wrap successes normalize under the ceiling to {"result": <upstream text>} (wrap-flag gated, source text only); over-ceiling bounded success keeps the r9 residual; normal returns are never turned into errors.' },
  { id: 'R3', summary: 'Over-ceiling failure frames deliver validator-conforming structuredContent via the repaired reference or a bounded validated attribution object; nil only when even that is unfit, with the existing substitution event; ceilings and r9 paging envelope keys unchanged (upstream_code formula pinned).' },
  { id: 'R4', summary: 'Preservation with declared supersessions: non-repairable tools keep r4 byte-for-byte; bounded success frames keep r9 verbatim-or-absent; the only advertisement change is targeted non-advertisement; stored catalog definitions/digests untouched.' },
  { id: 'R5', summary: 'A2 delivered: no bridge-native built-in advertises an outputSchema, and proxied tools whose advertised schema is unrepairable stop advertising it in tools/list and describe_tool without changing the stored definition or catalog_revision; repairable schemas stay advertised (A3).' },
];
const acceptance = [
  { id: 'AC1', requirementIds: ['R1'], ownerTaskIds: ['T1'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC2', requirementIds: ['R1'], ownerTaskIds: ['T1'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC3', requirementIds: ['R2'], ownerTaskIds: ['T1'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC4', requirementIds: ['R3'], ownerTaskIds: ['T2'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC5', requirementIds: ['R4'], ownerTaskIds: ['T2'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC6', requirementIds: ['R5'], ownerTaskIds: ['T3'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC7', requirementIds: ['R1'], ownerTaskIds: ['T1'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC8', requirementIds: ['R5'], ownerTaskIds: ['T3'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC9', requirementIds: ['R5'], ownerTaskIds: ['T1'], method: 'test', requiredEvidenceKinds: ['test'] },
];

const envelope = {
  id: 'env-failure-path-structured-content-implementation',
  root,
  allowedTaskIds: ['CR1', 'CT1', 'T1', 'T2', 'T3'],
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
  writePaths: [
    'internal/config/bounds.go',
    'internal/service/direct_execution.go',
    'internal/service/error_attribution.go',
    'internal/service/bounded_delivery.go',
    'internal/service/tool_metadata.go',
    'internal/service/projection.go',
    'internal/service/tools.go',
    'internal/service/progressive_direct_execution_test.go',
    'internal/service/bounded_delivery_test.go',
    'internal/service/failure_path_schema_test.go',
    'internal/service/tool_metadata_test.go',
    'internal/service/tools_test.go',
    'docs/runbooks/upstream-tool-errors.md',
  ],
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
    effects: { kind: 'write', paths: ['internal/config/bounds.go', 'internal/service/direct_execution.go', 'internal/service/error_attribution.go', 'internal/service/bounded_delivery.go', 'internal/service/tools.go', 'internal/service/progressive_direct_execution_test.go', 'internal/service/failure_path_schema_test.go', 'docs/runbooks/upstream-tool-errors.md'] },
    acceptanceIds: ['AC1', 'AC2', 'AC3', 'AC7', 'AC9'], evidenceIds: [], agentRoles: ['engineer'],
  },
  {
    id: 'T2', stage: 'implementation', status: 'pending', blockedBy: ['T1'], requires: [],
    effects: { kind: 'write', paths: ['internal/service/bounded_delivery.go', 'internal/service/bounded_delivery_test.go'] },
    acceptanceIds: ['AC4', 'AC5'], evidenceIds: [], agentRoles: ['engineer'],
  },
  {
    id: 'T3', stage: 'implementation', status: 'pending', blockedBy: ['T1'], requires: [],
    effects: { kind: 'write', paths: ['internal/service/tool_metadata.go', 'internal/service/projection.go', 'internal/service/tools.go', 'internal/service/tool_metadata_test.go', 'internal/service/tools_test.go'] },
    acceptanceIds: ['AC6', 'AC8'], evidenceIds: [], agentRoles: ['engineer'],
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
  reviews: null,
  sources: [],
  decisions: [],
  envelope,
  tasks,
  capabilities: [],
  evidence: [],
  blockers: [],
  gate: { markerPath, activationEvidenceIds: [] },
};

const seedPath = path.join(root, '.omp', 'artifacts', feature, `bootstrap-seed-${revision}.json`);
mkdirSync(path.dirname(seedPath), { recursive: true });
writeFileSync(seedPath, JSON.stringify({ statePath, markerPath, state }, null, 2) + '\n');
console.log(JSON.stringify({ seedPath, specSha, packetDigest: packet.digest, sectionBindings }));
