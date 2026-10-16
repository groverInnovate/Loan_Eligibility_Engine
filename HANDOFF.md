# Continue the Clickpe assignment in a new chat

## Copy-paste prompt

```text
Continue my Clickpe engineering internship assignment in this workspace:
/Users/mohitgrover/Desktop/Project_Code

Before proposing or changing code, read:
1. PROJECT_DECISIONS.md — assignment, confirmed decisions, working agreement, open questions.
2. ARCHITECTURE.md — complete proposed integration/topology and remaining implementation choices.
3. WORKFLOW_A_SOURCE_RESEARCH.md — actual lender-page checks and extraction caveats.
4. HANDOFF.md — continuation status and task boundaries.

I want to build this through small, reviewable microtasks. I own the technical decisions and need to explain and defend the system in an interview. Do not build the entire project autonomously. For each task, explain its purpose, scope, tradeoffs, and acceptance criteria; implement only the agreed task; explain the code and verification; then stop for my review and questions before moving to the next task. Do not introduce unnecessary abstractions or features.

First inspect the current repository state, summarize what is confirmed versus still proposed, and recommend the first microtask. Do not start implementation until I select that task. Preserve earlier decisions rather than restarting architecture research.
```

## Status at handoff

- Latest (2026-10-17): `Evaluate Eligibility` Code node added after SQL in the existing page workflow. Source `n8n/evaluate-eligibility.js`; tests `python3 scripts/test-eligibility.py`. Results preserve unknowns/conflicts, keep preferences separate, and include explanations and frozen versions. Optional use_demo_assumptions defaults false and records provenance when enabled for the supplied dataset. Tests cover bank rules, missing facts, boundaries, determinism, empty pages, and SQL consistency (528 synthetic pairs); Go tests/vet pass. No new migration/dependency or match persistence. Automatic batch processing, claims/recovery, result persistence, freshness, and LLM remain pending. See n8n/README.md; commit/push each microtask and stop for review.

- Latest completed microtask: local transactional PostgreSQL persistence in
  `internal/ingestion/import.go`, migration 001 in `internal/database/`, and
  `cmd/clickpe migrate|import`. User selected batch-scoped profiles and whole-file
  rollback. Profiles and ingested state commit atomically; failure record is
  written after rollback. Read the new completed-microtask entry in decisions
  and READMEs under internal/database and internal/ingestion. Real PostgreSQL
  integration tests, including 10,000 rows and late-error rollback after SQL
  inserts, passed. Migration applied to local clickpe DB. Only two synthetic CLI
  batches remain: ingested/2 rows and failed/0 rows. No queue replay/recovery,
  webhook outbox, or business workflows exist yet. Services are healthy. Pause
  for user review; earlier status bullets below describe earlier milestones.

- Latest microtask completed: Go module `clickpe` and streaming CSV validator in
  `internal/ingestion/`. User selected whole-import rejection on any invalid row.
  Read that directory's README and the new completed-microtask entry in
  PROJECT_DECISIONS.md. Tests including all 10,000 supplied rows and go vet passed.
  Callbacks receive provisional rows; future persistence must stage/roll back on
  failure. No database ingestion or n8n business workflow exists yet. Docker
  Desktop and both Compose services were started; both healthy and n8n readiness
  HTTP 200. Owner-account setup was not checked. Stop for user review before
  implementing a subsequent task. Older progress bullets below are historical.

- Offline train pack now exists in `offline-resources/` (~1.66 GB), excluded from Git. Read START_HERE.md and VERIFIED.md there for library/Tour commands, cached dependency versions, and network limitations. User reports seven hours in train then approximately ten hours to finish; actual email deadline is still unverified. Preparation did not authorize implementing the rest of the project autonomously.

- Update after handoff: the local Docker Compose microtask is complete and verified. Read LOCAL_SETUP.md and the completed-microtask section in PROJECT_DECISIONS.md. PostgreSQL and fresh PostgreSQL-backed n8n are running; original standalone n8n is stopped with its volume preserved. User must finish n8n owner setup. Go application code and n8n business workflows have not started. Inspect the current workspace before acting.
- No AWS resources, AWS account setup/deployment, SES sends, GitHub repository/collaborator invitations, or submission have been performed by this chat. Local .env credentials were generated privately; do not print them. Workspace Git has not been initialized by this chat.
- Go is confirmed.
- Ingestion is confirmed: direct private-S3 upload → SQS → Go Lambda → PostgreSQL, with retry-safe processing and reliable webhook handoff.
- Workflow A approach: source-specific HTTP/HTML extraction with constrained LLM interpretation and evidence validation. Sources confirmed: HDFC Bank, ICICI Bank, Bajaj Finance.
- Workflow B Option 1 confirmed: SQL definite-failure filtering → deterministic n8n rules → selective cached LLM interpretation.
- Matching policy confirmed: pass/fail/unknown, conditional candidates with outstanding requirements, explicit source conflicts. Sample nationality is assumed Indian; monthly income is assumed net for this demo dataset. Other missing facts are not invented.
- Workflow C confirmed: notification ledger/outbox, stable digest membership, atomic claims, n8n SES node, controlled inbox aliases, safe retries and explicit ambiguous-send handling. No exactly-once delivery promise.
- AWS hosting is the intended target, with reproducible local development.
- The private-RDS/S3-endpoint/no-NAT network layout, CloudFront UI hosting, and EC2 Go relay are architecture recommendations, not provisioned infrastructure. Exact configuration still needs user decisions and implementation validation.
- Actual deadline is unknown: 72 hours runs from assignment-email receipt, which the user has not supplied. Do not infer remaining time from conversation timestamps.
- The user plans to use LLMs for coding but wants ownership through explanations, review, and bounded tasks. Do not treat that as permission to write all components at once.

## Suggested first discussion

Review the migration and transaction walkthrough first: why a batch record is
created outside the profile transaction, why bounded inserts still share one
commit, and why failure status is recorded after rollback. Select the next
microtask only after review; event identity/retry safety is a candidate before
connecting the importer to S3/SQS. No next microtask is authorized yet.

Later tasks should each have a visible output and acceptance checks: ingestion persistence, local storage/queue integration, upload/status API, individual workflow stages, retry behavior, cloud deployment, and demonstration. Do not skip user review between them.

## Prevent continuity mistakes

- Lender pages were checked on 2026-10-16 from the developer machine. Actual AWS/n8n retrieval and extraction are untested.
- Preserve HDFC relationship-threshold discrepancy, ICICI's preferred score versus hard requirement and business-loan scope, and Bajaj's maturity-age footnote.
- Sample CSV: 10k users, three employment values, repeated emails across unique user IDs; do not key users by email.
- Do not claim benchmarks, costs, deployment success, or tests that have not actually been measured/performed.
- Do not create notification duplicates by using execution IDs as business identities or retrying unknown SES outcomes blindly.
- Keep the three substantive documents current as implementation resolves recommendations into decisions.
