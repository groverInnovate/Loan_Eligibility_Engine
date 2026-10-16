ALTER TABLE outbox_events
    ADD COLUMN attempt_count integer NOT NULL DEFAULT 0,
    ADD COLUMN next_attempt_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN claim_token text,
    ADD COLUMN claimed_until timestamptz,
    ADD COLUMN last_error text;

CREATE TABLE ingestion_receipts (
    event_id text PRIMARY KEY REFERENCES outbox_events(event_id),
    batch_id text NOT NULL UNIQUE REFERENCES import_batches(batch_id),
    received_at timestamptz NOT NULL DEFAULT now()
);
