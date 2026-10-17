WITH uncertain AS (
 UPDATE notifications SET status='ambiguous',last_error='Send outcome unknown after interrupted execution'
 WHERE status='sending' AND claimed_until<now() RETURNING notification_id
), claimed AS (
 UPDATE notifications n SET status='sending',claim_token=gen_random_uuid()::text,
 claimed_until=now()+interval '2 minutes',attempt_count=attempt_count+1
 WHERE notification_id=(SELECT n.notification_id FROM notifications n CROSS JOIN notification_settings c
 WHERE n.status='pending' AND c.enabled AND n.payload->>'to'=c.recipient AND n.payload->>'from'=c.sender
 ORDER BY n.created_at,n.notification_id LIMIT 1 FOR UPDATE OF n SKIP LOCKED) RETURNING *
) SELECT n.*,c.recipient AS approved_recipient,c.sender AS approved_sender FROM claimed n CROSS JOIN notification_settings c;
