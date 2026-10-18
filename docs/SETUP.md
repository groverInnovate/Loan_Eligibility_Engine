# Setup and deployment

Run commands from the repository root. Keep credentials in ignored `.env` files; never commit them or decrypted n8n exports.

## Local setup

Requires Go 1.27+, Python 3, Git and Docker with Compose. Ports: PostgreSQL `5432`, n8n `5678`, UI/API `8080`.

```sh
git clone https://github.com/groverInnovate/Loan_Eligibility_Engine.git
cd Loan_Eligibility_Engine
python3 scripts/setup-local.py
docker compose up -d --wait --wait-timeout 180
```

Open [local n8n](http://localhost:5678) and create its owner account, then:

```sh
python3 scripts/local-go.py run ./cmd/clickpe migrate
python3 scripts/setup-n8n.py
docker compose up -d --wait --wait-timeout 180
python3 scripts/run-discovery.py clickpeIciciDiscovery
python3 scripts/run-discovery.py clickpeBajajDiscovery
python3 scripts/run-discovery.py clickpeHdfcDiscovery
```

Start these in separate terminals:

```sh
python3 scripts/local-go.py run ./cmd/clickpe relay
```

```sh
python3 scripts/local-go.py run ./cmd/clickpe serve
```

Open [the local app](http://127.0.0.1:8080) and upload [valid.csv](../internal/ingestion/testdata/valid.csv). Exact CSV header:

```csv
user_id,name,email,monthly_income,credit_score,employment_status,age
```

Local mode uses filesystem uploads and a PostgreSQL work queue in place of S3/SQS. The importer and n8n business logic are shared with AWS. `setup-local.py` creates random passwords once and refuses to overwrite an existing `.env`.

## n8n credentials and optional services

[`setup-n8n.py`](../scripts/setup-n8n.py) imports credentials privately, imports/publishes [workflow JSON](../n8n/workflows/) and restarts n8n. Preserve `N8N_ENCRYPTION_KEY` across restarts.

| Credential | Configuration |
|---|---|
| Application PostgreSQL | `APP_DB_PASSWORD`; host `postgres` locally, or `APP_DB_HOST` on AWS; database `clickpe`, user `clickpe_app` |
| n8n persistence | Compose uses `N8N_DB_PASSWORD` for database `n8n`, user `n8n_service` |
| Ingestion webhook | Generated `RELAY_WEBHOOK_TOKEN`, imported as `X-Clickpe-Token` header authentication |
| AI Gateway | Optional `AI_GATEWAY_API_KEY`, imported as Bearer header authentication |
| AWS SES | `AWS_REGION`, `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, optional `AWS_SESSION_TOKEN` |

**LLM:** add a Vercel AI Gateway key to `.env` and rerun `setup-n8n.py`. The workflow selects `openai/gpt-4.1-mini`. Without a key, interpretation remains unpublished and matching uses deterministic explanations. The interpretation workflow checks for changed source versions every ten minutes; run it manually in n8n if needed before uploading a batch.

**Email:** verify the sender and controlled recipient (or inbox alias) in the same SES region. In `.env`, set the AWS fields above plus `SES_FROM_EMAIL`, `SES_TEST_RECIPIENT` and `SES_ENABLED=true`. Restrict the IAM credential to `ses:SendEmail` for that sender and controlled recipient. Then run:

```sh
python3 scripts/configure-ses.py
python3 scripts/setup-n8n.py
```

Jobs start deferred. After a fresh upload completes, open **Clickpe - Release One Demo Email** in n8n and click **Execute workflow**. It releases one digest from the latest completed run; the scheduled SES sender sends it automatically. Inspect the PostgreSQL node output for the result. Repeating the release for that run does not release another email. Preparation runs automatically; if its digest is not ready, wait and retry. The default global cap is two; the deployed interview demo has been explicitly raised to five. Check the actual inbox as well as the SES `MessageId`; uncertain sends are marked `ambiguous` and require inspection.

## Checks

With local Compose running:

```sh
python3 scripts/local-go.py test ./cmd/... ./internal/...
python3 scripts/local-go.py vet ./cmd/... ./internal/...
python3 scripts/test-discovery.py icici
python3 scripts/test-discovery.py bajaj
python3 scripts/test-discovery.py hdfc
python3 scripts/test-eligibility.py
python3 scripts/build-lambda.py
```

Integration tests use isolated schemas through `TEST_DATABASE_URL`, supplied by `local-go.py`. Fixture tests do not send email or call paid models. Update Code/SQL sources and their embedded workflow JSON together. Add new numbered migrations rather than changing applied migrations.

## AWS deployment

The current demo is in `ap-southeast-2`: [public app](https://x3g7hy5znj.execute-api.ap-southeast-2.amazonaws.com/). The stack is `clickpe-loan-engine-demo`. n8n and RDS have no public application ports.

1. **Prepare:** install AWS CLI and Node.js/npm for Serverless Framework 3.40. Authenticate a deployment identity with infrastructure permissions; the SES-only credential cannot deploy. Choose an EC2 SSH key pair and your public IPv4 `/32`. Supply `RDS_MASTER_PASSWORD`, `APP_DB_PASSWORD`, `DEVELOPER_CIDR` and `SSH_KEY_NAME` privately to the deployment shell. Passwords must be 24–64 alphanumeric characters. Use [`.env.example`](../.env.example) as the configuration reference.
2. **Build and package:**

   ```sh
   python3 scripts/build-lambda.py
   npx serverless@3.40.0 package --stage demo --region ap-southeast-2
   ```

3. **Deploy:** for a fresh stack, create the Serverless artifact-bucket stack first, then deploy the packaged infrastructure. Skip the first two commands for an existing stack.

   ```sh
   aws cloudformation create-stack --stack-name clickpe-loan-engine-demo \
     --template-body file://.serverless/cloudformation-template-create-stack.json \
     --region ap-southeast-2
   aws cloudformation wait stack-create-complete \
     --stack-name clickpe-loan-engine-demo --region ap-southeast-2
   npx serverless@3.40.0 deploy --package .serverless --stage demo --region ap-southeast-2
   ```

   Stack outputs provide the RDS hostname, EC2 IP, upload bucket and HTTP API endpoint. The stack creates private encrypted RDS, private versioned S3, SQS/DLQ, API/import Lambdas, EC2 and the VPC/S3 endpoint. It has no NAT Gateway.
4. **Prepare EC2:** SSH as `ec2-user`; install Docker, Compose, Git, Python 3 and a PostgreSQL 17+ client. Clone the repository using your GitHub access. Securely copy `tmp/build/clickpe` and `tmp/rds.pem` from the build machine to the same paths in that checkout.
5. **Bootstrap RDS once:** export `APP_DB_PASSWORD`, a separate `N8N_DB_PASSWORD`, `PGHOST=<RDS hostname>`, `PGUSER=clickpe_admin`, `PGDATABASE=postgres`, `PGSSLMODE=verify-full` and `PGSSLROOTCERT=<absolute path to tmp/rds.pem>`. Run `psql -W -v ON_ERROR_STOP=1 -f docker/postgres/01-init-databases.sql`, entering the master password privately. This creates the two databases and roles; do not rerun it on an initialized instance.
6. **Configure the host:** create a private `.env` (`chmod 600 .env`) with `APP_DB_HOST`, `APP_DB_PASSWORD`, `APP_DB_SSL=require`, `N8N_DB_PASSWORD`, a stable `N8N_ENCRYPTION_KEY` and `RELAY_WEBHOOK_TOKEN`, plus optional Gateway/SES settings. Set `DATABASE_URL=postgres://clickpe_app:<password>@<RDS hostname>:5432/clickpe?sslmode=verify-full&sslrootcert=/etc/ssl/rds.pem`. Containers mount that CA path. For host migrations, use the same URL with `sslrootcert` pointing to the host's absolute `tmp/rds.pem` path and run `./tmp/build/clickpe migrate`. Do not use `local-go.py` for cloud database commands; it targets localhost.
7. **Start and configure n8n:** export `COMPOSE_FILE=docker-compose.cloud.yml` and run `docker compose up -d`. From your laptop, open an SSH tunnel:

   ```sh
   ssh -i <key.pem> -N -L 15678:127.0.0.1:5678 ec2-user@<EC2 IP>
   ```

   Open [cloud n8n through the tunnel](http://localhost:15678), create its owner account, then run `python3 scripts/setup-n8n.py` on EC2. This uses the RDS application credential and the shared webhook token. Wait for n8n to be ready, run the three discovery commands above on EC2, and configure optional SES settings there. The relay container reads `DATABASE_URL` from `.env`.
8. **Verify:** upload the synthetic CSV through the public app, inspect the n8n matching execution and saved results, then release one controlled notification. Replay the same object event to verify deduplication and upload an invalid CSV to verify rollback. Inspect CloudWatch logs and the DLQ for unexpected failures. A new upload gets a new batch ID; retries of the same batch retain its original result.

The API is throttled to two requests/second with a burst of five; ingestion has at most two concurrent workers. These settings protect this small demo deployment. Larger deployments need measured capacity tuning and an application authentication model.

## Stop and clean up

Locally, `docker compose stop` preserves data; `docker compose start --wait` resumes it. Restart the Go server and relay separately. `docker compose down -v` deletes local database/n8n volumes.

AWS resources incur charges while running. When the demo is no longer needed, remove the stack with Serverless using the same stage/region and required environment. The upload bucket is retained and RDS creates a final snapshot; those retained resources can continue to cost money until deliberately removed. Preserve any required evidence and the n8n encryption key first.
