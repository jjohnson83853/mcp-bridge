// Author the bounded-result-schema-compat candidate-bound packet state seed.
// Canonicalizes the planner spec (adds specdd section markers + the ENVELOPE
// section), computes section bindings and the packet digest, and emits the
// bootstrap seed for `execution-state.mjs bootstrap-feature`.
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import path from 'node:path';
import { createHash } from 'node:crypto';
import { canonicalJson } from 'file:///home/opencode/.omp/agent/workflow-policy/execution-contract-binding.mjs';

const root = '/home/opencode/projects/default/mcp-bridge';
const feature = 'bounded-result-schema-compat';
const revision = 'r13';
const sha = value => createHash('sha256').update(value).digest('hex');

// Rebuild the canonical candidate from the planner's raw specification. The only
// gating spec-lint repair applied here: the go-sdk module source is not inside the
// repository, so its citation must not use a repo-relative `file:line` form.
const rawPath = path.join(root, '.omp/artifacts/ticket174/planner-spec-r13-raw.md');
const specPath = path.join(root, '.scratch/bounded-result-schema-compat/spec-r13.md');
let content = readFileSync(rawPath, 'utf8')
  .replace(/protocol\.go:(\d+(?:-\d+)?)/g, 'protocol.go, module-source lines $1')
  .replace(/\uFFFD+/g, '…');
if (/protocol\.go:\d/.test(content)) throw new Error('stale citation not rewritten');
// Normalize the specdd section envelope: a planner revision must carry all four
// section pairs. Close any unclosed section immediately before the next marker.
for (const name of ['requirements', 'design', 'tasks', 'envelope']) {
  const start = content.indexOf(`<!-- specdd:${name}:start -->`);
  if (start < 0 || content.includes(`<!-- specdd:${name}:end -->`)) continue;
  const next = content.indexOf('<!-- specdd:', start + 1);
  const anchor = next >= 0 ? next : content.length;
  content = `${content.slice(0, anchor)}<!-- specdd:${name}:end -->\n\n${content.slice(anchor)}`;
}

const ENVELOPE = [
  '## 10. ENVELOPE (packet effects and exclusions)',
  '',
  '- Allowed tasks: CR1, CT1, T1, T2, T3, T4.',
  '- Allowed effects: `read`, `write`, `test`. Forbidden: `network`, `publish`, `deploy`, `schedule`, `credentials`, `infrastructure`.',
  '- Read paths: `internal/`, `.scratch/bounded-result-schema-compat/`, `docs/`, `go.mod`, `README.md`, `.omp/artifacts/`.',
  '- Write paths: `internal/service/bounded_delivery.go`, `internal/service/result_handle.go`, `internal/service/direct_execution.go`, `internal/service/tools.go`, `internal/observe/metrics.go`, `internal/service/bounded_delivery_test.go`, `internal/service/field_projection_surface_test.go`, `internal/service/result_paging_integration_test.go`, `internal/service/retrieve_result_test.go`.',
  '- Exclusions: no `internal/config` ceiling changes, no `tools/list` advertising change, no store-eviction or retrieval-routing change, no caller-repository change, no new paging fields beyond the relocation.',
  '',
].join('\n');

// Insert markers around named spec sections and append the envelope section.
const HEADERS = [
  '## 1. STATUS', '## 2. REQUIREMENTS', '## 3. EVIDENCE AND UNCERTAINTY', '## 4. DESIGN',
  '## 5. ACCEPTANCE CRITERIA', '## 6. TASK LEDGER', '## 7. OBSERVABILITY',
  '## 8. RELEASE AND RECOVERY', '## 9. CRITIC HANDOFF',
];
const bounds = name => {
  const start = content.indexOf(HEADERS[HEADERS.indexOf(name)]);
  const next = HEADERS[HEADERS.indexOf(name) + 1];
  const end = next ? content.indexOf(next) : content.length;
  if (start < 0 || end < start) throw new Error(`section bounds missing for ${name}`);
  return [start, end];
};
// Work from the end backwards so earlier indices stay valid. The planner-authored
// revision already carries the markers, so only insert them when they are absent.
if (!content.includes('<!-- specdd:requirements:start -->')) for (const [name, header] of [['tasks', '## 6. TASK LEDGER'], ['design', '## 4. DESIGN'], ['requirements', '## 2. REQUIREMENTS']]) {
  const start = content.indexOf(header);
  const idx = HEADERS.indexOf(header);
  const end = content.indexOf(HEADERS[idx + 1]);
  if (start < 0 || end < start) throw new Error(`marker insertion bounds missing for ${name}`);
  content = `${content.slice(0, end)}<!-- specdd:${name}:end -->\n\n${content.slice(end)}`;
  content = `${content.slice(0, start)}<!-- specdd:${name}:start -->\n${content.slice(start)}`;
}
if (!content.includes('<!-- specdd:envelope:start -->')) content = `${content.trimEnd()}\n\n<!-- specdd:envelope:start -->\n${ENVELOPE}<!-- specdd:envelope:end -->\n`;
writeFileSync(specPath, content);

