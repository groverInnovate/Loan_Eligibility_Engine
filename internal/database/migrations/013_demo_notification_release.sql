CREATE FUNCTION release_latest_demo_notification() RETURNS jsonb LANGUAGE plpgsql AS $$
DECLARE config notification_settings%ROWTYPE; target_run text; target_id text; used integer;
BEGIN
    SELECT * INTO config FROM notification_settings FOR UPDATE;
    IF NOT config.enabled OR config.sender IS NULL OR config.recipient IS NULL THEN
        RETURN jsonb_build_object('result','Sending is not configured');
    END IF;
    SELECT run_id INTO target_run FROM matching_runs WHERE status='completed' ORDER BY created_at DESC,run_id DESC LIMIT 1;
    IF target_run IS NULL THEN RETURN jsonb_build_object('result','No completed run yet'); END IF;
    IF EXISTS(SELECT 1 FROM notifications WHERE run_id=target_run AND status<>'deferred') THEN
        RETURN jsonb_build_object('result','Already released for this run','run_id',target_run);
    END IF;
    SELECT count(*) INTO used FROM notifications WHERE status<>'deferred';
    IF used>=config.max_sends THEN
        RETURN jsonb_build_object('result','Demo email cap reached','cap',config.max_sends);
    END IF;
    SELECT notification_id INTO target_id FROM notifications
    WHERE run_id=target_run AND status='deferred'
      AND payload->>'to'=config.recipient AND payload->>'from'=config.sender
    ORDER BY user_id,notification_id LIMIT 1 FOR UPDATE;
    IF target_id IS NULL THEN
        RETURN jsonb_build_object('result','No prepared digest yet; wait for preparation, or check whether this run has matches','run_id',target_run);
    END IF;
    UPDATE notifications SET status='pending' WHERE notification_id=target_id;
    RETURN jsonb_build_object('result','One email released; the SES sender will pick it up automatically',
        'run_id',target_run,'notification_id',target_id,'recipient',config.recipient,'remaining_slots',config.max_sends-used-1);
END;
$$;
