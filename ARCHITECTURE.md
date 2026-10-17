# Loan Eligibility Engine: complete technical architecture

Updated: 2026-10-16 (Asia/Kolkata).

Current implementation: the complete local upload → transactional import/outbox → n8n snapshot/filter/evaluate/finalize → controlled notification pipeline is working. Three discovery pipelines and cached source interpretation are implemented. Live SES receipt and Gateway interpretation have been verified. Go API/import Lambda adapters, version-bound direct S3 uploads, SQS partial failures, private RDS/network configuration and cloud Compose are included, but the AWS stack has not been deployed. For the minimal cloud option, the HTTP API Lambda serves the UI directly; CloudFront below remains a future frontend hosting recommendation. README.md contains current setup and verified results. Older future-tense sections below preserve the original topology proposal.

## 1. System boundaries

- Go: upload/session/status API, streaming CSV ingestion, infrastructure event delivery.
- PostgreSQL: durable user snapshots, products/rules, run state, matches, outboxes, constraints and SQL pre-filtering.
- n8n: all core discovery, eligibility orchestration/evaluation, and notification logic.
- LLM: constrained interpretation of source text, reused/cached; optional genuine semantic residuals. No invented personal facts or per-pair numerical judgments.
- UI: CSV upload and batch progress/results. Never carries the CSV through API Gateway or sees AWS credentials.

## 2. Recommended deployment topology

- One AWS region, selected before provisioning.
- Private S3 upload bucket with restricted browser CORS and unique/version-bound incoming objects.
- S3 static UI bucket behind CloudFront using origin access control; UI delivered over HTTPS, bucket not public. An existing domain is optional because CloudFront supplies an HTTPS hostname.
- API Gateway HTTP API forwarding small control requests to Go Lambda functions.
- Go API Lambda and ingestion Lambda attached to VPC private subnets, with access to private RDS.
- S3 standard event notification → SQS standard ingestion queue plus DLQ → Lambda event source mapping. Queue contains object metadata, never CSV bytes.
- S3 gateway endpoint on private Lambda route tables.
- RDS PostgreSQL Single-AZ for demo cost, not publicly accessible; subnet group spans required AZs even though the instance is Single-AZ.
- One small EC2 instance in a public subnet, with public IPv4 and internet gateway route for outbound website/LLM/SES traffic. It runs Docker Compose with n8n and a small Go outbox relay.
- n8n internal database on the same RDS instance using a separate database/role from application data. Application workflow credentials use a separate least-privilege role. Persist n8n encryption key and required volume data, and back them up.
- n8n editor not publicly exposed by default. Use an SSH tunnel restricted to the developer's IP or another deliberately configured protected access method. Reviewer workflow walkthrough can be in the video. Public reviewer access is to the upload UI/API.
- n8n webhook on the EC2 host's loopback/container network, with authentication. Go relay invokes the production webhook endpoint over that local path. Docker container DNS names or published loopback ports must match the relay's execution context; localhost inside another container is not automatically n8n.
- CloudWatch logs/metrics plus configured AWS budget alerts.

This is not a high-availability deployment: one n8n host and one database instance are deliberate cost/assignment tradeoffs. Data persistence/recovery is separate from automatic service failover.

## 3. Why no NAT Gateway is needed in this proposal

| Caller | Destination | Path |
|---|---|---|
| Browser | UI | HTTPS CloudFront |
| Browser | Upload/session/status API | HTTPS API Gateway → Lambda service invocation |
| Browser | CSV upload | Presigned S3 HTTPS request |
| API Lambda | PostgreSQL | Private VPC routing |
| API Lambda | Upload signing | Local signing with execution-role credentials; no S3 API request needed merely to sign |
| Ingestion Lambda | Uploaded CSV | S3 gateway endpoint |
| Ingestion Lambda | PostgreSQL/outbox | Private VPC routing |
| SQS/Lambda integration | Invoke ingestion | Managed event source mapping, not polling implemented in function code |
| EC2 relay/n8n | PostgreSQL | Private VPC routing |
| Relay | n8n webhook | Local host/container network |
| n8n | Lender sites, external LLM, SES | EC2 outbound HTTPS via internet gateway/public IPv4 |

Ordinary VPC-connected Lambda does not gain internet access from placement in a public subnet. Keep its runtime dependencies restricted to these private/endpoint-accessible paths. The S3 bucket must allow authorized browser uploads as well as endpoint reads; a blanket VPC-endpoint-only bucket policy would break browser uploads.

If Lambda code later directly calls SES, SQS, a public LLM, Secrets Manager, SSM, or other AWS APIs from inside the VPC, revisit connectivity. Those calls may require additional interface endpoints or NAT; do not add hidden network dependencies. Managed SQS event polling and Lambda logging are distinct from SDK calls made by the application. Provision initial Lambda configuration through deployment-time secret handling, or explicitly budget/configure an endpoint if runtime secret retrieval is selected. Never commit secrets into serverless.yml or workflow JSON.

Official references:
- https://docs.aws.amazon.com/lambda/latest/dg/configuration-vpc.html
- https://docs.aws.amazon.com/vpc/latest/privatelink/vpc-endpoints-s3.html