const section = name => {
  const start = content.indexOf(`<!-- specdd:${name}:start -->`);
  const end = content.indexOf(`<!-- specdd:${name}:end -->`);
  if (start < 0 || end < start) throw new Error(`section ${name} missing`);
  return content.slice(start + `<!-- specdd:${name}:start -->`.length, end);
};
const sectionBindings = {};
for (const name of ['requirements', 'design', 'tasks', 'envelope']) {
  sectionBindings[name] = { revision, sha256: sha(section(name)) };
}
const specSha = sha(readFileSync(specPath));

const readTaskEffects = { kind: 'read', paths: ['.scratch/bounded-result-schema-compat/spec-r13.md'] };
const writeEffects = paths => ({ kind: 'write', paths });

const requirements = [
  { id: 'R1', summary: 'Every bounded frame (preview, page/retrieval, terminal, duplicate-reference) delivers structuredContent that is upstream-verbatim or absent, never a bridge envelope key.' },
  { id: 'R2', summary: 'The per-frame paging envelope relocates to result._meta["mcp-bridge/paging"] with today\'s exact key sets; paging and handle retrieval work end to end and pages concatenate byte-equal to the retained payload.' },
  { id: 'R3', summary: 'Under-ceiling (DIRECT) results are unchanged: content and structuredContent pass through exactly as today with no paging meta.' },
  { id: 'R4', summary: 'A bounded whole-result frame whose delivered structuredContent lacks an advertised required property logs one warn event structured_content_substituted with server, tool, frame kind and sorted missing_properties, and increments a counter.' },
  { id: 'R5', summary: 'Hard failure only when a rendered bounded frame would carry neither non-empty content[] text nor structuredContent.' },
  { id: 'R6', summary: 'SEP-2106 structured output is preserved verbatim where the upstream object is available and fits the frame budget.' },
];

