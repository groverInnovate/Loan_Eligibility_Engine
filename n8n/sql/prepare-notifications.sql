WITH claimed AS (
 UPDATE notification_dispatches d SET claim_token=gen_random_uuid()::text,claimed_until=now()+interval '60 seconds'
 WHERE run_id=(SELECT run_id FROM notification_dispatches WHERE prepared_at IS NULL
 AND (claimed_until IS NULL OR claimed_until<now()) AND EXISTS(SELECT 1 FROM notification_settings WHERE sender IS NOT NULL AND recipient IS NOT NULL)
 ORDER BY created_at LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING *
), selected_users AS MATERIALIZED (
 SELECT DISTINCT m.run_id,m.user_id FROM claimed d JOIN matches m USING(run_id)
 WHERE NOT EXISTS(SELECT 1 FROM notifications n WHERE n.run_id=m.run_id AND n.user_id=m.user_id)
 ORDER BY m.run_id,m.user_id LIMIT 250
), people AS (
 SELECT u.user_id,u.name,jsonb_agg(jsonb_build_object('match_id',m.match_id,'product_name',p.product_name,
   'interest_min_bps',v.interest_min_bps,'interest_max_bps',v.interest_max_bps,'status',m.status,'evaluation',m.evaluation,
   'url',v.evidence->'eligibility'->>'url') ORDER BY m.product_id) AS matches
 FROM selected_users d JOIN matching_runs r USING(run_id) JOIN matches m USING(run_id,user_id)
 JOIN import_users u ON u.batch_id=r.batch_id AND u.user_id=m.user_id
 JOIN loan_products p USING(product_id) JOIN product_rule_versions v ON v.product_id=m.product_id AND v.version_hash=m.version_hash
 WHERE NOT EXISTS(SELECT 1 FROM notifications n WHERE n.run_id=m.run_id AND n.user_id=m.user_id)
 GROUP BY u.user_id,u.name ORDER BY u.user_id
) SELECT d.run_id,d.claim_token,c.sender,c.recipient,COALESCE((SELECT jsonb_agg(to_jsonb(p) ORDER BY p.user_id) FROM people p),'[]') AS people
FROM claimed d CROSS JOIN notification_settings c;
