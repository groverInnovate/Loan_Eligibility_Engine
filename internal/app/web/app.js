const $=id=>document.getElementById(id);
let current=null,timer=null,processing=false,matchCursor=null,matchHistory=[],uploading=false;
function busy(value){processing=value;$('submit').disabled=value;$('submit').firstChild.textContent=value?'Processing… ':'Run matching ';}
let runs=[],historyPersistent=true;
const validRun=run=>run&&typeof run.batch_id==='string'&&typeof run.token==='string';
try{const saved=JSON.parse(localStorage.getItem('clickpe-runs')||'[]');if(Array.isArray(saved))runs=saved.filter(validRun);}catch{historyPersistent=false;}
function saveHistory(){
 try{let saved=[];try{saved=JSON.parse(localStorage.getItem('clickpe-runs')||'[]');}catch{}if(Array.isArray(saved))for(const run of saved.filter(validRun))if(!runs.some(item=>item.batch_id===run.batch_id))runs.push(run);localStorage.setItem('clickpe-runs',JSON.stringify(runs));historyPersistent=true;return true;}catch{historyPersistent=false;return false;}
}
try{const legacy=JSON.parse(sessionStorage.getItem('clickpe-batch'));if(validRun(legacy)&&!runs.some(run=>run.batch_id===legacy.batch_id))runs.unshift({batch_id:legacy.batch_id,token:legacy.token,file_name:'Previous upload'});if(saveHistory())sessionStorage.removeItem('clickpe-batch');}catch{}
function remember(run){
 const reference={batch_id:run.batch_id,token:run.token,file_name:run.file_name,created_at:run.created_at};
 const index=runs.findIndex(item=>item.batch_id===run.batch_id);if(index<0)runs.unshift(reference);else runs[index]={...runs[index],...reference};
 saveHistory();renderHistory();
}
function renderHistory(){
 $('run-list').replaceChildren();
 $('history-empty').hidden=!!runs.length;
 $('history-warning').hidden=historyPersistent;
 for(const run of runs){
  const item=document.createElement('li'),label=document.createElement('span'),name=document.createElement('strong'),date=document.createElement('small'),inspect=document.createElement('button');
  name.textContent=run.file_name||'CSV upload';label.appendChild(name);
  if(run.created_at){date.textContent=new Date(run.created_at).toLocaleString();label.appendChild(date);}
  inspect.disabled=uploading;inspect.type='button';inspect.className='secondary';inspect.textContent='Inspect';inspect.setAttribute('aria-label','Inspect '+name.textContent+(date.textContent?' · '+date.textContent:''));
  inspect.addEventListener('click',()=>{
   clearTimeout(timer);current=run;matchCursor=null;matchHistory=[];$('progress').hidden=true;$('results').hidden=true;
   $('history').hidden=true;$('show-history').setAttribute('aria-expanded','false');message('Loading run…');poll();
  });
  item.append(label,inspect);$('run-list').appendChild(item);
 }
}
function message(text,error=false){$('message').hidden=!text;$('message').textContent=text;$('message').className=error?'error':'';}
async function request(path,options={}){
 const response=await fetch(path,{...options,signal:AbortSignal.timeout(10000)});const data=await response.json();
 if(!response.ok){const error=new Error(data.error||'Request failed');error.status=response.status;throw error;}return data;
}
function stage(id,done,label){$(id).classList.toggle('done',done);$(id).textContent=label;$(id).setAttribute('aria-label',label+(done?' complete':' pending'));}
function render(data){
 if(current.file_name!==data.file_name){current.file_name=data.file_name;remember(current);}
 $('progress').hidden=false;$('batch').textContent=data.file_name;
 const complete=data.matching_status==='completed',failed=data.ingestion_status==='failed'||data.matching_status==='failed';
 const scanned=data.matching_progress?.users_scanned||0;
 busy(!complete&&!failed);
 $('users').textContent=data.accepted_rows.toLocaleString();$('pairs').textContent=(data.metrics.pairs_considered||data.matching_progress?.pairs_considered||0).toLocaleString();$('survivors').textContent=complete?((data.metrics.conditional||0)+(data.metrics.checked_rules_passed||0)).toLocaleString():'—';
 $('matching-progress').hidden=data.ingestion_status!=='ingested'||complete||failed;
 $('matching-progress').max=Math.max(data.accepted_rows,1);$('matching-progress').value=scanned;
 stage('stage-upload',data.upload_status!=='awaiting_upload','Upload');stage('stage-import',data.ingestion_status==='ingested','Import');stage('stage-match',data.matching_status==='completed','Match');
 $('summary').className=data.error?'error':'';
 $('summary').hidden=complete&&((data.metrics.conditional||0)+(data.metrics.checked_rules_passed||0))>0;
 $('stage-import').classList.toggle('failed',data.ingestion_status==='failed');
 if(data.ingestion_status==='failed'){$('stage-import').textContent='Import failed';$('stage-import').setAttribute('aria-label','Import failed');}
 $('summary').textContent=data.error||(complete?'No potential matches.':data.matching_status==='failed'?'Matching failed.':data.ingestion_status==='ingested'?(scanned>=data.accepted_rows?'Finalizing…':scanned?'Matching '+scanned.toLocaleString()+' / '+data.accepted_rows.toLocaleString()+' profiles':'Queued for matching…'):data.upload_status==='awaiting_upload'?'Waiting for file…':'Importing…');
 $('match-rows').replaceChildren();
 const labels={age:'Age',nationality:'Nationality',monthly_income_paise:'Income',work_experience_years:'Work experience',current_employer_years:'Current employer tenure',age_at_maturity:'Age at maturity',employment_status:'Employment',employer_category:'Employer',credit_score:'Credit score'};
 for(const match of data.matches){
  const row=document.createElement('tr');
  for(const value of [match.user_id,match.product_name]){const cell=document.createElement('td');cell.textContent=value;row.appendChild(cell);}
  const requirements=match.outstanding_requirements||[];
  const missing=match.missing_facts||requirements.filter(r=>r.missing_fields?.length&&!r.conflict);
  const issues=match.source_issues||requirements.filter(r=>r.conflict||!r.missing_fields?.length);
  const conflicts=issues.filter(r=>r.conflict),conditions=issues.filter(r=>!r.conflict);
  const passed=match.passed_checks||[];
  const status=document.createElement('td');
  for(const label of [match.known_criteria_passed||match.status==='checked_rules_passed'?'Known checks passed':null,missing.length?'Missing facts':null,conflicts.length?'Source conflict':null,conditions.length?'Source conditions':null].filter(Boolean)){
   const badge=document.createElement('span');badge.className='status';badge.textContent=label;status.appendChild(badge);
  }
  if(!status.childNodes.length)status.textContent='Additional checks';row.appendChild(status);
  const cell=document.createElement('td'),details=document.createElement('details'),summary=document.createElement('summary');details.className='requirements';summary.textContent=passed.length+' checks passed';details.appendChild(summary);
  const groups=[['Passed checks',passed],['Missing applicant facts',missing],['Source conflicts',conflicts],['Source conditions',conditions],['Preferences',match.preferences||[]],['Not stated in sources',match.unpublished_criteria||[]]];
  for(const [title,checks] of groups){
   if(!checks.length)continue;
   const heading=document.createElement('strong'),list=document.createElement('ul');heading.textContent=title;details.appendChild(heading);
   for(const check of checks){
    const item=document.createElement('li');item.textContent=(labels[check.field]||check.field)+': '+check.reason;
    for(const claim of check.conflict?.claims||[]){if(claim.evidence?.excerpt){const evidence=document.createElement('p');evidence.textContent=claim.scope+': '+claim.evidence.excerpt;item.appendChild(evidence);}}
    if(check.interpretation){const explanation=document.createElement('p');explanation.textContent='AI source interpretation: '+check.interpretation.explanation;item.appendChild(explanation);const evidence=document.createElement('p');evidence.textContent='Source: “'+check.interpretation.evidence_excerpt+'” · '+check.interpretation.model;item.appendChild(evidence);}
    list.appendChild(item);
   }
   details.appendChild(list);
  }
  cell.appendChild(details);
  row.appendChild(cell);$('match-rows').appendChild(row);
 }
 const first=matchHistory.length*data.match_page_size+1,total=(data.metrics.conditional||0)+(data.metrics.checked_rules_passed||0);
 $('preview').textContent=data.matches.length?first.toLocaleString()+'–'+(first+data.matches.length-1).toLocaleString()+' of '+total.toLocaleString():'0 matches';
 $('match-pagination').hidden=!matchHistory.length&&!data.has_more_matches;
 $('previous-matches').disabled=!matchHistory.length;$('next-matches').disabled=!data.has_more_matches;
 if(data.matches.length){const last=data.matches[data.matches.length-1];$('next-matches').dataset.user=last.user_id;$('next-matches').dataset.product=last.product_id;}
 $('results').hidden=!data.matches.length;
 return complete||failed;
}
async function poll(){
 clearTimeout(timer);if(!current)return;
 const batch=current,cursor=matchCursor;
 const query=cursor?'?'+new URLSearchParams({after_user_id:cursor.user_id,after_product_id:cursor.product_id}):'';
 try{const data=await request('/api/uploads/'+batch.batch_id+query,{headers:{Authorization:'Bearer '+batch.token}});if(current!==batch||matchCursor!==cursor)return;const terminal=render(data);message('');if(!terminal)timer=setTimeout(poll,2000);}catch(error){if(current!==batch||matchCursor!==cursor)return;if(error.status===404){busy(false);message('This run is no longer available.',true);return;}message('Connection interrupted. Retrying…',true);timer=setTimeout(poll,3000);}
}
$('show-history').addEventListener('click',()=>{const open=$('history').hidden;$('history').hidden=!open;$('show-history').setAttribute('aria-expanded',String(open));if(open){saveHistory();renderHistory();}});
$('csv').addEventListener('change',()=>{const file=$('csv').files[0];$('filename').textContent=file?file.name:'Choose a CSV';message('');});
$('refresh').addEventListener('click',poll);
$('next-matches').addEventListener('click',()=>{
 matchHistory.push(matchCursor);matchCursor={user_id:$('next-matches').dataset.user,product_id:$('next-matches').dataset.product};
 $('previous-matches').disabled=true;$('next-matches').disabled=true;poll();
});
$('previous-matches').addEventListener('click',()=>{
 if(!matchHistory.length)return;matchCursor=matchHistory.pop();
 $('previous-matches').disabled=true;$('next-matches').disabled=true;poll();
});
$('upload-form').addEventListener('submit',async event=>{
 event.preventDefault();const file=$('csv').files[0];if(!file)return;
 if(file.size>16*1024*1024){message('Choose a CSV no larger than 16 MiB.',true);return;}
 uploading=true;$('history').hidden=true;$('show-history').setAttribute('aria-expanded','false');$('show-history').disabled=true;current=null;matchCursor=null;matchHistory=[];busy(true);$('upload-form').setAttribute('aria-busy','true');message('Preparing upload…');clearTimeout(timer);$('progress').hidden=true;$('results').hidden=true;
 try{
  const created=await request('/api/uploads',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({file_name:file.name,size_bytes:file.size})});
  current={...created,file_name:file.name,created_at:new Date().toISOString()};remember(current);message('Uploading file…');
  const uploaded=await fetch(current.upload_url,{method:'PUT',headers:current.upload_headers,body:file});
  if(!uploaded.ok)throw new Error('Upload failed ('+uploaded.status+'). Start a new upload to retry.');
  message('');await poll();
 }catch(error){busy(false);message(error.message,true);}finally{uploading=false;$('show-history').disabled=false;renderHistory();$('submit').disabled=processing;$('upload-form').setAttribute('aria-busy','false');}
});