const acceptance = [
  { id: 'AC1', requirementIds: ['R1'], ownerTaskIds: ['T1'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC2', requirementIds: ['R4'], ownerTaskIds: ['T3'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC3', requirementIds: ['R5'], ownerTaskIds: ['T4'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC4', requirementIds: ['R2'], ownerTaskIds: ['T2'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC5', requirementIds: ['R3'], ownerTaskIds: ['T1'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC6', requirementIds: ['R6'], ownerTaskIds: ['T1'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC7', requirementIds: ['R4'], ownerTaskIds: ['T3'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC8', requirementIds: ['R4'], ownerTaskIds: ['T3'], method: 'test', requiredEvidenceKinds: ['test'] },
  { id: 'AC9', requirementIds: ['R2', 'R5'], ownerTaskIds: ['T2'], method: 'test', requiredEvidenceKinds: ['test'] },
];

const bounded = 'internal/service/bounded_delivery.go';
const tasks = [
  { id: 'CR1', stage: 'research', blockedBy: [], requires: [], effects: readTaskEffects, acceptanceIds: [], evidenceIds: [], agentRoles: ['code-reviewer'] },
  { id: 'CT1', stage: 'research', blockedBy: [], requires: [], effects: readTaskEffects, acceptanceIds: [], evidenceIds: [], agentRoles: ['critic'] },
  { id: 'T1', stage: 'implementation', blockedBy: [], requires: [], acceptanceIds: ['AC1', 'AC5', 'AC6'], evidenceIds: [], agentRoles: ['engineer'], effects: writeEffects([
    bounded, 'internal/service/result_handle.go', 'internal/service/direct_execution.go', 'internal/service/tools.go',
    'internal/service/field_projection.go',
    'internal/service/bounded_delivery_test.go', 'internal/service/field_projection_surface_test.go', 'internal/service/retrieve_result_test.go',
    'internal/service/result_handle_test.go',
  ]) },
  { id: 'T2', stage: 'implementation', blockedBy: ['T1'], requires: [], acceptanceIds: ['AC4', 'AC9'], evidenceIds: [], agentRoles: ['engineer'], effects: writeEffects([
    bounded, 'internal/service/result_paging_integration_test.go', 'internal/service/retrieve_result_test.go',
    'internal/service/discovery_paging_test.go', 'internal/service/progressive_direct_execution_test.go',
    'internal/config/bounds.go', 'internal/config/validate_edge_test.go',
  ]) },
  { id: 'T3', stage: 'implementation', blockedBy: ['T1'], requires: [], acceptanceIds: ['AC2', 'AC7', 'AC8'], evidenceIds: [], agentRoles: ['engineer'], effects: writeEffects([
    bounded, 'internal/observe/metrics.go', 'internal/observe/log.go', 'internal/observe/envelope.go',
    'internal/observe/log_test.go', 'internal/observe/metrics_test.go', 'internal/observe/edge_test.go',
    'internal/service/bounded_delivery_test.go', 'cmd/mcp-bridge/logging_contract_test.go', 'docs/logging-contract.md',
  ]) },
  { id: 'T4', stage: 'implementation', blockedBy: ['T1'], requires: [], acceptanceIds: ['AC3'], evidenceIds: [], agentRoles: ['engineer'], effects: writeEffects([
    bounded, 'internal/service/bounded_delivery_test.go',
  ]) },
].map(task => ({ status: 'pending', ...task }));

const envelope = {
  id: 'env-1',
  root,
  allowedTaskIds: tasks.map(task => task.id),
  readPaths: ['internal/', '.scratch/bounded-result-schema-compat/', 'docs/', 'go.mod', 'README.md', '.omp/artifacts/'],
  writePaths: [
    'internal/service/bounded_delivery.go', 'internal/service/result_handle.go', 'internal/service/direct_execution.go',
    'internal/service/tools.go', 'internal/observe/metrics.go', 'internal/observe/log.go',
    'internal/service/field_projection.go', 'internal/config/bounds.go', 'internal/config/validate_edge_test.go',
    'internal/observe/envelope.go', 'docs/logging-contract.md', 'cmd/mcp-bridge/logging_contract_test.go',
    'internal/observe/log_test.go', 'internal/observe/metrics_test.go', 'internal/observe/edge_test.go',
    'internal/service/bounded_delivery_test.go', 'internal/service/result_handle_test.go',
    'internal/service/field_projection_surface_test.go', 'internal/service/result_paging_integration_test.go',
    'internal/service/retrieve_result_test.go', 'internal/service/discovery_paging_test.go',
    'internal/service/progressive_direct_execution_test.go',
  ],
  allowedEffects: ['read', 'write', 'test'],
  forbiddenEffects: ['network', 'publish', 'deploy', 'schedule', 'credentials', 'infrastructure'],
  decisionPolicy: { technicalDecisionIds: [], ownerCategories: [] },
  retryPolicy: { maxAttempts: 1, resetOn: ['owner-signal', 'material-evidence'] },
};

const branch = { id: `${feature}-${revision}`, answerIds: [], taskIds: tasks.map(task => task.id), envelopeId: envelope.id, sectionBindings };
const packet = { digest: sha(canonicalJson({ feature, projectRoot: root, sectionBindings, branches: [branch] })), branches: [branch], selectedBranchId: branch.id };

const statePath = path.join(root, '.omp', 'plans', feature, 'execution-state.json');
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
  authorization: null,
  reviews: null,
  sources: [],
  decisions: [],
  envelope,
  tasks,
  capabilities: [],
  acceptance,
  evidence: [],
  blockers: [],
  gate: { markerPath, activationEvidenceIds: [] },
};

const seedPath = path.join(root, '.omp', 'artifacts', 'ticket174', 'bootstrap-seed-r1.json');
mkdirSync(path.dirname(seedPath), { recursive: true });
writeFileSync(seedPath, JSON.stringify({ statePath, markerPath, state }, null, 2) + '\n');
console.log(JSON.stringify({ seedPath, specSha, packetDigest: packet.digest, sectionBindings, tasks: tasks.map(t => t.id) }));
