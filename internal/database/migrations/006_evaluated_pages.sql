ALTER TABLE matching_runs
    ADD COLUMN use_demo_assumptions boolean,
    ADD COLUMN evaluator_version text,
    ADD COLUMN last_user_id text,
    ADD COLUMN pages_saved integer NOT NULL DEFAULT 0,
    ADD COLUMN pages_exhausted boolean NOT NULL DEFAULT false;

ALTER TABLE run_products ADD UNIQUE (run_id, product_id, version_hash);

CREATE TABLE matching_pages (
    run_id text NOT NULL REFERENCES matching_runs(run_id),
    page_number integer NOT NULL,
    after_user_id text,
    next_user_id text,
    page_size integer NOT NULL CHECK (page_size BETWEEN 1 AND 1000),
    users_scanned integer NOT NULL CHECK (users_scanned >= 0),
    candidate_count integer NOT NULL CHECK (candidate_count >= 0),
    has_more boolean NOT NULL,
    payload_hash text NOT NULL,
    saved_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (run_id, page_number),
    UNIQUE NULLS NOT DISTINCT (run_id, after_user_id)
);

CREATE TABLE match_evaluations (
    run_id text NOT NULL,
    page_number integer NOT NULL,
    user_id text NOT NULL,
    product_id text NOT NULL,
    version_hash text NOT NULL,
    evaluator_version text NOT NULL,
    status text NOT NULL CHECK (status IN ('failed','conditional_candidate','checked_rules_passed')),
    evaluation jsonb NOT NULL CHECK (jsonb_typeof(evaluation)='object'),
    PRIMARY KEY (run_id, user_id, product_id),
    FOREIGN KEY (run_id, page_number) REFERENCES matching_pages(run_id, page_number),
    FOREIGN KEY (run_id, product_id, version_hash) REFERENCES run_products(run_id, product_id, version_hash)
);

CREATE FUNCTION save_evaluated_page(p_page jsonb, p_after text, p_size integer) RETURNS jsonb
LANGUAGE plpgsql AS $$
DECLARE
    current_run matching_runs%ROWTYPE;
    old_page matching_pages%ROWTYPE;
    demo boolean;
    page_hash text := md5(p_page::text);
    expected_next text;
    expected_count integer;
    expected_more boolean;
    page_number integer;
BEGIN
    SELECT * INTO current_run FROM matching_runs WHERE run_id=p_page->>'run_id' FOR UPDATE;
    IF NOT FOUND THEN
        RETURN jsonb_build_object('saved',false,'reason','unknown_run');
    END IF;
    IF p_page->>'assumption_policy' NOT IN ('none','supplied_demo_dataset')
       OR p_page->>'assumption_policy' IS NULL OR nullif(p_page->>'evaluator_version','') IS NULL
       OR p_size IS NULL OR p_size NOT BETWEEN 1 AND 1000
       OR jsonb_typeof(p_page->'evaluations') IS DISTINCT FROM 'array'
       OR jsonb_typeof(p_page->'candidates') IS DISTINCT FROM 'array' THEN
        RAISE EXCEPTION 'Invalid evaluated page';
    END IF;
    demo := p_page->>'assumption_policy'='supplied_demo_dataset';
    IF current_run.use_demo_assumptions IS NOT NULL AND
       (current_run.use_demo_assumptions<>demo OR current_run.evaluator_version IS DISTINCT FROM p_page->>'evaluator_version') THEN
        RAISE EXCEPTION 'Run assumption setting or evaluator version conflicts';
    END IF;
    SELECT * INTO old_page FROM matching_pages
    WHERE run_id=current_run.run_id AND after_user_id IS NOT DISTINCT FROM p_after;
    IF FOUND THEN
        IF old_page.page_size<>p_size OR old_page.payload_hash<>page_hash THEN
            RAISE EXCEPTION 'Retry differs from saved page';
        END IF;
        RETURN jsonb_build_object('saved',true,'duplicate',true,'page_number',old_page.page_number);
    END IF;
    IF p_after IS DISTINCT FROM current_run.last_user_id THEN
        RAISE EXCEPTION 'Page does not follow run progress';
    END IF;
    WITH fetched AS MATERIALIZED (
        SELECT user_id FROM import_users WHERE batch_id=current_run.batch_id
        AND (p_after IS NULL OR user_id>p_after) ORDER BY user_id LIMIT p_size+1
    ), page AS (SELECT user_id FROM fetched ORDER BY user_id LIMIT p_size)
    SELECT (SELECT max(user_id) FROM page),(SELECT count(*) FROM page),
           (SELECT count(*)>p_size FROM fetched)
    INTO expected_next,expected_count,expected_more;
    IF (p_page->>'next_cursor') IS DISTINCT FROM expected_next
       OR (p_page->>'users_scanned')::integer IS DISTINCT FROM expected_count
       OR (p_page->>'has_more')::boolean IS DISTINCT FROM expected_more
       OR (p_page->>'candidate_count')::integer IS DISTINCT FROM jsonb_array_length(p_page->'evaluations')
       OR jsonb_array_length(p_page->'candidates')<>jsonb_array_length(p_page->'evaluations') THEN
        RAISE EXCEPTION 'Page boundary or evaluation count mismatch';
    END IF;
    IF EXISTS (
        (SELECT e->>'user_id',e->>'product_id',e->>'version_hash' FROM jsonb_array_elements(p_page->'evaluations') e
         EXCEPT SELECT c->>'user_id',c->>'product_id',c->>'version_hash' FROM jsonb_array_elements(p_page->'candidates') c)
        UNION ALL
        (SELECT c->>'user_id',c->>'product_id',c->>'version_hash' FROM jsonb_array_elements(p_page->'candidates') c
         EXCEPT SELECT e->>'user_id',e->>'product_id',e->>'version_hash' FROM jsonb_array_elements(p_page->'evaluations') e)
    ) OR EXISTS (
        SELECT 1 FROM jsonb_array_elements(p_page->'evaluations') e
        WHERE NOT EXISTS (SELECT 1 FROM import_users u WHERE u.batch_id=current_run.batch_id
            AND u.user_id=e->>'user_id' AND (p_after IS NULL OR u.user_id>p_after) AND u.user_id<=expected_next)
    ) THEN
        RAISE EXCEPTION 'Evaluations do not match page candidates';
    END IF;
    IF current_run.pages_exhausted THEN
        RETURN jsonb_build_object('saved',false,'reason','already_exhausted');
    END IF;
    page_number := current_run.pages_saved+1;
    INSERT INTO matching_pages VALUES (current_run.run_id,page_number,p_after,expected_next,p_size,
        expected_count,jsonb_array_length(p_page->'evaluations'),expected_more,page_hash,now());
    INSERT INTO match_evaluations (run_id,page_number,user_id,product_id,version_hash,evaluator_version,status,evaluation)
    SELECT current_run.run_id,page_number,e->>'user_id',e->>'product_id',e->>'version_hash',
        p_page->>'evaluator_version',e->>'status',e FROM jsonb_array_elements(p_page->'evaluations') e;
    UPDATE matching_runs SET use_demo_assumptions=demo,evaluator_version=p_page->>'evaluator_version',
        last_user_id=COALESCE(expected_next,last_user_id),pages_saved=page_number,pages_exhausted=NOT expected_more
    WHERE run_id=current_run.run_id;
    RETURN jsonb_build_object('saved',true,'duplicate',false,'page_number',page_number);
END;
$$;
