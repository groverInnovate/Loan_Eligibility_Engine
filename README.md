# Loan Eligibility Engine

Go + PostgreSQL + self-hosted n8n. Upload a CSV, discover personal-loan criteria from ICICI Bank, HDFC Bank and Bajaj Finance, and inspect potential matches with explicit missing facts and source conflicts. Notifications go only to a configured developer-controlled inbox.

The complete local pipeline runs. AWS Lambda adapters and `serverless.yml` are included and locally tested/built; the AWS stack has **not** been deployed. SES and Vercel AI Gateway have been exercised live. This is indicative matching against published criteria, not credit underwriting or lender approval.

```mermaid
flowchart LR
    UI[Upload UI] --> API[Go session/status API]
    API --> S3[Private immutable upload]
    S3 --> Q[SQS + DLQ]
    Q --> Go[Streaming Go importer]
    Go --> DB[(PostgreSQL)]
    DB --> Relay[Transactional outbox relay]
    Relay --> Hook[n8n receipt + product snapshot]
    Hook --> SQL[SQL definite-failure filter]
    SQL --> Rules[n8n deterministic evaluation]
    Rules --> Save[Atomic page results + cursor]
    Save --> Matches[Matches + notification intent]
    Matches --> Digest[n8n frozen controlled digest]
    Digest --> SES[n8n AWS SES node]
    Schedule[Daily n8n discovery] --> Sources[Three official lender sources]
    Sources --> DB
    Sources --> LLM[Cached constrained LLM interpretation]
    LLM --> DB
```

Locally, filesystem storage and a durable database queue replace S3/SQS. Upload and import are separate operations; closing the browser does not interrupt the worker. The cloud browser uploads directly to S3, so CSV bytes never pass through API Gateway.

## Repository layout

```text
cmd/                  Go entry points: local CLI/server and AWS Lambdas
internal/
  app/                Upload API, background importer and embedded UI
  cloud/              AWS storage and event adapters
  database/           Migration runner, SQL migrations and database tests
  ingestion/          CSV validation, transactional imports and event handlers
  relay/              Outbox delivery to n8n
n8n/
  src/                JavaScript used by workflow Code nodes
  sql/                Workflow SQL queries
  workflows/          Importable n8n workflow exports
  tests/              Workflow tests and archived HTML fixtures
scripts/              Setup, workflow import, test and build commands
docker/               PostgreSQL database initialization
```

Root configuration includes the Go module, local/cloud Compose files, Lambda deployment configuration and `.env.example`. Tests stay beside Go packages; workflow tests live under `n8n/tests/`. Workflow exports embed their Code/SQL nodes; update the corresponding source files together with exports. Discovery and eligibility tests check the extractor, evaluator and pre-filter copies they exercise.

## Run locally

Prerequisites: Go 1.27+, Python 3, Docker Desktop/Engine with Compose, Git. Default ports: PostgreSQL 5432, n8n 5678, UI/API 8080. These are loopback-only.

```sh
python3 scripts/setup-local.py
docker compose up -d --wait --wait-timeout 180
# Open http://localhost:5678 and create the n8n owner account before continuing.
python3 scripts/local-go.py run ./cmd/clickpe migrate
python3 scripts/setup-n8n.py
python3 scripts/run-discovery.py clickpeIciciDiscovery
python3 scripts/run-discovery.py clickpeBajajDiscovery
python3 scripts/run-discovery.py clickpeHdfcDiscovery
```

The setup command creates a private `.env` once and refuses to overwrite it. Compose initializes separate application (`clickpe`) and n8n databases with separate roles. Go connects through `127.0.0.1:5432`; workflow credentials connect through the Compose service `postgres`. Keep `N8N_ENCRYPTION_KEY` stable because it encrypts saved n8n credentials. Setup imports and publishes workflows, then briefly restarts n8n.

In separate terminals:

```sh
python3 scripts/local-go.py run ./cmd/clickpe relay
python3 scripts/local-go.py run ./cmd/clickpe serve
```

Open http://127.0.0.1:8080 and http://localhost:5678. Use `internal/ingestion/testdata/valid.csv` for a small synthetic import. The supplied 10,000-profile assignment CSV is intentionally excluded from Git. Exact header:

```csv
user_id,name,email,monthly_income,credit_score,employment_status,age
```

