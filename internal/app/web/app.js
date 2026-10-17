const $=id=>document.getElementById(id);
let current=null,timer=null,processing=false;
function busy(value){processing=value;$('submit').disabled=value;$('submit').firstChild.textContent=value?'Processing… ':'Run matching ';}
try{current=JSON.parse(sessionStorage.getItem('clickpe-batch'));}catch{}
function message(text,error=false){$('message').hidden=!text;$('message').textContent=text;$('message').className=error?'error':'';}
async function request(path,options={}){
 const response=await fetch(path,{...options,signal:AbortSignal.timeout(10000)});const data=await response.json();
 if(!response.ok)throw new Error(data.error||'Request failed');return data;
}
function stage(id,done,label){$(id).classList.toggle('done',done);$(id).textContent=label;$(id).setAttribute('aria-label',label+(done?' complete':' pending'));}
function render(data){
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
 const labels={nationality:'Nationality',monthly_income_paise:'Income',work_experience_years:'Work experience',current_employer_years:'Current employer tenure',age_at_maturity:'Age at maturity',employment_status:'Employment',employer_category:'Employer',credit_score:'Credit score'};
 for(const match of data.matches){
  const row=document.createElement('tr');
  for(const value of [match.user_id,match.product_name]){const cell=document.createElement('td');cell.textContent=value;row.appendChild(cell);}
  const status=document.createElement('td'),badge=document.createElement('span');badge.className='status';badge.textContent=match.status==='conditional_candidate'?'Needs review':'Checks passed';status.appendChild(badge);row.appendChild(status);
  const cell=document.createElement('td'),requirements=match.outstanding_requirements||[];
  if(requirements.length){const details=document.createElement('details'),summary=document.createElement('summary'),list=document.createElement('ul');details.className='requirements';summary.textContent=requirements.length+' checks to verify';details.appendChild(summary);for(const requirement of requirements){const item=document.createElement('li');item.textContent=(labels[requirement.field]||requirement.field)+': '+requirement.reason;list.appendChild(item);}details.appendChild(list);cell.appendChild(details);}else{cell.textContent='—';}
  row.appendChild(cell);$('match-rows').appendChild(row);
 }
 $('preview').textContent='First '+data.matches.length;
 $('results').hidden=!data.matches.length;
 return complete||failed;
}
async function poll(){
 clearTimeout(timer);if(!current)return;
 try{const data=await request('/api/uploads/'+current.batch_id,{headers:{Authorization:'Bearer '+current.token}});const terminal=render(data);message('');if(!terminal)timer=setTimeout(poll,2000);}catch(error){message('Connection interrupted. Retrying…',true);timer=setTimeout(poll,3000);}
}
$('csv').addEventListener('change',()=>{const file=$('csv').files[0];$('filename').textContent=file?file.name:'Choose a CSV';message('');});
$('refresh').addEventListener('click',poll);
$('upload-form').addEventListener('submit',async event=>{
 event.preventDefault();const file=$('csv').files[0];if(!file)return;
 if(file.size>16*1024*1024){message('Choose a CSV no larger than 16 MiB.',true);return;}
 busy(true);$('upload-form').setAttribute('aria-busy','true');message('Preparing upload…');clearTimeout(timer);$('progress').hidden=true;$('results').hidden=true;
 try{
  current=await request('/api/uploads',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({file_name:file.name,size_bytes:file.size,use_demo_assumptions:$('demo').checked})});
  sessionStorage.setItem('clickpe-batch',JSON.stringify(current));message('Uploading file…');
  const uploaded=await fetch(current.upload_url,{method:'PUT',headers:current.upload_headers,body:file});
  if(!uploaded.ok)throw new Error('Upload failed ('+uploaded.status+'). Start a new upload to retry.');
  message('');await poll();
 }catch(error){busy(false);message(error.message,true);}finally{$('submit').disabled=processing;$('upload-form').setAttribute('aria-busy','false');}
});
if(current)poll();
