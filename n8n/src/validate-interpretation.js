const source = $('Prepare Interpretation').first().json;
const response = $json;
const clean = value => String(value ?? '').replace(/\s+/g,' ').trim();
let result = null, status = 'review_required', error = null;
try {
 if (response.error || !response.choices?.[0]?.message?.content) throw new Error('Gateway request failed');
 result = JSON.parse(response.choices[0].message.content);
 if (!Array.isArray(result.interpretations) || result.interpretations.length !== source.selected.length) throw new Error('Incomplete structured response');
 const seen = new Set();
 for (const item of result.interpretations) {
  const rule = source.selected.find(rule => rule.rule_index === item.rule_index);
  if (!rule || seen.has(item.rule_index) || item.classification !== rule.classification || typeof item.explanation !== 'string' || !item.explanation.trim() || item.explanation.length>1500 || typeof item.unresolved !== 'boolean') throw new Error('Unsupported interpretation or changed classification');
  const evidence = clean(JSON.stringify(rule.evidence ?? rule.conflict?.claims ?? source.evidence));
  if (typeof item.evidence_excerpt !== 'string' || item.evidence_excerpt.length<8 || !evidence.includes(clean(item.evidence_excerpt))) throw new Error('Evidence quote is not in source');
  if ((rule.classification === 'conditional' || rule.conflict) && !item.unresolved) throw new Error('Unresolved source condition was promoted');
  seen.add(item.rule_index);
 }
 status = 'validated';
} catch (failure) {
 error = failure.message;
 if (response.error || !response.choices) status='failed';
}
return [{json:{product_id:source.product_id,version_hash:source.version_hash,model:source.model,prompt_version:source.prompt_version,schema_version:source.schema_version,claim_token:source.claim_token,status,result,usage:response.usage ?? null,error}}];
