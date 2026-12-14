import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { canonicalJson } from '/home/opencode/.omp/agent/workflow-policy/execution-contract-binding.mjs';
const ROOT = '/home/opencode/projects/default/mcp-bridge';
const sha = b => createHash('sha256').update(b).digest('hex');
const specPath = `${ROOT}/.omp/artifacts/discovery14/spec-r1.md`;
const specText = readFileSync(specPath, 'utf8');
const specSha = sha(readFileSync(specPath));
function region(name){const s=`<!-- specdd:${name}:start -->`,e=`<!-- specdd:${name}:end -->`;const i=specText.indexOf(s),j=specText.indexOf(e);if(i<0||j<0)throw new Error('missing '+name);return specText.slice(i+s.length,j);}
const bindings={}; for(const n of ['requirements','design','tasks','envelope']) bindings[n]={revision:'r1',sha256:sha(Buffer.from(region(n),'utf8'))};
const seed=JSON.parse(readFileSync(`${ROOT}/.omp/artifacts/issue165/bootstrap-seed.json`,'utf8'));
const st=seed.state;
st.feature='discovery-enrichment'; st.revision='r1';
st.spec={path:specPath,sha256:specSha,sectionBindings:bindings};
const branch={id:'discovery-enrichment-r1',answerIds:[],taskIds:['CR1','CT1','T1','T2','T3'],envelopeId:'env-discovery-enrichment-r1',sectionBindings:bindings};
st.packet={digest:sha(Buffer.from(canonicalJson({feature:st.feature,projectRoot:ROOT,sectionBindings:bindings,branches:[branch]}),'utf8')),branches:[branch],selectedBranchId:'discovery-enrichment-r1'};
const t1w=['internal/search/search.go','internal/search/bm25.go','internal/search/formatter_test.go','internal/search/search_test.go','.omp/artifacts/receipt_T1.json'];
const t2w=['internal/config/config.go','internal/config/bounds.go','internal/config/command.go','internal/config/config_test.go','internal/config/bounds_edge_test.go','cmd/mcp-bridge/wiring.go','cmd/mcp-bridge/serve.go','.omp/artifacts/receipt_T2.json'];
const t3w=['internal/service/index.go','internal/service/embedding.go','internal/service/tools.go','internal/service/reload.go','internal/service/durable_test.go','internal/service/embedding_test.go','internal/service/tool_metadata_test.go','.omp/artifacts/receipt_T3.json'];
st.envelope={id:'env-discovery-enrichment-r1',root:ROOT,allowedTaskIds:['CR1','CT1','T1','T2','T3'],readPaths:['.omp/artifacts/discovery14','internal/search','internal/config','internal/service','internal/storage','internal/core','cmd/mcp-bridge'],writePaths:[...t1w,...t2w,...t3w],allowedEffects:['read','write','test'],forbiddenEffects:['network','publish','deploy','schedule','credentials','infrastructure'],decisionPolicy:{ownerCategories:['scope-change','acceptance-change']},retryPolicy:{maxAttempts:1}};
const readPaths=['.omp/artifacts/discovery14/spec-r1.md','.omp/artifacts/discovery14/tickets/01-indexed-text-v2.md','.omp/artifacts/discovery14/refiner-assessment.md'];
const acMap={T1:['AC1','AC2','AC7','AC8','AC9','AC10'],T2:['AC3'],T3:['AC4','AC5','AC6','AC11']};
st.tasks=[
 {id:'CR1',stage:'research',status:'pending',blockedBy:[],requires:[],effects:{kind:'read',paths:readPaths},acceptanceIds:[],evidenceIds:[],agentRoles:['code-reviewer']},
 {id:'CT1',stage:'research',status:'pending',blockedBy:[],requires:[],effects:{kind:'read',paths:readPaths},acceptanceIds:[],evidenceIds:[],agentRoles:['critic']},
 {id:'T1',stage:'implementation',status:'pending',blockedBy:['CR1','CT1'],requires:[],effects:{kind:'write',paths:t1w},acceptanceIds:acMap.T1,evidenceIds:[],agentRoles:['engineer']},
 {id:'T2',stage:'implementation',status:'pending',blockedBy:['T1'],requires:[],effects:{kind:'write',paths:t2w},acceptanceIds:acMap.T2,evidenceIds:[],agentRoles:['engineer']},
 {id:'T3',stage:'implementation',status:'pending',blockedBy:['T1','T2'],requires:[],effects:{kind:'write',paths:t3w},acceptanceIds:acMap.T3,evidenceIds:[],agentRoles:['engineer']},
];
st.gate={markerPath:`${ROOT}/.omp/plans/discovery-enrichment/gate-marker.md`,activationEvidenceIds:[]};
st.authorization=null;st.reviews=null;st.blockers=[];st.capabilities=[];st.decisions=[];st.evidence=[];st.suspension=null;
st.requirements=['R1','R2','R3','R4','R5','R6','R7','R8'].map(id=>({id}));
const reqOf={AC1:['R1'],AC2:['R2'],AC3:['R2'],AC4:['R3'],AC5:['R4'],AC6:['R5'],AC7:['R6'],AC8:['R7'],AC9:['R7'],AC10:['R6'],AC11:['R8']};
st.acceptance=Object.keys(reqOf).map(id=>({id,requirementIds:reqOf[id],ownerTaskIds:[st.tasks.find(t=>t.acceptanceIds.includes(id)).id],method:'test',requiredEvidenceKinds:['test']}));
const fsha=p=>sha(readFileSync(`${ROOT}/${p}`));
st.sources=[
 {id:'src-ticket-14-staged',kind:'repository',artifact:{path:`${ROOT}/.omp/artifacts/discovery14/tickets/01-indexed-text-v2.md`,sha256:fsha('.omp/artifacts/discovery14/tickets/01-indexed-text-v2.md')},locator:'.omp/artifacts/discovery14/tickets/01-indexed-text-v2.md',recordedAt:'2026-12-14T20:00:00Z'},
 {id:'src-refiner-14',kind:'repository',artifact:{path:`${ROOT}/.omp/artifacts/discovery14/refiner-assessment.md`,sha256:fsha('.omp/artifacts/discovery14/refiner-assessment.md')},locator:'.omp/artifacts/discovery14/refiner-assessment.md',recordedAt:'2026-12-14T20:00:00Z'},
];
seed.statePath='.omp/plans/discovery-enrichment/execution-state.json';
seed.markerPath='.omp/plans/discovery-enrichment/gate-marker.md';
mkdirSync(`${ROOT}/.omp/artifacts/discovery14`,{recursive:true});
writeFileSync(`${ROOT}/.omp/artifacts/discovery14/bootstrap-seed.json`,JSON.stringify(seed,null,1));
console.log('seed ok packet',st.packet.digest.slice(0,12),'spec',specSha.slice(0,12));
