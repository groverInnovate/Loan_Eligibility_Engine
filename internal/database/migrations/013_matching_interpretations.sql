ALTER TABLE run_products ADD COLUMN interpretation jsonb;

CREATE FUNCTION snapshot_product_interpretation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    SELECT jsonb_build_object('model',model,'prompt_version',prompt_version,
        'schema_version',schema_version,'result',result)
    INTO NEW.interpretation FROM interpretation_cache
    WHERE product_id=NEW.product_id AND version_hash=NEW.version_hash
      AND status='validated' AND model='openai/gpt-4.1-mini'
      AND prompt_version='source-v1' AND schema_version='interpretation-v1';
    RETURN NEW;
END;
$$;

CREATE TRIGGER snapshot_product_interpretation BEFORE INSERT ON run_products
FOR EACH ROW EXECUTE FUNCTION snapshot_product_interpretation();