Uploads are capped at 16 MiB. One invalid row rolls back all profiles and the outbox event; a sanitized failure summary remains. Existing batch IDs reuse their durable outcome. A corrected file needs a new upload/batch. Files stay under ignored `tmp/`. This browser saves run references and their private access capabilities in local storage. Refresh opens a clean upload screen; Previous runs lets you explicitly inspect a saved run and its current status. Results remain in PostgreSQL. History is browser-specific; clearing browser storage loses access references, not database records.

New runs always assume Indian nationality and net monthly INR income. These configured dataset assumptions are recorded with the relevant checks and frozen per run; there is no UI toggle. Explicit contradictory facts are not overwritten. Missing employer class, work tenure, loan term and other facts remain unknown.

Stop services with `docker compose stop`; restart with `docker compose start --wait`. Named volumes preserve PostgreSQL and n8n data. `docker compose down -v` deletes those volumes. Migrations apply embedded, numbered SQL files transactionally and record checksums; add a new migration rather than editing an applied file.

## Workflows and evidence

Import/publish scripts keep the JSON exports in `n8n/workflows/` synchronized with local n8n. Credentials are imported privately and encrypted with `N8N_ENCRYPTION_KEY`; never export decrypted credentials into Git.

| Workflow | Trigger | Responsibility |
|---|---|---|
| ICICI / Bajaj / HDFC discovery | Daily 09:00 / 09:15 / 09:30 IST; manual | Fetch pages, validate required sections, preserve evidence, version rules |
| Ingestion receipt | Authenticated webhook | Deduplicate event and snapshot current product versions |
| Matching worker | Every 5 seconds; manual | Claim one 1,000-user page, filter, evaluate, atomically save results/progress, finalize |
| SQL pre-filter page | Manual | Inspect/evaluate a bounded page |
| Source interpretation | Every 10 minutes; manual | Interpret changed qualitative source rules once per cache key |
| Prepare notification digests | Every 5 seconds; manual | Freeze one digest per run/profile and unique match membership |
| Send notifications | Every 5 seconds; manual | Send explicitly released controlled jobs through the SES node |

Discovery uses source-specific HTTP/HTML extraction, not a universal scraper. Product/version keys and hashes make repeat runs idempotent. Missing sections fail validation rather than replacing a good version with incomplete rules. HDFC uses all three inspected pages and preserves its conflicting income thresholds. Bajaj's upper age applies at maturity, requiring a requested term; employment mapping remains conditional. ICICI's preferred credit score is not a mandatory exclusion. Source URLs and excerpts are retained with product versions; archived HTML fixtures are in `n8n/tests/fixtures/`.

## Matching and optimization

- SQL removes only definite failures from mandatory, applicable, known rules. Unknown, preferred, conditional and conflicting criteria survive.
- The UI pages through every stored match, 20 at a time, using the indexed `(run_id,user_id,product_id)` order and Previous/Next controls.
- Results separate passed checks, missing applicant facts, source conflicts/conditions, preferences and explicitly unpublished criteria. An unpublished cutoff does not become a missing applicant fact.
- n8n evaluates surviving pairs deterministically as `failed`, `conditional_candidate`, or `checked_rules_passed`, preserving reasons and outstanding requirements.
- Each run freezes product versions. Each saved page freezes its assumption setting, evaluations, and cursor in one transaction. Replays do not duplicate results; stale worker claims cannot overwrite newer progress.
- The worker retains one bounded page, not the entire batch. Row locks with `SKIP LOCKED`, expiring claims and committed cursors allow recovery. Finalization atomically saves matches, metrics and one notification dispatch.
- The LLM sees only selected lender evidence. Cache key: product/version/model/prompt/schema. Classification and exact evidence quotes are validated; conflicts stay unresolved. Unsafe output requires review; API failure does not alter eligibility. Each new run snapshots the available validated interpretation for its product versions. Matching attaches evidence-checked explanations and model/prompt/schema provenance to the relevant checks; the UI and digests distinguish missing facts from source issues. Cache changes do not alter an existing run. Missing or rejected interpretations use deterministic explanations. Interpretations never overwrite thresholds, resolve genuine conflicts or invent applicant facts. Existing runs retain their original evaluator/results; upload a new batch to use the new result model.
- No per-user or per-pair model calls. Default model: `openai/gpt-4.1-mini`; maximum 1,200 output tokens and three attempts per version. Actual costs depend on the provider; free-tier eligibility can change.

