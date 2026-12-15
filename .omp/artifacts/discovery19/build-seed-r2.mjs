import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import { canonicalJson } from '/home/opencode/.omp/agent/workflow-policy/execution-contract-binding.mjs';
const ROOT = '/home/opencode/projects/default/mcp-bridge';
const sha = b => createHash('sha256').update(b).digest('hex');
const specPath = `${ROOT}/.omp/artifacts/prompt-cross-index-r2-spec-r2.md`;
const specText = readFileSync(specPath, 'utf8');
const specSha = sha(readFileSync(specPath));
function region(name){const s=`<!-- specdd:${name}:start -->`,e=`<!-- specdd:${name}:end -->`;const i=specText.indexOf(s),j=specText.indexOf(e);if(i<0||j<0)throw new Error('missing '+name);return specText.slice(i+s.length,j);}
const bindings={}; for(const n of ['requirements','design','tasks','envelope']) bindings[n]={revision:'r2',sha256:sha(Buffer.from(region(n),'utf8'))};
const ledger = JSON.parse(region('tasks').match(/```json\n([\s\S]*?)\n```/)[1]);
const seed=JSON.parse(readFileSync(`${ROOT}/.omp/artifacts/discovery19/bootstrap-seed.json`,'utf8'));
const st=seed.state;
st.feature='prompt-cross-index'; st.revision='r2';
st.spec={path:specPath,sha256:specSha,sectionBindings:bindings};
const branch={id:'prompt-cross-index-r2',answerIds:[],taskIds:['CR1','CT1','T1','T2','T3','T4'],envelopeId:'env-prompt-cross-index-r2',sectionBindings:bindings};
st.packet={digest:sha(Buffer.from(canonicalJson({feature:st.feature,projectRoot:ROOT,sectionBindings:bindings,branches:[branch]}),'utf8')),branches:[branch],selectedBranchId:'prompt-cross-index-r2'};
const reg=JSON.parse(readFileSync(`${ROOT}/.omp/plans/review-sequence.json`,'utf8'));
const cand=reg.candidates.find(x=>x.id==='prompt-cross-index-r2'&&x.revision==='r2');
const rs=cand.dispatches[0].readSet.paths;
const byId=id=>st.tasks.find(t=>t.id===id);
const lt=id=>ledger.tasks.find(t=>t.id===id);
byId('CR1').effects.paths=rs; byId('CT1').effects.paths=rs;
for(const id of ['T1','T2','T3','T4']){
  const t=lt(id);
  if(!byId(id)){ const c=JSON.parse(JSON.stringify(byId('T2'))); c.id=id; st.tasks.push(c); }
  const task=byId(id);
  task.effects={kind:'write',paths:[...t.effects.paths,`.omp/artifacts/receipt_${id}.json`]};
  task.acceptanceIds=t.acceptanceIds;
  task.blockedBy = id==='T1' ? ['CR1','CT1'] : [id==='T2'?'T1':id==='T3'?'T2':'T3'];
  if(task.requires) task.requires=task.requires.map(r=>r);
}
st.tasks.sort((a,b)=>a.id.localeCompare(b.id,undefined,{numeric:true}));
st.acceptance=ledger.acceptance;
st.envelope.id='env-prompt-cross-index-r2';
st.envelope.allowedTaskIds=['CR1','CT1','T1','T2','T3','T4'];
st.envelope.writePaths=['T1','T2','T3','T4'].flatMap(id=>byId(id).effects.paths);
const dirs=new Set(['.omp/artifacts/discovery19','.omp/artifacts/discovery16','internal/search','internal/config','internal/service','internal/storage','internal/core','internal/catalog','internal/upstream','cmd/mcp-bridge']);
for(const p of rs){ const d=p.split('/').slice(0,2).join('/'); dirs.add(d); }
st.envelope.readPaths=[...dirs];
st.gate.markerPath=`${ROOT}/.omp/plans/prompt-cross-index/marker.json`; st.authorization=null; st.reviews=null; st.blockers=[]; st.capabilities=[]; st.decisions=[]; st.evidence=[]; st.suspension=null;
writeFileSync(`${ROOT}/.omp/artifacts/discovery19/bootstrap-seed-r2.json`,JSON.stringify(seed,null,1));
console.log('seed19 r2 ok packet',st.packet.digest.slice(0,12),'readPaths',st.envelope.readPaths.length,'tasks',st.tasks.map(t=>t.id).join(','));
