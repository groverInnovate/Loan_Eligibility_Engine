CREATE TABLE notification_settings (
    singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
    sender text,
    recipient text,
    enabled boolean NOT NULL DEFAULT false,
    max_sends integer NOT NULL DEFAULT 2 CHECK(max_sends BETWEEN 0 AND 5)
);
INSERT INTO notification_settings(singleton) VALUES(true);
ALTER TABLE notification_dispatches ADD COLUMN claim_token text,ADD COLUMN claimed_until timestamptz;
CREATE TABLE notifications (
    notification_id text PRIMARY KEY,
    run_id text NOT NULL REFERENCES matching_runs(run_id),
    user_id text NOT NULL,
    status text NOT NULL DEFAULT 'deferred' CHECK(status IN ('deferred','pending','sending','accepted','ambiguous','failed')),
    payload jsonb NOT NULL,
    claim_token text,
    claimed_until timestamptz,
    attempt_count integer NOT NULL DEFAULT 0,
    message_id text,
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now(),
    accepted_at timestamptz,
    UNIQUE(run_id,user_id)
);
CREATE TABLE notification_items (
    match_id text PRIMARY KEY REFERENCES matches(match_id),
    notification_id text NOT NULL REFERENCES notifications(notification_id)
);
CREATE FUNCTION save_notification_page(p_run text,p_claim text,p_jobs jsonb) RETURNS integer
LANGUAGE plpgsql AS $$
DECLARE d notification_dispatches%ROWTYPE; config notification_settings%ROWTYPE; added integer;
BEGIN
    SELECT * INTO d FROM notification_dispatches WHERE run_id=p_run FOR UPDATE;
    IF NOT FOUND OR d.claim_token IS DISTINCT FROM p_claim OR d.claimed_until<=clock_timestamp() THEN RAISE EXCEPTION 'Notification preparation claim expired'; END IF;
    SELECT * INTO config FROM notification_settings;
    IF EXISTS(SELECT 1 FROM jsonb_array_elements(p_jobs) j WHERE
        j->'payload'->>'from' IS DISTINCT FROM config.sender OR j->'payload'->>'to' IS DISTINCT FROM config.recipient
        OR NOT EXISTS(SELECT 1 FROM matches m WHERE m.run_id=p_run AND m.user_id=j->>'user_id')) THEN
        RAISE EXCEPTION 'Unapproved notification target or user';
    END IF;
    INSERT INTO notifications(notification_id,run_id,user_id,payload)
    SELECT md5(jsonb_build_array(p_run,j->>'user_id')::text),p_run,j->>'user_id',j->'payload'
    FROM jsonb_array_elements(p_jobs) j ON CONFLICT(run_id,user_id) DO NOTHING;
    GET DIAGNOSTICS added = ROW_COUNT;
    INSERT INTO notification_items(match_id,notification_id)
    SELECT m.match_id,n.notification_id FROM matches m JOIN notifications n USING(run_id,user_id)
    WHERE m.run_id=p_run ON CONFLICT(match_id) DO NOTHING;
    UPDATE notification_dispatches SET claim_token=NULL,claimed_until=NULL,
        prepared_at=CASE WHEN NOT EXISTS(SELECT 1 FROM matches m WHERE m.run_id=p_run AND NOT EXISTS(SELECT 1 FROM notification_items i WHERE i.match_id=m.match_id)) THEN now() ELSE NULL END
    WHERE run_id=p_run;
    RETURN added;
END;
$$;
CREATE FUNCTION release_notifications(p_count integer) RETURNS integer LANGUAGE plpgsql AS $$
DECLARE config notification_settings%ROWTYPE; used integer; released integer;
BEGIN
    SELECT * INTO config FROM notification_settings FOR UPDATE;
    IF NOT config.enabled OR config.sender IS NULL OR config.recipient IS NULL THEN RAISE EXCEPTION 'SES sending is not configured and enabled'; END IF;
    IF p_count NOT BETWEEN 1 AND 5 THEN RAISE EXCEPTION 'Release count must be 1 to 5'; END IF;
    SELECT count(*) INTO used FROM notifications WHERE status<>'deferred';
    UPDATE notifications SET status='pending' WHERE notification_id IN
      (SELECT notification_id FROM notifications WHERE status='deferred' AND payload->>'to'=config.recipient AND payload->>'from'=config.sender
       ORDER BY created_at,notification_id LIMIT LEAST(p_count,GREATEST(config.max_sends-used,0)) FOR UPDATE SKIP LOCKED);
    GET DIAGNOSTICS released=ROW_COUNT;
    RETURN released;
END;
$$;