## 4. End-to-end sequence

### Bootstrap

Deploy infrastructure, run schema migrations, launch Docker Compose, import/activate workflows, configure credentials, and execute discovery once. A scheduled daily crawl then refreshes products. If no usable products exist, matching enters an explicit waiting/blocked state rather than reporting zero products as a successful eligibility decision. Recovery must re-dispatch pending runs after products become available.

### Upload and ingestion

1. UI obtains authorized reviewer/demo access; no permanent secret is embedded in public frontend code. Exact authentication mechanism remains a deployment choice.
2. `POST /uploads` sends filename/size/type and an idempotent request identifier. Go creates `import_batches` in PostgreSQL and returns batch ID plus temporary upload authorization.
3. Browser uploads bytes directly to private S3. PUT versus POST, server-side size constraints, checksum/version behavior, and immutable processing identity are still to finalize.
4. S3 emits an object-created event to the queue for the allowed incoming prefix. Lambda claims this object's batch/version, rejecting mismatched or already superseded identities.
5. Go streams/validates CSV and writes bounded batches into import records. Implemented locally: up to 250 profiles per INSERT inside one whole-file transaction; any invalid row rolls back all profiles. Profiles are keyed by batch/user identity. No separate staging table is needed for this initial transaction strategy. No incomplete batch is eligible for B.
6. Implemented locally: commit accepted profiles, mark ingestion complete, and write one `users.ingested` event to `outbox_events` in the same transaction. Local authenticated dispatch and durable n8n receipt are implemented; matching execution remains pending.
7. Successful ingestion returns so the SQS integration can acknowledge the message. Transient failures retry; invalid input produces a visible failed batch rather than an endless retry loop. Exhausted unexpected failures land in the DLQ.

### Reliable B trigger: Go relay

Local relay and durable receipt are implemented. The receiver records acceptance only; matching-run execution/recovery below remains proposed.

1. A small Go service on EC2 polls due application outbox rows in bounded batches and claims a row atomically.
2. It POSTs only the event ID/batch ID to Workflow B's authenticated production webhook.
3. B atomically records/claims the logical matching run and durably acknowledges acceptance; duplicate event IDs return/resume the same run.
4. Relay marks the event delivered after acknowledgment. Failed/lost requests are retried with backoff; B's idempotency handles duplicate deliveries.
5. A matching-run watchdog/recovery path resumes accepted-but-incomplete runs after n8n interruption. Dispatch acceptance is not matching completion.

The relay exists to bridge database commit and webhook delivery and provide a no-NAT path. It does not decide eligibility or send product emails. Deploy it alongside n8n using Compose and source from the same Go project.

### Workflow A

Implemented locally: ICICI, Bajaj, and HDFC discovery, evidence-preserving rule versions, repeat-safe upserts, and missing-section rejection. Bajaj retains maturity/employment caveats. HDFC preserves three-page evidence and unresolved income claims with no selected threshold. LLM interpretation and freshness expiry remain pending.

Daily schedule → fetch allowlisted HDFC/ICICI/Bajaj pages → extract labeled sections/footnotes → compare relevant-content hash → deterministic and constrained LLM interpretation → evidence/schema/semantic validation → versioned product updates. Record conflicts/failures; keep last-good versions subject to freshness policy. Save source evidence snapshots in S3 when selected.

### Workflow B

Implemented locally: the authenticated ingestion webhook atomically accepts one pending matching run per committed batch and snapshots current product-version references. Duplicate delivery reuses that snapshot; invalid batches are declined, and no products defers acceptance for retry. A separate authenticated n8n page workflow now reads batch users and frozen rules, pruning only supported unconditional mandatory failures. User-based cursors advance across empty-survivor pages. It returns candidate pages and counts. The subsequent deterministic Code node classifies survivors with passed/failed/unknown checks, separate preferences, and versioned explanations. Demo dataset assumptions require an explicit request flag and carry provenance. Migration 006 now saves page records, evaluations, and cursor progress atomically. The first saved page freezes assumptions/evaluator version; duplicates reuse saved pages without rewinding. Exhausted paging is recorded separately from final run completion. Automatic n8n processing now uses five-second polling, one bounded page per execution, 60-second expiring claims, and token fencing. Migration 008 finalizes matches, run metrics/completion, and notification intent atomically; notification delivery remains pending.

Webhook → durable run claim → snapshot available product/rule versions and stable user input versions → keyset page users → SQL definite-failure pruning → n8n conditional/preference/unknown evaluation → optional cached semantic interpretation → deterministic result classification → bulk writes/checkpoints. Mark complete only after all pages. Persist notification-dispatch intent with completion, then invoke C as the fast path; recovery replays intent if invocation is lost.

Use confirmed sample assumptions: Indian nationality and net monthly income. Missing tenure, relationship, and requested loan term remain unknown. Distinguish conditional candidates from checked-rule passes, and preserve reasons/source versions. Rule conflicts do not become invented facts.

### Workflow C

