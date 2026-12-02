import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import path from 'node:path';
import { createHash } from 'node:crypto';
import { canonicalJson } from 'file:///home/opencode/.omp/agent/workflow-policy/execution-contract-binding.mjs';

const root = '/home/opencode/projects/default/mcp-bridge';
const feature = 'failure-path-structured-content';
const revision = 'r40';
const sha = value => createHash('sha256').update(value).digest('hex');
const specPath = path.join(root, '.scratch', feature, `spec-${revision}.md`);
const content = readFileSync(specPath, 'utf8');
const section = name => {
  const a = content.indexOf(`<!-- specdd:${name}:start -->`);
  const b = content.indexOf(`<!-- specdd:${name}:end -->`);
  if (a < 0 || b < a) throw new Error(`missing section ${name}`);
  return content.slice(a + `<!-- specdd:${name}:start -->`.length, b);
};
const sectionBindings = {};
for (const name of ['requirements', 'design', 'tasks', 'envelope']) sectionBindings[name] = { revision, sha256: sha(section(name)) };
const specSha = sha(readFileSync(specPath));

const specRead = { kind: 'read', paths: [`.scratch/${feature}/spec-${revision}.md`] };
const requirements = [
  { id: 'R1', summary: 'Upstream-error failure delivery: for a proxied tool with a repairable advertised outputSchema, an upstream IsError result returns IsError:true with schema-valid structuredContent (real object validated at delivery, maxObject fallback), upstream_tool_error code, served tool_name/server, bounded 144-escaped message prefix, wrap result when required, full upstream body in content[].' },
  { id: 'R2', summary: 'Suppression: an unrepairable advertised schema (maxObject fails validation, invalid schema document, or a required member outside the AD1 member set) is not advertised by tools/list or describe_tool; stored definitions/digests/catalog_revision unchanged.' },
  { id: 'R3', summary: 'Preservation: non-repairable tools keep the r4 bytes; success deliveries keep r9 verbatim-or-absent; named r4/r9/descriptor/describe pins run unmodified; no S normalization.' },
  { id: 'R4', summary: 'Declared non-goals deferred to a follow-up issue: invalid-args/dispatch arms, rejectPinnedCall and pre-dispatch arms, outer catalog_changed/target arms, delivery-internal returns, bounded failure frames, describe interest-lane barrier, :305 served-name repair, harness rework beyond AC1/AC2 seams.' },
];
const acceptance = [
  { id: 'AC1', requirementIds: ['R1'], ownerTaskIds: ['T1'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC2', requirementIds: ['R2'], ownerTaskIds: ['T1'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC3', requirementIds: ['R3'], ownerTaskIds: ['T1'], method: 'test', requiredEvidenceKinds: ['test'] },
];
const writePaths = [
  'internal/service/error_attribution.go',
  'internal/service/bounded_delivery.go',
  'internal/service/direct_execution.go',
  'internal/service/tool_metadata.go',
  'internal/service/projection.go',
  'internal/service/tools.go',
  'internal/service/progressive_direct_execution_test.go',
  'internal/service/progressive_session_test.go',
  'internal/service/tool_metadata_test.go',
  'internal/service/tools_test.go',
];
const envelope = {
  id: 'env-failure-path-structured-content-r36',
  root,
  allowedTaskIds: ['CR1', 'CT1', 'T1'],
  readPaths: [`.scratch/${feature}`, `.omp/artifacts/${feature}`, '.omp/artifacts/token-eff05', 'internal/service', 'internal/core', 'internal/config', 'internal/catalog', 'docs', 'go.mod'],
  writePaths,
  allowedEffects: ['read', 'write', 'test'],
  forbiddenEffects: ['network', 'publish', 'deploy', 'schedule', 'credentials', 'infrastructure'],
  decisionPolicy: { technicalDecisionIds: [], ownerCategories: [] },
  retryPolicy: { maxAttempts: 1, resetOn: ['owner-signal', 'material-evidence'] },
};
const tasks = [
  { id: 'CR1', stage: 'research', status: 'pending', blockedBy: [], requires: [], effects: specRead, acceptanceIds: [], evidenceIds: [], agentRoles: ['code-reviewer'] },
  { id: 'CT1', stage: 'research', status: 'pending', blockedBy: [], requires: [], effects: specRead, acceptanceIds: [], evidenceIds: [], agentRoles: ['critic'] },
  { id: 'T1', stage: 'implementation', status: 'pending', blockedBy: [], requires: [], effects: { kind: 'write', paths: writePaths }, acceptanceIds: ['AC1', 'AC2', 'AC3'], evidenceIds: [], agentRoles: ['engineer'] },
];
const branch = { id: `${feature}-${revision}`, answerIds: [], taskIds: tasks.map(t => t.id), envelopeId: envelope.id, sectionBindings };
const packet = { digest: sha(canonicalJson({ feature, projectRoot: root, sectionBindings, branches: [branch] })), branches: [branch], selectedBranchId: branch.id };
const markerPath = path.join(root, '.omp', 'plans', feature, 'marker.json');
const state = {
  schemaVersion: 2, feature, revision, projectRoot: root,
  spec: { path: specPath, sha256: specSha, sectionBindings },
  packet,
  actors: { plannerId: 'planner', implementerIds: ['engineer'] },
  requirements, acceptance,
  authorization: null,
  reviews: { specification: null, tasks: null },
  sources: [], evidence: [], blockers: [], capabilities: [], decisions: [],
  envelope, tasks,
  gate: { markerPath, activationEvidenceIds: [] },
};
const seedPath = path.join(root, '.omp', 'artifacts', feature, `bootstrap-seed-${revision}.json`);
mkdirSync(path.dirname(seedPath), { recursive: true });
writeFileSync(seedPath, JSON.stringify({ statePath: path.join(root, '.omp', 'plans', 'execution-state.json'), markerPath, state }, null, 2) + '\n');
console.log(JSON.stringify({ seedPath, specSha, packetDigest: packet.digest, sectionBindings }));
