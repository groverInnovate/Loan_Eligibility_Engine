ALTER TABLE matching_runs ADD COLUMN finished_at timestamptz,
    ADD COLUMN metrics jsonb NOT NULL DEFAULT '{}'::jsonb;

CREATE TABLE matches (
    match_id text NOT NULL UNIQUE,
    run_id text NOT NULL,
    user_id text NOT NULL,
    product_id text NOT NULL,
    version_hash text NOT NULL,
    status text NOT NULL CHECK (status IN ('conditional_candidate','checked_rules_passed')),
    evaluation jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (run_id,user_id,product_id),
    FOREIGN KEY (run_id,user_id,product_id) REFERENCES match_evaluations(run_id,user_id,product_id),
    FOREIGN KEY (run_id,product_id,version_hash) REFERENCES run_products(run_id,product_id,version_hash)
);

CREATE TABLE notification_dispatches (
    run_id text PRIMARY KEY REFERENCES matching_runs(run_id),
    created_at timestamptz NOT NULL DEFAULT now(),
    prepared_at timestamptz
);

CREATE FUNCTION finalize_matching_run(p_run_id text) RETURNS jsonb
LANGUAGE plpgsql AS $$
DECLARE
    r matching_runs%ROWTYPE;
    users_scanned bigint;
    products bigint;
    added integer;
    counts jsonb;
BEGIN
    SELECT * INTO r FROM matching_runs WHERE run_id=p_run_id FOR UPDATE;
    IF NOT FOUND THEN RETURN jsonb_build_object('finalized',false,'reason','unknown_run'); END IF;
    IF r.status='completed' THEN RETURN jsonb_build_object('finalized',true,'duplicate',true,'matches_added',0); END IF;
    IF NOT r.pages_exhausted OR r.claimed_until>clock_timestamp() THEN
        RETURN jsonb_build_object('finalized',false,'reason','pages_remaining');
    END IF;
    SELECT COALESCE(sum(p.users_scanned),0) INTO users_scanned FROM matching_pages p WHERE p.run_id=p_run_id;
    IF users_scanned<>(SELECT accepted_rows FROM import_batches WHERE batch_id=r.batch_id) THEN
        RAISE EXCEPTION 'Incomplete matching checkpoints';
    END IF;
    SELECT count(*) INTO products FROM run_products WHERE run_id=p_run_id;
    INSERT INTO matches (match_id,run_id,user_id,product_id,version_hash,status,evaluation)
    SELECT md5(jsonb_build_array(e.run_id,e.user_id,e.product_id)::text),e.run_id,e.user_id,e.product_id,e.version_hash,e.status,e.evaluation
    FROM match_evaluations e WHERE e.run_id=p_run_id AND e.status IN ('conditional_candidate','checked_rules_passed')
    ON CONFLICT (run_id,user_id,product_id) DO NOTHING;
    GET DIAGNOSTICS added = ROW_COUNT;
    SELECT jsonb_build_object('users_scanned',users_scanned,'products',products,'pairs_considered',users_scanned*products,
        'sql_survivors',(SELECT COALESCE(sum(candidate_count),0) FROM matching_pages WHERE run_id=p_run_id),
        'failed',count(*) FILTER (WHERE status='failed'),
        'conditional',count(*) FILTER (WHERE status='conditional_candidate'),
        'checked_rules_passed',count(*) FILTER (WHERE status='checked_rules_passed'))
    INTO counts FROM match_evaluations WHERE run_id=p_run_id;
    INSERT INTO notification_dispatches (run_id) VALUES (p_run_id) ON CONFLICT DO NOTHING;
    UPDATE matching_runs SET status='completed',finished_at=now(),metrics=counts WHERE run_id=p_run_id;
    RETURN jsonb_build_object('finalized',true,'duplicate',false,'matches_added',added,'metrics',counts);
END;
$$;
