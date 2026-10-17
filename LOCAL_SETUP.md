# Local PostgreSQL and n8n

The development services, Go CSV validator, application migration, and local
transactional importer are implemented. AWS emulation, lender workflows, and SES
sending are not implemented yet.

## Start

From this directory, with Docker Desktop running:

```sh
python3 scripts/setup-local.py
docker compose up -d --wait --wait-timeout 180
docker compose ps
```

The setup script creates `.env` once with four independently generated secrets and
owner-only file permissions. If `.env` already exists, it refuses to overwrite it.
On this Mac it has already been run; do not run it again unless setting up a new copy.
`.env.example` lists the configuration keys without actual credentials.

Open <http://localhost:5678> and complete n8n's initial owner-account setup yourself.
That account is separate from PostgreSQL users. We deliberately started a fresh
PostgreSQL-backed n8n instance because the original instance had no workflows.

## Services and connections

| Consumer | Host | Port | Database | User | Password source |
|---|---|---|---|---|---|
| Go process/psql on Mac | `127.0.0.1` | 5432 | `clickpe` | `clickpe_app` | `.env`: `APP_DB_PASSWORD` |
| n8n Postgres workflow credential | `postgres` | 5432 | `clickpe` | `clickpe_app` | Same application password |
| n8n internal persistence | `postgres` | 5432 | `n8n` | `n8n_service` | Automatically configured by Compose |

Inside a container, `localhost` refers to that container. Compose's service name
`postgres` resolves to the database container through its private project network.

The application and n8n have separate databases and non-superuser owner roles;
each role is denied connection to the other's database. This isolates application
tables from n8n's internal tables. The application role is intentionally a local
database owner so later schema migrations can run; finer migration/runtime roles
can be introduced in the database microtask. Do not use the `postgres` superuser
as the application's credential.

Ports 5432 and 5678 are published only on `127.0.0.1`. These are local HTTP/database
connections, not the eventual AWS/TLS deployment configuration.

## What the files do

- `docker-compose.yml`: pins PostgreSQL `17.11-alpine` and n8n `2.43.7`; defines
  readiness checks, network, restart behavior, named volumes, and configuration.
- `docker/postgres/01-init-databases.sql`: reads secrets from the container
  environment, creates roles/databases, and applies cross-database restrictions.
  PostgreSQL runs it only when initializing an empty data volume.
- `scripts/setup-local.py`: generates local credentials without printing them or
  overwriting an existing `.env`.
- `.env.example`: documents required settings; safe to commit.
- `.env`: actual local secrets; not safe to commit.
- `.gitignore`: excludes `.env`, other local environment files, backups, and temp
  files while retaining `.env.example`.

`N8N_ENCRYPTION_KEY` is stable and is used to encrypt saved n8n credentials. Retain
the `.env` file with your backups. Changing database passwords in `.env` alone does
not update roles in an already initialized database: password rotation must update
both PostgreSQL and the consuming configuration. Likewise, never replace the
encryption key after saving n8n credentials without a planned migration.

The n8n health check uses its bundled Node runtime, so no curl installation is
required inside that container. PostgreSQL readiness gates n8n startup; login checks
below separately prove credentials work. n8n execution history is pruned after seven
days to bound local storage. Telemetry/version notifications are disabled locally.

## Check

```sh
docker compose config --quiet
docker compose ps
curl --fail http://localhost:5678/healthz/readiness
docker compose exec -T postgres sh -c 'PGPASSWORD="$APP_DB_PASSWORD" psql -h 127.0.0.1 -U clickpe_app -d clickpe -c "SELECT current_database(), current_user;"'
```

Do not share the output of `docker compose config` without `--quiet`: resolved
configuration contains credentials. Application workflows and credentials still
need to be created in later microtasks; service health does not verify them.

## Run migrations and local imports

With PostgreSQL healthy, run from the project root:

```sh
python3 scripts/local-go.py run ./cmd/clickpe migrate
python3 scripts/local-go.py run ./cmd/clickpe import demo-valid internal/ingestion/testdata/valid.csv
python3 scripts/local-go.py run ./cmd/clickpe import demo-invalid internal/ingestion/testdata/invalid.csv
python3 scripts/local-go.py test ./internal/... ./cmd/... -count=1 -v
```

The invalid fixture intentionally exits nonzero, records a failed batch, and saves
zero profiles. Reusing a batch ID returns its saved result without another import;
use a new ID for a different upload. The helper reads only the application credential from `.env` and
passes a private DATABASE_URL to the Go process. It uses cached Go dependencies
when the offline pack is present; a fresh checkout needs dependency downloads.
Local PostgreSQL uses loopback without TLS; this is not a cloud connection policy.

See `internal/database/README.md` for migrations and `internal/ingestion/README.md`
for the transaction walkthrough, input contract, tests, and current recovery limits.

## Stop, restart, and persistence

```sh
docker compose stop
docker compose start --wait
# Or recreate containers while keeping data:
docker compose down
docker compose up -d --wait --wait-timeout 180
```

The named volumes `clickpe-local_postgres_data` and `clickpe-local_n8n_data` survive
normal stop/down operations. PostgreSQL contains the application and n8n databases;
the n8n volume preserves additional files. These volumes provide persistence, not
a backup. `docker compose down -v` deletes this project's volumes and their data;
it is not the normal shutdown command.

## Original standalone n8n: rollback

The previous container `epic_lamport` is stopped, not deleted. Its original volume
`n8ndata` is untouched and is not used by this new stack. To temporarily return to it:

```sh
docker compose stop n8n
docker start epic_lamport
```

To return to the project stack:

```sh
docker stop epic_lamport
docker compose up -d --wait --wait-timeout 180
```

The two installations have separate databases/accounts. Changes in one will not
appear in the other. Only one can bind local port 5678 at a time.

## Verification performed

See PROJECT_DECISIONS.md for the recorded microtask results. Initial startup exposed
a bind-mounted shell-script execution permission issue; initialization was changed
to a SQL-only hook and verified again against fresh project volumes. The original
n8n volume was never deleted or migrated.

## Upload UI

Run `python3 scripts/local-go.py run ./cmd/clickpe serve`, then open http://127.0.0.1:8080. Keep the relay and n8n running. Uploads are capped at 16 MiB, saved under ignored `tmp/uploads`, and processed asynchronously. The demo assumptions checkbox is explicit and frozen for its matching run. This is the local storage adapter; cloud uploads will go directly to S3.
