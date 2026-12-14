import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import { canonicalJson } from '/home/opencode/.omp/agent/workflow-policy/execution-contract-binding.mjs';
const ROOT = '/home/opencode/projects/default/mcp-bridge';
const sha = b => createHash('sha256').update(b).digest('hex');
const specPath = `${ROOT}/.omp/artifacts/discovery16/spec-r1.md`;
const specText = readFileSync(specPath, 'utf8');
const specSha = sha(readFileSync(specPath));
function region(name){const s=`<!-- specdd:${name}:start -->`,e=`<!-- specdd:${name}:end -->`;const i=specText.indexOf(s),j=specText.indexOf(e);if(i<0||j<0)throw new Error('missing '+name);return specText.slice(i+s.length,j);}
const bindings={}; for(const n of ['requirements','design','tasks','envelope']) bindings[n]={revision:'r1',sha256:sha(Buffer.from(region(n),'utf8'))};
const seed=JSON.parse(readFileSync(`${ROOT}/.omp/artifacts/discovery14/bootstrap-seed-r6.json`,'utf8'));
const st=seed.state;
st.feature='discovery-filters-kind'; st.revision='r1';
st.spec={path:specPath,sha256:specSha,sectionBindings:bindings};
const branch={id:'discovery-filters-kind-r1',answerIds:[],taskIds:['CR1','CT1','T1','T2'],envelopeId:'env-discovery-filters-kind-r1',sectionBindings:bindings};
st.packet={digest:sha(Buffer.from(canonicalJson({feature:st.feature,projectRoot:ROOT,sectionBindings:bindings,branches:[branch]}),'utf8')),branches:[branch],selectedBranchId:'discovery-filters-kind-r1'};
const byId=id=>st.tasks.find(t=>t.id===id);
const cited=JSON.parse(readFileSync(`${ROOT}/.omp/artifacts/discovery16/cited-paths.json`,'utf8'));
byId('CR1').effects.paths=cited; byId('CT1').effects.paths=cited;
const t1=byId('T1'); t1.effects.paths=['internal/search/search.go','internal/search/search_test.go','.omp/artifacts/receipt_T1.json']; t1.acceptanceIds=['AC1','AC2','AC3','AC4','AC5','AC6']; t1.blockedBy=['CR1','CT1'];
const t2=byId('T2'); t2.effects.paths=['internal/service/tools.go','internal/service/tools_test.go','internal/service/authorization_test.go','.omp/artifacts/receipt_T2.json']; t2.acceptanceIds=['AC4','AC5','AC6']; t2.blockedBy=['T1'];
st.tasks=st.tasks.filter(t=>t.id!=='T3');
st.acceptance=[
 {id:'AC1',requirementIds:['R1'],ownerTaskIds:['T1'],method:'test',requiredEvidenceKinds:['test']},
 {id:'AC2',requirementIds:['R2'],ownerTaskIds:['T1'],method:'test',requiredEvidenceKinds:['test']},
 {id:'AC3',requirementIds:['R3'],ownerTaskIds:['T1'],method:'test',requiredEvidenceKinds:['test']},
 {id:'AC4',requirementIds:['R4'],ownerTaskIds:['T1','T2'],method:'test',requiredEvidenceKinds:['test']},
 {id:'AC5',requirementIds:['R5'],ownerTaskIds:['T1','T2'],method:'test',requiredEvidenceKinds:['test']},
 {id:'AC6',requirementIds:['R6'],ownerTaskIds:['T1','T2'],method:'test',requiredEvidenceKinds:['test']}];
st.envelope.id='env-discovery-filters-kind-r1';
st.envelope.allowedTaskIds=['CR1','CT1','T1','T2'];
st.envelope.writePaths=[...t1.effects.paths,...t2.effects.paths];
st.authorization=null; st.reviews=null; st.blockers=[]; st.capabilities=[]; st.decisions=[]; st.evidence=[]; st.suspension=null;
writeFileSync(`${ROOT}/.omp/artifacts/discovery16/bootstrap-seed.json`,JSON.stringify(seed,null,1));
console.log('seed16 ok packet',st.packet.digest.slice(0,12));
