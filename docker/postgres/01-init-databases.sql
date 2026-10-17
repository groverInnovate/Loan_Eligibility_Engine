-- Runs once when the official PostgreSQL image initializes a fresh volume.
-- Read container variables without embedding credentials in this file.
\getenv app_password APP_DB_PASSWORD
\getenv n8n_password N8N_DB_PASSWORD

-- %L safely quotes password literals; gexec executes the generated statements.
SELECT format('CREATE ROLE clickpe_app LOGIN PASSWORD %L', :'app_password') \gexec
SELECT format('CREATE ROLE n8n_service LOGIN PASSWORD %L', :'n8n_password') \gexec

GRANT clickpe_app, n8n_service TO CURRENT_USER WITH SET TRUE;

CREATE DATABASE clickpe OWNER clickpe_app;
CREATE DATABASE n8n OWNER n8n_service;
REVOKE CONNECT, TEMPORARY ON DATABASE clickpe FROM PUBLIC;
REVOKE CONNECT, TEMPORARY ON DATABASE n8n FROM PUBLIC;
GRANT CONNECT, TEMPORARY ON DATABASE clickpe TO clickpe_app;
GRANT CONNECT, TEMPORARY ON DATABASE n8n TO n8n_service;
REVOKE clickpe_app, n8n_service FROM CURRENT_USER;

