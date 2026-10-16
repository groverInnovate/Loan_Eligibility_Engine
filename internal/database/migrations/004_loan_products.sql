CREATE TABLE loan_products (
    product_id text PRIMARY KEY,
    lender text NOT NULL,
    product_name text NOT NULL,
    employment_scope text NOT NULL,
    current_version_hash text NOT NULL,
    last_checked_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE product_rule_versions (
    product_id text NOT NULL REFERENCES loan_products(product_id),
    version_hash text NOT NULL,
    extractor_version text NOT NULL,
    interest_min_bps integer NOT NULL CHECK (interest_min_bps BETWEEN 0 AND 10000),
    interest_max_bps integer NOT NULL CHECK (interest_max_bps BETWEEN interest_min_bps AND 10000),
    rules jsonb NOT NULL CHECK (jsonb_typeof(rules) = 'array'),
    evidence jsonb NOT NULL CHECK (jsonb_typeof(evidence) = 'object'),
    retrieved_at timestamptz NOT NULL,
    PRIMARY KEY (product_id, version_hash)
);
