import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import { canonicalJson } from '/home/opencode/.omp/agent/workflow-policy/execution-contract-binding.mjs';
const ROOT = '/home/opencode/projects/default/mcp-bridge';
const sha = b => createHash('sha256').update(b).digest('hex');
const specPath = `${ROOT}/.omp/artifacts/toolmeta2/spec-r4.md`;
const specText = readFileSync(specPath, 'utf8');
const specSha = sha(readFileSync(specPath));
function region(name){const s=`<!-- specdd:${name}:start -->`,e=`<!-- specdd:${name}:end -->`;const i=specText.indexOf(s),j=specText.indexOf(e);if(i<0||j<0)throw new Error('missing '+name);return specText.slice(i+s.length,j);}
const bindings={}; for(const n of ['requirements','design','tasks','envelope']) bindings[n]={revision:'r4',sha256:sha(Buffer.from(region(n),'utf8'))};
const ledger = JSON.parse(region('tasks').match(/```json\n([\s\S]*?)\n```/)[1]);
const seed=JSON.parse(readFileSync(`${ROOT}/.omp/artifacts/toolmeta2/bootstrap-seed.json`,'utf8'));
const st=seed.state;
st.feature='tool-metadata-closure'; st.revision='r4';
st.spec={path:specPath,sha256:specSha,sectionBindings:bindings};
const branch={id:'tool-metadata-closure-r4',answerIds:[],taskIds:['CR1','CT1','T1','T2','T3'],envelopeId:'env-tool-metadata-closure-r4',sectionBindings:bindings};
st.packet={digest:sha(Buffer.from(canonicalJson({feature:st.feature,projectRoot:ROOT,sectionBindings:bindings,branches:[branch]}),'utf8')),branches:[branch],selectedBranchId:'tool-metadata-closure-r4'};
const byId=id=>st.tasks.find(t=>t.id===id);
const lt=id=>ledger.tasks.find(t=>t.id===id);
for(const id of ['T1','T2','T3']){
  const t=lt(id); const task=byId(id);
  task.effects={kind:'write',paths:[...t.effects.paths,`.omp/artifacts/receipt_${id}.json`]};
  task.acceptanceIds=t.acceptanceIds;
  task.blockedBy = id==='T1' ? ['CR1','CT1'] : [id==='T2'?'T1':'T2'];
}
for(const id of ['CR1','CT1']){ byId(id).acceptanceIds=[]; byId(id).evidenceIds=[]; }
st.tasks.sort((a,b)=>a.id.localeCompare(b.id,undefined,{numeric:true}));
const acc=ledger.acceptance.map(a=>({...a,ownerTaskIds:a.ownerTaskIds.filter(o=>['T1','T2','T3'].includes(o))}));
st.acceptance=acc;
st.envelope.id='env-tool-metadata-closure-r4';
st.envelope.allowedTaskIds=['CR1','CT1','T1','T2','T3'];
st.envelope.writePaths=['T1','T2','T3'].flatMap(id=>byId(id).effects.paths);
st.envelope.readPaths=['.omp/artifacts/toolmeta2','.scratch/tool-metadata','internal/service','internal/search','internal/storage','internal/config','internal/upstream','internal/core','cmd/mcp-bridge','README.md','CHANGELOG.md'];
st.gate.markerPath=`${ROOT}/.omp/plans/tool-metadata-closure/marker.json`; st.authorization=null; st.reviews=null; st.blockers=[]; st.capabilities=[]; st.decisions=[]; st.evidence=[]; st.suspension=null;
writeFileSync(`${ROOT}/.omp/artifacts/toolmeta2/bootstrap-seed.json`,JSON.stringify(seed,null,1));
console.log('seed tm2 r4 ok packet',st.packet.digest.slice(0,12),'tasks',st.tasks.map(t=>t.id).join(','));