B completion → group genuinely new match events by user → atomically reserve digest membership and create stable notification jobs → atomically claim due jobs → enforce test-inbox allowlist → render frozen deterministic HTML/plain text → n8n AWS SES node → record MessageId/accepted state. Recovery schedule handles pending jobs; sending/ambiguous attempts are not blindly retried. A controlled demo release cap prevents thousands of test emails; exact cap remains open.

SES acceptance, delivery, and inbox receipt are separate observations. Preserve explicit unknown outcome after a lost send response; ordinary SES does not offer exactly-once application sends. Routine retries reuse jobs and do not renotify unchanged logical matches.

### UI observation

`GET /uploads/{batch_id}` returns authenticated/authorized progress: upload/ingestion status, row counts, matching state, candidate counts, notification accepted/deferred/failed/unknown counts. It reads PostgreSQL rather than inferring success from S3 upload or SES request initiation. Detailed results endpoint is optional. Bound polling intervals and do not expose other users' batch data.

## 5. Conceptual persistence model

| Entity | Responsibility |
|---|---|
| import_batches | Object identity, import state, counts, error summary |
| users (deferred) | Stable user identity/current profile if later needed; no global upsert policy yet |
| import_users (implemented locally) | Batch-scoped profile snapshots, keyed by batch_id/user_id |
| loan_sources / crawl_runs | URLs, retrieval attempts, failures, freshness |
| loan_products / product_rule_versions | Product identity, typed conditional rules, evidence/version |
| matching_runs / run_products | Implemented: pending run identity and frozen product-version references; processing claims/checkpoints/metrics deferred |
| match_evaluations / matches | Per-run explanation versus stable logical user/product candidate |
| interpretation_cache | Versioned reusable semantic interpretations |
| outbox_events | Durable infrastructure/workflow dispatch intent |
| notifications / notification_items | Frozen digests, unique match-event membership, attempts/results |

Names/tables can be combined when this does not weaken behavior. Do not create a different AWS database for every entity. Immutable input/rule versions allow explanations to remain correct after profile changes and daily crawls.

## 6. Security and credentials

- Restrict RDS port access to API/ingestion Lambda and EC2 security groups; no public database endpoint.
- Restrict S3 permissions by service role and prefix; explicit browser CORS is not authorization.
- Limit API upload rates, file sizes, and batch-status access.
- Scope credentials separately for ingestion, n8n workflow database operations, n8n internal persistence, and relay claims.
- Use role credentials where the installed tools support them; verify AWS SES node credential behavior. Never expose AWS/LLM/database credentials to the browser or include them in exported JSON.
- Store/preserve n8n encryption key across restarts. Back up database and required host data, with retention sized to the demo budget.
- Restrict actual email destinations at send time. Do not log credentials or full CSV profiles.

## 7. Operational correctness

At-least-once event delivery plus database constraints/claims makes logical processing retry-safe. It does not imply exactly-once side effects.

- Queue backlog absorbs uploads; Lambda concurrency and connection caps protect RDS.
- User paging and write batching bound workflow memory/database round trips.
- Run version snapshots prevent mixed criteria during refresh.
- Idempotent outbox dispatch and run claims bridge independent component failures.
- Notification ledger suppresses ordinary repeat sends; ambiguous remote sends remain unknown.
- CloudWatch and application tables expose batch/run/event/notification IDs, latency, failures, SQL survivors, model calls, and delivery state.
- Stop/restart tests cover the relay, n8n, and ingestion, plus duplicate events and loss of responses.

## 8. Local development and deliverables

Use Docker Compose for n8n, PostgreSQL, relay, and selected S3/SQS emulation. Run the same Go ingestion core behind a local event adapter; never claim an emulator proves real AWS behavior. The same n8n workflow exports and rule semantics should run in both environments. Real SES integration is separately tested against controlled aliases for the video.

Serverless Framework declares Lambda, API Gateway, S3, SQS/DLQ, IAM, VPC/subnets/security groups, endpoint, RDS and supporting resources. Include the chosen EC2/static-hosting resource definitions or clearly documented provisioning/bootstrap within the repository; do not leave the n8n host as an undocumented manual dependency. Compose manages the long-running services, not the EC2 infrastructure itself. Pin deployment versions, keep migrations/bootstrap scripts, provide .env.example with placeholders only, and document teardown.

## 9. Remaining choices before implementation

- Deadline, AWS account/region/credit eligibility, budget and reviewer live period.
- Frontend framework and exact demo/session authentication.
- Final instance sizes and cost estimate including frontend/network/storage choices.
- PUT versus POST, upload bounds, object versioning/checksums, repeated upload semantics.
- Cloud/event integration and recovery around the implemented whole-import transaction strategy.
- Exact database schema, canonical rule language, migrations, and recovery timing.
- LLM provider, fixed versions/budget, and rule-conflict resolution for selected sources.
- SES identities, inbox alias mapping, demo send cap and release procedure.
- EC2 access method, bootstrap/secret delivery, n8n/relay health supervision and backups.

These are implementation choices within the selected architecture; they are not reasons to reopen Go, ingestion Option 1, or Workflow B/C decisions.
