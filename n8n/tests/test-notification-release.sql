BEGIN;
CREATE SCHEMA notification_release_test;
SET LOCAL search_path=notification_release_test,public;
CREATE TABLE notification_settings(singleton boolean,enabled boolean,sender text,recipient text,max_sends integer);
CREATE TABLE matching_runs(run_id text,status text,created_at timestamptz);
CREATE TABLE notifications(notification_id text,run_id text,user_id text,status text,payload jsonb);
\ir ../../internal/database/migrations/013_demo_notification_release.sql
DO $$
DECLARE result jsonb;
BEGIN
 INSERT INTO notification_settings VALUES(true,true,'sender','recipient',3);
 IF release_latest_demo_notification()->>'result'<>'No completed run yet' THEN RAISE EXCEPTION 'Empty runs'; END IF;
 INSERT INTO matching_runs VALUES('old','completed',now()-interval '1 day'),('latest','completed',now()),('pending','pending',now()+interval '1 day');
 INSERT INTO notifications VALUES('old-job','old','1','deferred','{"from":"sender","to":"recipient"}');
 result:=release_latest_demo_notification();
 IF result->>'run_id'<>'latest' OR result->>'result' NOT LIKE 'No prepared%' THEN RAISE EXCEPTION 'Must not release an old run'; END IF;
 INSERT INTO notifications VALUES('bad','latest','0','deferred','{"from":"sender","to":"other"}'),('one','latest','1','deferred','{"from":"sender","to":"recipient"}'),('two','latest','2','deferred','{"from":"sender","to":"recipient"}');
 result:=release_latest_demo_notification();
 IF result->>'notification_id'<>'one' OR (SELECT count(*) FROM notifications WHERE status='pending')<>1 THEN RAISE EXCEPTION 'Release exactly one approved target'; END IF;
 IF release_latest_demo_notification()->>'result'<>'Already released for this run' OR (SELECT count(*) FROM notifications WHERE status='pending')<>1 THEN RAISE EXCEPTION 'Retry duplicated release'; END IF;
 UPDATE notifications SET status='deferred';
 UPDATE notification_settings SET max_sends=0;
 IF release_latest_demo_notification()->>'result'<>'Demo email cap reached' THEN RAISE EXCEPTION 'Cap bypassed'; END IF;
 UPDATE notification_settings SET enabled=false;
 IF release_latest_demo_notification()->>'result'<>'Sending is not configured' THEN RAISE EXCEPTION 'Disabled sender bypassed'; END IF;
END $$;
ROLLBACK;
