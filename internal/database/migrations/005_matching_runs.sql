CREATE TABLE matching_runs (
    run_id text PRIMARY KEY,
    batch_id text NOT NULL UNIQUE REFERENCES import_batches(batch_id),
    event_id text NOT NULL UNIQUE REFERENCES ingestion_receipts(event_id),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processing', 'completed', 'failed')),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE run_products (
    run_id text NOT NULL REFERENCES matching_runs(run_id),
    product_id text NOT NULL,
    version_hash text NOT NULL,
    PRIMARY KEY (run_id, product_id),
    FOREIGN KEY (product_id, version_hash) REFERENCES product_rule_versions(product_id, version_hash)
);

CREATE FUNCTION accept_matching_run(p_event_id text, p_batch_id text) RETURNS text
LANGUAGE plpgsql AS $$
DECLARE
    accepted_run text;
    products_added integer;
BEGIN
    -- Serialize deliveries for this batch before checking for an existing run.
    PERFORM 1 FROM import_batches b JOIN outbox_events e USING (batch_id)
    WHERE b.batch_id=p_batch_id AND b.status='ingested'
      AND e.event_id=p_event_id AND e.event_type='users.ingested'
    FOR UPDATE OF b;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;

    SELECT run_id INTO accepted_run FROM matching_runs WHERE batch_id=p_batch_id;
    IF FOUND THEN
        RETURN accepted_run;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM loan_products) THEN
        RETURN NULL;
    END IF;

    INSERT INTO ingestion_receipts (event_id, batch_id) VALUES (p_event_id, p_batch_id)
    ON CONFLICT (event_id) DO NOTHING;
    accepted_run := 'matching:' || p_batch_id;
    INSERT INTO matching_runs (run_id, batch_id, event_id)
    VALUES (accepted_run, p_batch_id, p_event_id);
    INSERT INTO run_products (run_id, product_id, version_hash)
    SELECT accepted_run, product_id, current_version_hash FROM loan_products;
    GET DIAGNOSTICS products_added = ROW_COUNT;
    IF products_added=0 THEN
        RAISE EXCEPTION 'No products available for matching';
    END IF;
    RETURN accepted_run;
END;
$$;
