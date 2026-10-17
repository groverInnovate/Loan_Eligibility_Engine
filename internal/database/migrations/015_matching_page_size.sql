CREATE OR REPLACE FUNCTION claim_matching_page(p_run_id text DEFAULT NULL)
RETURNS TABLE(run_id text,claim_token text,after_user_id text,use_demo_assumptions boolean,page_size integer)
LANGUAGE sql AS $$
    UPDATE matching_runs r SET claim_token=gen_random_uuid()::text,
        claimed_until=clock_timestamp()+interval '60 seconds',status='processing'
    WHERE r.run_id=(SELECT m.run_id FROM matching_runs m
        WHERE m.status IN ('pending','processing') AND NOT m.pages_exhausted
          AND (p_run_id IS NULL OR m.run_id=p_run_id)
          AND (m.claimed_until IS NULL OR m.claimed_until<clock_timestamp())
        ORDER BY m.created_at,m.run_id FOR UPDATE SKIP LOCKED LIMIT 1)
    RETURNING r.run_id,r.claim_token,r.last_user_id,
        COALESCE(r.use_demo_assumptions,r.requested_demo_assumptions,true),1000;
$$;
