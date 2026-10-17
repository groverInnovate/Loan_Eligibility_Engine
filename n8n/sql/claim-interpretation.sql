WITH candidate AS (
 SELECT v.* FROM loan_products p JOIN product_rule_versions v
 ON v.product_id=p.product_id AND v.version_hash=p.current_version_hash
 WHERE EXISTS(SELECT 1 FROM jsonb_array_elements(v.rules) r WHERE r->>'classification' IN ('conditional','preferred') OR r ? 'conflict')
 AND NOT EXISTS(SELECT 1 FROM interpretation_cache c WHERE c.product_id=v.product_id AND c.version_hash=v.version_hash
   AND c.model='openai/gpt-4.1-mini' AND c.prompt_version='source-v1' AND c.schema_version='interpretation-v1'
   AND (c.status IN ('validated','review_required') OR c.claimed_until>now() OR c.attempt_count>=3))
 ORDER BY v.product_id LIMIT 1
), claimed AS (
 INSERT INTO interpretation_cache(product_id,version_hash,model,prompt_version,schema_version,status,claim_token,claimed_until)
 SELECT product_id,version_hash,'openai/gpt-4.1-mini','source-v1','interpretation-v1','processing',gen_random_uuid()::text,now()+interval '90 seconds' FROM candidate
 ON CONFLICT(product_id,version_hash,model,prompt_version,schema_version) DO UPDATE SET
 status='processing',claim_token=EXCLUDED.claim_token,claimed_until=EXCLUDED.claimed_until,
 attempt_count=interpretation_cache.attempt_count+1,updated_at=now()
 WHERE interpretation_cache.status IN ('processing','failed') AND interpretation_cache.claimed_until<now() AND interpretation_cache.attempt_count<3
 RETURNING *
) SELECT c.*,v.rules,v.evidence FROM claimed c JOIN candidate v USING(product_id,version_hash);