The schema includes `import_batches`, `import_users`, `outbox_events`, `ingestion_receipts`, `loan_products`, `product_rule_versions`, `matching_runs`, `run_products`, `matching_pages`, `match_evaluations`, `matches`, `interpretation_cache`, `notification_dispatches`, `notifications`, `notification_items`, `notification_settings`, and `upload_sessions`. Profiles and results are batch/run scoped. Cross-batch person deduplication is intentionally deferred.

## Gateway and SES configuration

Add `AI_GATEWAY_API_KEY` privately to ignored `.env`, then rerun `python3 scripts/setup-n8n.py`. It is a Vercel AI Gateway key; the model is chosen in the workflow request. Without a key, source interpretation imports but remains unpublished.

For SES, verify sender and controlled-recipient identities in the same AWS region. Sandbox sending works with verified identities. Set `AWS_REGION`, `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, optional `AWS_SESSION_TOKEN`, `SES_FROM_EMAIL`, `SES_TEST_RECIPIENT`, and `SES_ENABLED=true` in `.env`; rerun `scripts/configure-ses.py` and `scripts/setup-n8n.py`. The AWS n8n credential uses IAM authentication and the configured region. Grant only `ses:SendEmail` for the sender identity, with sender/recipient conditions. The live local test uses a restricted dedicated IAM user, not the deployment principal.

Preparation creates **deferred** jobs. Sending requires explicit release with `SELECT release_notifications(1)` using the application database connection. The global test cap defaults to two released jobs. No workflow sends to CSV email addresses. A unique notification item prevents a match being added twice within its run. A timeout after SES might have accepted a message is marked `ambiguous` for inspection, not blindly retried; exactly-once email delivery is not promised. SES acceptance and mailbox delivery are different facts. Gmail may classify a Gmail-address sender via SES as spam; a verified sending domain with DKIM/DMARC is the production path.

## Verified local run (17 October 2026)

The supplied 10,000-profile CSV completed across 40 pages. Of 30,000 possible pairs, SQL retained 16,778 (44.1% pruned). All retained pairs were conditional; no missing requirements were silently passed. Replaying delivery retained exactly 10,000 profiles, one ingestion event and one run. An invalid browser upload produced zero profiles/events. Three live lender interpretations validated on their first attempt and a repeat hit the cache; Gateway-reported total cost was $0.0016452. One controlled digest was accepted by SES and visibly received in Gmail. These are local demonstration results, not production throughput benchmarks.

## Tests

```sh
python3 scripts/local-go.py test ./cmd/... ./internal/...
python3 scripts/local-go.py vet ./cmd/... ./internal/...
python3 scripts/test-discovery.py icici
python3 scripts/test-discovery.py bajaj
python3 scripts/test-discovery.py hdfc
python3 scripts/test-eligibility.py
python3 scripts/build-lambda.py
```

Go integration tests use `TEST_DATABASE_URL` from the private environment and isolated schemas. Do not run `go test ./...` against the ignored offline module cache. Tests cover late-row rollback, import replay/concurrency/recovery, outbox delivery retries, discovery repeats/missing sections/conflicts, SQL/evaluator boundaries and consistency, snapshots, claims, page retries/rollback, finalization, LLM validation/cache, notification membership/caps/ambiguity, API capabilities, upload recovery, signed S3 immutability, version conflicts and SQS partial failures. No fixture test sends email or makes paid model requests.

## AWS deployment

The demo is deployed in `ap-southeast-2`: [open the application](https://x3g7hy5znj.execute-api.ap-southeast-2.amazonaws.com/). The cloud run imported 10,000 profiles and saved 16,778 potential matches from 30,000 pairs across 10 pages. Live discovery, cached interpretations, duplicate SQS delivery, invalid-file rollback, immutable S3 uploads, and one received SES digest were verified. n8n remains private; the current SSH tunnel exposes its editor at `http://localhost:15678` with the existing n8n login.

Deployment incurs AWS charges for RDS, EC2/EBS, public IPv4, API requests and storage. `serverless.yml` provisions a VPC, two private subnets, public n8n host subnet, S3 gateway endpoint, private encrypted single-AZ RDS, S3 versioning/private bucket, SQS/DLQ, Go API/import Lambdas and an EC2 host. It deliberately has no NAT Gateway. Single EC2/RDS instances are a demo availability tradeoff.

