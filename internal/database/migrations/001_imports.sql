CREATE TABLE import_batches (
    batch_id text PRIMARY KEY,
    status text NOT NULL DEFAULT 'processing'
        CHECK (status IN ('processing', 'ingested', 'failed')),
    accepted_rows integer NOT NULL DEFAULT 0 CHECK (accepted_rows >= 0),
    validated_rows integer NOT NULL DEFAULT 0 CHECK (validated_rows >= 0),
    error_summary text,
    error_record integer,
    error_field text,
    created_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    CHECK (
        (status = 'processing' AND accepted_rows = 0 AND finished_at IS NULL AND error_summary IS NULL)
        OR (status = 'ingested' AND accepted_rows > 0 AND accepted_rows = validated_rows
            AND finished_at IS NOT NULL AND error_summary IS NULL)
        OR (status = 'failed' AND accepted_rows = 0 AND finished_at IS NOT NULL AND error_summary IS NOT NULL)
    )
);

-- Batch-scoped snapshots: repeated emails are allowed and there is no global
-- user upsert. The leading batch_id in the PK also supports batch lookups.
CREATE TABLE import_users (
    batch_id text NOT NULL REFERENCES import_batches(batch_id),
    user_id text NOT NULL CHECK (btrim(user_id) <> ''),
    name text NOT NULL CHECK (btrim(name) <> ''),
    email text NOT NULL CHECK (btrim(email) <> ''),
    monthly_income_paise bigint NOT NULL CHECK (monthly_income_paise >= 0),
    credit_score integer NOT NULL CHECK (credit_score BETWEEN 300 AND 900),
    employment_status text NOT NULL
        CHECK (employment_status IN ('Salaried', 'Self-Employed', 'Business')),
    age integer NOT NULL CHECK (age BETWEEN 1 AND 120),
    PRIMARY KEY (batch_id, user_id)
);
