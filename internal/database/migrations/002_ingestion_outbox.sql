CREATE TABLE outbox_events (
    event_id text PRIMARY KEY,
    event_type text NOT NULL CHECK (event_type = 'users.ingested'),
    batch_id text NOT NULL REFERENCES import_batches(batch_id),
    created_at timestamptz NOT NULL DEFAULT now(),
    delivered_at timestamptz,
    UNIQUE (event_type, batch_id)
);

INSERT INTO outbox_events (event_id, event_type, batch_id)
SELECT 'users.ingested:' || batch_id, 'users.ingested', batch_id
FROM import_batches WHERE status = 'ingested';
