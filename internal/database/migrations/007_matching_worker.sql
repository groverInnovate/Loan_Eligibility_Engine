ALTER TABLE matching_runs
    ADD COLUMN claim_token text,
    ADD COLUMN claimed_until timestamptz;

CREATE FUNCTION claim_matching_page(p_run_id text DEFAULT NULL)
RETURNS TABLE(run_id text, claim_token text, after_user_id text, use_demo_assumptions boolean, page_size integer)
LANGUAGE sql AS $$
    UPDATE matching_runs r SET claim_token=gen_random_uuid()::text,
        claimed_until=clock_timestamp()+interval '60 seconds',status='processing'
    WHERE r.run_id=(SELECT m.run_id FROM matching_runs m
        WHERE m.status IN ('pending','processing') AND NOT m.pages_exhausted
          AND (p_run_id IS NULL OR m.run_id=p_run_id)
          AND (m.claimed_until IS NULL OR m.claimed_until<clock_timestamp())
        ORDER BY m.created_at,m.run_id FOR UPDATE SKIP LOCKED LIMIT 1)
    RETURNING r.run_id,r.claim_token,r.last_user_id,COALESCE(r.use_demo_assumptions,false),250;
$$;

ALTER FUNCTION save_evaluated_page(jsonb,text,integer) RENAME TO save_evaluated_page_v1;

CREATE FUNCTION save_evaluated_page(p_page jsonb,p_after text,p_size integer,p_claim text DEFAULT NULL)
RETURNS jsonb LANGUAGE plpgsql AS $$
DECLARE
    r matching_runs%ROWTYPE;
    result jsonb;
BEGIN
    SELECT * INTO r FROM matching_runs WHERE run_id=p_page->>'run_id' FOR UPDATE;
    IF FOUND THEN
        IF p_claim IS NOT NULL AND (r.claim_token IS DISTINCT FROM p_claim OR r.claimed_until IS NULL OR r.claimed_until<=clock_timestamp()) THEN
            RAISE EXCEPTION 'Matching page claim expired or replaced';
        END IF;
        IF p_claim IS NULL AND r.claimed_until>clock_timestamp() THEN
            RAISE EXCEPTION 'Matching run is claimed by a worker';
        END IF;
    END IF;
    result := save_evaluated_page_v1(p_page,p_after,p_size);
    IF p_claim IS NOT NULL THEN
        UPDATE matching_runs SET claim_token=NULL,claimed_until=NULL,status='pending'
        WHERE run_id=r.run_id AND claim_token=p_claim;
    END IF;
    RETURN result;
END;
$$;
