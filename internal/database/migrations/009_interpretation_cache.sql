CREATE TABLE interpretation_cache (
    product_id text NOT NULL,
    version_hash text NOT NULL,
    model text NOT NULL,
    prompt_version text NOT NULL,
    schema_version text NOT NULL,
    status text NOT NULL CHECK (status IN ('processing','validated','review_required','failed')),
    claim_token text NOT NULL,
    claimed_until timestamptz NOT NULL,
    attempt_count integer NOT NULL DEFAULT 1,
    result jsonb,
    usage jsonb,
    last_error text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(product_id,version_hash,model,prompt_version,schema_version),
    FOREIGN KEY(product_id,version_hash) REFERENCES product_rule_versions(product_id,version_hash)
);
