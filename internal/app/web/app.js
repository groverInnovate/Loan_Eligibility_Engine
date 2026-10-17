const $=id=>document.getElementById(id);
let current=null,timer=null;
try{current=JSON.parse(sessionStorage.getItem('clickpe-batch'));}catch{}
function message(text,error=false){$('message').textContent=text;$('message').className=error?'error':'';}
async function request(path,options={}){
 const response=await fetch(path,options);const data=await response.json();
 if(!response.ok)throw new Error(data.error||'Request failed');return data;
}
function stage(id,done,label){$(id).classList.toggle('done',done);$(id).textContent=(done?'Complete: ':'Pending: ')+label;}
function render(data){
 $('progress').hidden=false;$('batch').textContent='Batch '+data.batch_id+' · '+data.file_name;
 $('users').textContent=data.accepted_rows.toLocaleString();$('pairs').textContent=(data.metrics.pairs_considered||0).toLocaleString();$('survivors').textContent=(data.metrics.sql_survivors||0).toLocaleString();
 stage('stage-upload',data.upload_status!=='awaiting_upload','Upload stored');stage('stage-import',data.ingestion_status==='ingested','Profiles imported');stage('stage-match',data.matching_status==='completed','Matching complete');
 const complete=data.matching_status==='completed';
 $('summary').className=data.error?'error':'';
 $('summary').textContent=data.error|| (complete?`${data.metrics.conditional||0} conditional candidates; ${data.metrics.checked_rules_passed||0} passed the published checked rules.`:data.ingestion_status==='ingested'?'Matching is processing bounded pages…':data.upload_status==='awaiting_upload'?'Waiting for upload…':'Validating and importing profiles…');
 const n=data.notifications;$('notifications').textContent=Object.keys(n).length?'Notifications: '+Object.entries(n).map(([status,count])=>`${count} ${status}`).join(' · ')+'. SES acceptance does not confirm delivery.':complete?'No notification jobs prepared yet. Sending requires a configured, controlled test inbox.':'';
 $('match-rows').replaceChildren();
 for(const match of data.matches){const row=document.createElement('tr');for(const value of [match.user_id,match.product_name,match.status==='conditional_candidate'?'Conditional candidate':'Checked rules passed',(match.outstanding_requirements||[]).map(r=>`${r.field}: ${r.reason}`).join('; ')||'None recorded']){const cell=document.createElement('td');cell.textContent=value;row.appendChild(cell);}$('match-rows').appendChild(row);}
 $('results').hidden=!data.matches.length;
 return complete||data.ingestion_status==='failed';
}
async function poll(){
 clearTimeout(timer);if(!current)return;
 try{const data=await request('/api/uploads/'+current.batch_id,{headers:{Authorization:'Bearer '+current.token}});const terminal=render(data);if(!terminal)timer=setTimeout(poll,2000);}catch(error){message(error.message+' Use Refresh status to retry.',true);}
}
$('refresh').addEventListener('click',poll);
$('upload-form').addEventListener('submit',async event=>{
 event.preventDefault();const file=$('csv').files[0];if(!file)return;
 if(file.size>16*1024*1024){message('Choose a CSV no larger than 16 MiB.',true);return;}
 $('submit').disabled=true;$('upload-form').setAttribute('aria-busy','true');message('Preparing upload…');clearTimeout(timer);$('progress').hidden=true;$('results').hidden=true;
 try{
  current=await request('/api/uploads',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({file_name:file.name,size_bytes:file.size,use_demo_assumptions:$('demo').checked})});
  sessionStorage.setItem('clickpe-batch',JSON.stringify(current));message('Uploading file…');
  const uploaded=await fetch(current.upload_url,{method:'PUT',headers:current.upload_headers,body:file});
  if(!uploaded.ok)throw new Error('Upload failed ('+uploaded.status+'). Start a new upload to retry.');
  message('Upload stored. Processing continues independently of this page.');await poll();
 }catch(error){message(error.message,true);}finally{$('submit').disabled=false;$('upload-form').setAttribute('aria-busy','false');}
});
if(current)poll();
