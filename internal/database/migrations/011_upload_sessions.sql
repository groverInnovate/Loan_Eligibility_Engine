CREATE TABLE upload_sessions (
    batch_id text PRIMARY KEY,
    token_hash text NOT NULL,
    file_name text NOT NULL,
    use_demo_assumptions boolean NOT NULL DEFAULT false,
    status text NOT NULL DEFAULT 'awaiting_upload' CHECK(status IN ('awaiting_upload','queued','processing','ingested','failed')),
    claim_token text,
    claimed_until timestamptz,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE matching_runs ADD COLUMN requested_demo_assumptions boolean;
ALTER FUNCTION accept_matching_run(text,text) RENAME TO accept_matching_run_v1;
CREATE FUNCTION accept_matching_run(p_event text,p_batch text) RETURNS text LANGUAGE plpgsql AS $$
DECLARE id text;
BEGIN
    id := accept_matching_run_v1(p_event,p_batch);
    UPDATE matching_runs SET requested_demo_assumptions=(SELECT use_demo_assumptions FROM upload_sessions WHERE batch_id=p_batch)
    WHERE run_id=id AND pages_saved=0 AND requested_demo_assumptions IS NULL;
    RETURN id;
END;
$$;
CREATE OR REPLACE FUNCTION claim_matching_page(p_run_id text DEFAULT NULL)
RETURNS TABLE(run_id text,claim_token text,after_user_id text,use_demo_assumptions boolean,page_size integer)
LANGUAGE sql AS $$
 UPDATE matching_runs r SET claim_token=gen_random_uuid()::text,claimed_until=clock_timestamp()+interval '60 seconds',status='processing'
 WHERE r.run_id=(SELECT m.run_id FROM matching_runs m WHERE m.status IN ('pending','processing') AND NOT m.pages_exhausted
 AND (p_run_id IS NULL OR m.run_id=p_run_id) AND (m.claimed_until IS NULL OR m.claimed_until<clock_timestamp())
 ORDER BY m.created_at,m.run_id FOR UPDATE SKIP LOCKED LIMIT 1)
 RETURNING r.run_id,r.claim_token,r.last_user_id,COALESCE(r.use_demo_assumptions,r.requested_demo_assumptions,false),250;
$$;
CREATE OR REPLACE FUNCTION save_evaluated_page(p_page jsonb,p_after text,p_size integer,p_claim text DEFAULT NULL)
RETURNS jsonb LANGUAGE plpgsql AS $$
DECLARE r matching_runs%ROWTYPE; result jsonb;
BEGIN
 SELECT * INTO r FROM matching_runs WHERE run_id=p_page->>'run_id' FOR UPDATE;
 IF FOUND THEN
  IF r.requested_demo_assumptions IS NOT NULL AND r.requested_demo_assumptions IS DISTINCT FROM (p_page->>'assumption_policy'='supplied_demo_dataset') THEN RAISE EXCEPTION 'Upload assumption setting conflicts'; END IF;
  IF p_claim IS NOT NULL AND (r.claim_token IS DISTINCT FROM p_claim OR r.claimed_until IS NULL OR r.claimed_until<=clock_timestamp()) THEN RAISE EXCEPTION 'Matching page claim expired or replaced'; END IF;
  IF p_claim IS NULL AND r.claimed_until>clock_timestamp() THEN RAISE EXCEPTION 'Matching run is claimed by a worker'; END IF;
 END IF;
 result := save_evaluated_page_v1(p_page,p_after,p_size);
 IF p_claim IS NOT NULL THEN UPDATE matching_runs SET claim_token=NULL,claimed_until=NULL,status='pending' WHERE run_id=r.run_id AND claim_token=p_claim; END IF;
 RETURN result;
END;
$$;
