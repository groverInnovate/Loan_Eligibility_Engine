const page = $json;
const escape = value => String(value ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const labels = {nationality:'Nationality',monthly_income_paise:'Income requirement',work_experience_years:'Total employment tenure',current_employer_years:'Current employer tenure',employer_category:'Employer category',age_at_maturity:'Age at loan maturity',employment_status:'Employment category',credit_score:'Credit score'};
const safeURL = value => typeof value === 'string' && /^https:\/\/(www\.hdfc\.bank\.in|www\.icici\.bank\.in|www\.bajajfinserv\.in)\/[^\s<>"'\\]*$/.test(value) ? value : null;
const jobs = page.people.map(person => {
 const lines = [`Hello ${person.name},`,'',`Potential loan matches for profile ${person.user_id}:`];
 let html=`<p>Hello ${escape(person.name)},</p><p>Potential loan matches for profile ${escape(person.user_id)}:</p>`;
 for (const match of person.matches) {
  const state = match.status==='conditional_candidate' ? 'Conditional potential match' : 'Published checked requirements passed';
  const rate=`Advertised interest: ${(match.interest_min_bps/100).toFixed(2)}%–${(match.interest_max_bps/100).toFixed(2)}% per year`;
  const outstanding=match.evaluation.outstanding_requirements.map(r=>{
   const category=r.conflict?'Source conflict':r.issue_type==='missing_fact'||r.missing_fields?.length?'Missing applicant fact':'Source condition';
   return `${category} — ${labels[r.field] ?? r.field}: ${r.reason}${r.interpretation ? ' Source interpretation: '+r.interpretation.explanation : ''}`;
  });
  const passed=match.evaluation.passed_checks.map(r=>{
   const assumptions=(r.assumptions ?? []).map(a=>a.field==='nationality'?'Indian nationality':a.field==='income_basis'?'net monthly INR income':a.field);
   return `${labels[r.field] ?? r.field}${assumptions.length ? ' (assumed '+assumptions.join(', ')+')' : ''}`;
  });
  const url=safeURL(match.url);
  lines.push('',match.product_name,state,rate,`Checks passed: ${passed.join(', ') || 'None verified'}`,...outstanding,...(url?[url]:[]));
  html+=`<h3>${escape(match.product_name)}</h3><p>${escape(state)}<br>${escape(rate)}</p><p>Checks passed: ${escape(passed.join(', ') || 'None verified')}</p>`;
  if(outstanding.length) html+='<ul>'+outstanding.map(r=>'<li>'+escape(r)+'</li>').join('')+'</ul>';
  if(url) html+=`<p><a href="${escape(url)}">Official product criteria</a></p>`;
 }
 const disclaimer='These are indicative potential matches, not loan approval or an offer. Missing information and source conflicts still require verification.';
 lines.push('',disclaimer);html+='<p>'+escape(disclaimer)+'</p>';
 return {user_id:person.user_id,payload:{from:page.sender,to:page.recipient,subject:'Your potential personal-loan matches',text:lines.join('\n'),html}};
});
return [{json:{run_id:page.run_id,claim_token:page.claim_token,jobs}}];
