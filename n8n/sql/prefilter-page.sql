WITH run AS MATERIALIZED (
    SELECT run_id,batch_id,evaluator_version FROM matching_runs WHERE run_id=$1
), fetched AS MATERIALIZED (
    SELECT u.user_id,u.age,u.credit_score,u.monthly_income_paise,u.employment_status
    FROM import_users u JOIN run r USING (batch_id)
    WHERE $2::text IS NULL OR u.user_id>$2
    ORDER BY u.user_id LIMIT ($3::integer + 1)
), page AS MATERIALIZED (
    SELECT * FROM fetched ORDER BY user_id LIMIT $3::integer
), products AS MATERIALIZED (
    SELECT v.product_id,v.version_hash,v.rules,v.evidence,
        CASE WHEN r.evaluator_version IS DISTINCT FROM 'deterministic-v1' THEN rp.interpretation END AS interpretation
    FROM run_products rp JOIN product_rule_versions v USING (product_id,version_hash) JOIN run r USING (run_id)
    WHERE rp.run_id=$1
), hard_rules AS MATERIALIZED (
    SELECT p.product_id,CASE WHEN r->>'field'='age_at_maturity' THEN 'age' ELSE r->>'field' END AS field,r->>'operator' AS operator,r->>'value' AS text_value,
        CASE WHEN jsonb_typeof(r->'value')='number' THEN (r->>'value')::numeric END AS value,
        CASE WHEN jsonb_typeof(r->'min')='number' THEN (r->>'min')::numeric END AS min,
        CASE WHEN jsonb_typeof(r->'max')='number' THEN (r->>'max')::numeric END AS max
    FROM products p CROSS JOIN LATERAL jsonb_array_elements(p.rules) r
    WHERE r->>'classification'='mandatory'
      AND NOT (r ?| ARRAY['condition','conflict','unresolved_mapping'])
      AND ((r->>'field' IN ('age','credit_score','employment_status')
            AND NOT (r ?| ARRAY['required_inputs','basis']))
        OR (r->>'field'='age_at_maturity' AND r->>'operator'='at_most'
            AND r->>'basis'='end_of_loan_tenure' AND jsonb_typeof(r->'value')='number'
            AND COALESCE(r->>'unit','years')='years'
            AND (NOT (r ? 'required_inputs') OR CASE WHEN jsonb_typeof(r->'required_inputs')='array'
                 THEN (r->'required_inputs') <@ '["age","requested_tenure_months"]'::jsonb ELSE false END)
            AND EXISTS(SELECT 1 FROM run WHERE evaluator_version IS NULL OR evaluator_version='deterministic-v4')))
      AND (r->>'field'<>'age' OR COALESCE(r->>'unit','years')='years')
      AND (r->>'field'<>'credit_score' OR r->>'unit' IS NULL)
), candidates AS MATERIALIZED (
    SELECT u.*,p.product_id,p.version_hash
    FROM page u CROSS JOIN products p
    WHERE NOT EXISTS (
        SELECT 1 FROM hard_rules r WHERE r.product_id=p.product_id
        AND CASE WHEN r.field='employment_status' THEN
            r.operator='equals' AND r.text_value='Salaried' AND u.employment_status<>'Salaried'
        ELSE CASE r.operator
            WHEN 'at_least' THEN (CASE r.field WHEN 'age' THEN u.age ELSE u.credit_score END)<r.value
            WHEN 'at_most' THEN (CASE r.field WHEN 'age' THEN u.age ELSE u.credit_score END)>r.value
            WHEN 'equals' THEN (CASE r.field WHEN 'age' THEN u.age ELSE u.credit_score END)<>r.value
            WHEN 'between' THEN r.min<=r.max AND
                ((CASE r.field WHEN 'age' THEN u.age ELSE u.credit_score END)<r.min OR
                 (CASE r.field WHEN 'age' THEN u.age ELSE u.credit_score END)>r.max)
        END END IS TRUE
    )
)
SELECT COALESCE((SELECT evaluator_version FROM run),'deterministic-v4') AS evaluator_version,
    $1::text AS run_id,EXISTS(SELECT 1 FROM run) AS run_found,
    (SELECT max(user_id) FROM page) AS next_cursor,
    (SELECT count(*)>$3::integer FROM fetched) AS has_more,
    (SELECT count(*)::integer FROM page) AS users_scanned,
    (SELECT count(*)::integer FROM products) AS product_count,
    (SELECT count(*) FROM page)*(SELECT count(*) FROM products) AS pairs_considered,
    (SELECT count(*)::integer FROM candidates) AS candidate_count,
    COALESCE((SELECT jsonb_agg(to_jsonb(c) ORDER BY c.user_id,c.product_id) FROM candidates c),'[]'::jsonb) AS candidates,
    COALESCE((SELECT jsonb_agg((to_jsonb(p)-'interpretation') || CASE WHEN p.interpretation IS NULL THEN '{}'::jsonb ELSE jsonb_build_object('interpretation',p.interpretation) END ORDER BY p.product_id) FROM products p),'[]'::jsonb) AS products;