For a smaller deployment, the UI is served through the same HTTP API Lambda, replacing the earlier proposed CloudFront frontend. Core processing remains in n8n. The ingestion queue permits two concurrent workers; the HTTP API is throttled to two requests/second with a burst of five. Function reservations are omitted because this account has only ten regional Lambda concurrency slots. S3 PUT URLs expire after ten minutes and sign `If-None-Match: *`; events must identify a version, which is bound to the upload session before import. Version conflicts go to queue retry/DLQ for inspection.

1. Use a separate deployment identity with appropriate infrastructure permissions. The local SES-only key cannot deploy. Set a budget/alert, choose an existing EC2 SSH key pair, and obtain your public IPv4 `/32`.
2. Build with `python3 scripts/build-lambda.py`. Archives and the official RDS CA bundle are under ignored `tmp/`. Go Lambda uses ARM64 `provided.al2023`; database TLS verifies the RDS hostname and CA.
3. Use Serverless Framework 3.40 (`npx serverless@3`) with deployment AWS credentials. Supply private environment variables `RDS_MASTER_PASSWORD`, `APP_DB_PASSWORD`, `DEVELOPER_CIDR`, `SSH_KEY_NAME` to the deployment process. Passwords must be 24–64 alphanumeric characters. They are CloudFormation `NoEcho` parameters; do not commit environment/parameter files or `.serverless/`. Production should replace password parameters with managed secret rotation.
4. Review `npx serverless@3 package --stage demo --region ap-southeast-2`. For a fresh stack, first create its artifact-bucket stack with `aws cloudformation create-stack --stack-name clickpe-loan-engine-demo --template-body file://.serverless/cloudformation-template-create-stack.json` and wait for completion. Then run `npx serverless@3 deploy --package .serverless --stage demo --region ap-southeast-2`. This separates the initial bucket template from the full template's required database parameters. The stack outputs the RDS host, EC2 IP, bucket and HTTPS API.
5. SSH to the EC2 host using the selected key. Install Docker/Compose, Git and Python; clone this private repository through your own GitHub login. Copy the ARM64 `tmp/build/clickpe` binary and `tmp/rds.pem` securely to the checkout. No public n8n editor port is opened.
6. Bootstrap the two databases from the host: install a PostgreSQL client; set private `APP_DB_PASSWORD` and `N8N_DB_PASSWORD`; connect as `clickpe_admin` to the RDS `postgres` database with verified TLS and execute `docker/postgres/01-init-databases.sql`. Use the same app password passed at deployment. This is a once-only fresh-instance script, not a rerunnable migration. The master password is only for bootstrap.
7. Configure a separate ignored cloud environment with `APP_DB_HOST=<RDS host>`, `APP_DB_SSL=require`, `DATABASE_URL=postgres://clickpe_app:<password>@<RDS host>:5432/clickpe?sslmode=verify-full&sslrootcert=/etc/ssl/rds.pem`, separate n8n password, encryption key, relay token and SES/Gateway settings. Run migrations using the CLI with a CA path valid on the host. Keep the host's `.env` private, mode 600.
8. Set `COMPOSE_FILE=docker-compose.cloud.yml` and start Compose. Use `ssh -L 5678:127.0.0.1:5678 ec2-user@<host>` to finish n8n owner setup. Run `scripts/setup-n8n.py` from the host; it reads cloud database settings, imports credentials/workflows and publishes them. Run discovery, then upload through the HTTPS API/UI. Configure notification settings against the RDS app database and release only controlled test jobs.
9. Inspect CloudWatch errors and the DLQ. A malformed object event, missing object version or transport failure retries; a durably recorded invalid CSV is acknowledged with zero profiles/outbox. Do not replay changed bytes under an existing batch ID.

Teardown retains the S3 bucket and snapshots the database to avoid silent data loss; those retained resources may continue to cost money. Remove them deliberately after preserving required evidence. EC2 n8n data/encryption keys need backups. There is no automatic HA, global identity merge, authentication for a public multi-user product, or demonstrated large-scale throughput benchmark.

The final walkthrough should show the uploaded batch, n8n nodes, SQL pruning metrics, preserved conflicts, a duplicate replay, and the actual received SES digest. Repository collaborator invitations, video recording and submission require the candidate's final actions.
