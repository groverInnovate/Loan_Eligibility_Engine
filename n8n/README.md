# Local ingestion and matching acceptance

```sh
python3 scripts/local-go.py run ./cmd/clickpe migrate
python3 scripts/setup-n8n.py
python3 scripts/local-go.py run ./cmd/clickpe relay
```

Setup imports/publishes the workflow exports and briefly restarts n8n.
It preserves/generates a private webhook token in `.env` and imports credentials
through stdin into n8n's encrypted store. Exported workflow JSON contains no secrets.

The relay claims one due event, sends its IDs, and marks delivery only after n8n
atomically saves a receipt, pending matching run, and current product-version
references, then acknowledges those IDs with the run ID. Failed requests remain
pending with 5–60 second backoff. A 30-second claim expires after a relay crash; duplicate
deliveries reuse the receipt. `relay-once` attempts at most one due event.

Local endpoint: `http://127.0.0.1:5678/webhook/clickpe-ingestion-receipt`.
Override `RELAY_WEBHOOK_URL` for another endpoint. Restart the relay after a lost
database connection. Duplicate deliveries reuse the run and its original snapshot.
Invalid/uncommitted batches and unknown events are declined. Without products,
acceptance is deferred for relay retry. Existing receipts can acquire a run when
replayed; already-delivered historical events are not automatically replayed.

Migration 005 adds `matching_runs`, `run_products`, and `accept_matching_run()`.
The function locks the incoming batch, then saves all acceptance data in one
transaction. Snapshot references retain the original immutable rules/evidence.
Runs remain `pending`; evaluation, processing claims/recovery, and notifications
are subsequent microtasks.

```sh
python3 scripts/local-go.py test ./cmd/... ./internal/...
```

## ICICI discovery

`Clickpe - ICICI Product Discovery` fetches the official eligibility/rate pages,
extracts one salaried product, and preserves source excerpts and immutable rule
versions. Unchanged refreshes reuse the version. Missing sections fail before
saving; the last good version remains. The published schedule runs daily at
09:00 Asia/Kolkata. Conditional-language LLM interpretation is still pending.

```sh
python3 scripts/run-discovery.py
python3 scripts/test-discovery.py
```

Tests use archived excerpts and temporary database tables. They check the exact
HTML converter, Code node, and SQL; they also ensure `icici-extract.js` matches
the workflow export. `run-discovery.py` performs a real live n8n execution.

## Bajaj discovery

`Clickpe - Bajaj Product Discovery` runs daily at 09:15 Asia/Kolkata. It reads
the labeled eligibility table and maturity footnote, excluding AI summaries.
Maturity age requires a requested loan term; employer scope stays conditional,
`Business` remains unmapped, and income stays unknown. It uses the same product
version tables and last-good behavior as ICICI; no new migration is needed.

```sh
python3 scripts/run-discovery.py clickpeBajajDiscovery
python3 scripts/test-discovery.py bajaj
```

## HDFC discovery

`Clickpe - HDFC Product Discovery` runs daily at 09:30 Asia/Kolkata. Eligibility,
rates, and types pages must all validate before saving. Each version preserves
all three source URLs/excerpts. Income stays unknown with an unresolved conflict:
the unqualified minimum and both customer-specific claims are retained; no
income threshold is selected. Missing sections retain the last good version.
The existing schema/upsert is reused; no migration is needed.

```sh
python3 scripts/run-discovery.py clickpeHdfcDiscovery
python3 scripts/test-discovery.py hdfc
```

Tests cover repeat delivery, missing sections/claims, changed-source history, and
unresolved conflict preservation through PostgreSQL writes and repeated refreshes.

## SQL pre-filter page

`Clickpe - SQL Pre-filter Page` exposes authenticated POST
`/webhook/clickpe-prefilter-page`, using the existing `X-Clickpe-Token` header.
Example body:

```json
{"run_id":"matching:your-batch-id","after_user_id":null,"page_size":250}
```

Each call reads one user page from the run's batch and its frozen product versions.
The response includes candidates, rules/evidence once per product, page counts,
`next_cursor`, and `has_more`. Pass `next_cursor` as `after_user_id` while
`has_more` is true, even when the candidate array is empty. Page size is 1–1000.
An unknown run returns `run_found: false` with empty results.

Only unconditional mandatory age/credit bounds and explicit salaried-only
requirements prune pairs. Conditional/preferred rules, conflicts, missing facts,
and unsupported rules survive for later evaluation. An evaluator Code node then
classifies each survivor with rule-level reasons. Evaluated pages now save results
and progress before returning. It does not auto-process batches or create final notification-ready matches. Existing indexes
support the batch/version reads; migration 006 adds transactional page saving.

SQL source: `n8n/sql/prefilter-page.sql` (mirrored in the workflow export). Tests
check boundaries, batch isolation, snapshots, empty-survivor pages, page sizes,
and equivalence with a direct reference evaluator using labeled synthetic data.

## Deterministic eligibility evaluator

`Evaluate Eligibility` runs after SQL selection in the same page workflow. Results
include `failed`, `conditional_candidate`, or `checked_rules_passed`, passed
checks, failure reasons, outstanding requirements, preferences, and frozen version
IDs. Preferences never reject a candidate. Missing facts, unsupported rules,
conditional applicability, and source conflicts remain unknown; HDFC's income
claims stay unresolved. Maturity age requires an explicitly supplied loan term.
Neither candidate status implies lender approval. Pagination metadata is retained.

The request's optional `use_demo_assumptions` boolean defaults to false. Set it
to true only for the supplied demo dataset to assume Indian nationality and net
monthly INR income. Applied assumptions carry provenance in the relevant checks;
explicit facts are not overwritten. The current CSV still lacks tenure, employer
category, bank relationship, and requested loan term.

```sh
python3 scripts/test-eligibility.py
```

Tests use archived rules from all three banks and isolated PostgreSQL tables.
They check boundaries, missing facts, preferences, conflicts, assumptions, repeat
determinism, empty pages, and absence of false SQL exclusions across synthetic
profiles. No new dependency or LLM call was added.

## Saving evaluated pages

Migration 006 adds `matching_pages`, `match_evaluations`, and run progress fields.
The page endpoint now saves evaluations and advances the cursor in one database
transaction. The first successful save freezes `use_demo_assumptions` and the
evaluator version; use the same setting on every subsequent request.

Start with `after_user_id: null`, then follow `next_cursor` while `has_more` is
true. Retrying an identical page reuses its saved record (`persistence.duplicate`);
changed content/page size, conflicting settings, and skipped cursors are rejected.
Old-page retries do not rewind progress. Pages with zero candidates still save
progress; reads beyond the end return `already_exhausted` without extra writes.
Unknown runs return `unknown_run` without writes.

Results retain status, reasons, preferences, evaluator version, and frozen product
version. A failure rolls back results, page metadata, settings, and cursor together.
`pages_exhausted` records the end of paging; run status stays pending until the
completion/notification microtask. Automatic processing and recovery are deferred.

`python3 scripts/test-eligibility.py` also checks duplicate/old retries, conflicting
settings, snapshot references, rollback after result inserts, and empty pages.

## Automatic matching worker

`Clickpe - Matching Worker` polls every five seconds and handles one 250-user
page per execution. Migration 007 adds 60-second run leases. Saves check the
claim token and expiry, then release the lease with the checkpoint. A crashed
execution is reclaimed after expiry and resumes from the saved cursor. Successful
worker executions are not retained, avoiding large stored profile payloads.
The ingestion webhook durably queues runs; the worker drains their pages.
Exhausted runs await finalization. Manual page writes cannot bypass an active
worker lease. Demo assumptions default false unless previously frozen.

## Matching completion

Migration 008 adds batch/run-scoped `matches` and `notification_dispatches`.
Finalization verifies all users were scanned, saves conditional/checked candidates,
records actual filtering metrics, marks the run complete, and queues notification
preparation atomically. Replays create no duplicate matches or dispatches. A
zero-match run still completes and queues preparation, which can produce no email.
The worker finalizes its last page and also recovers exhausted unfinished runs.
Cross-batch user merging is deferred; user identity remains batch-scoped.

## Cached source interpretation

`Clickpe - Cached Source Interpretation` uses Vercel AI Gateway for conditional
and preferred source wording, never user profiles. Set AI_GATEWAY_API_KEY privately
in `.env`, then import the workflow with setup-n8n.py. Without a key it imports
but stays unpublished. Default model: openai/gpt-4.1-mini, verified in the gateway
catalog. The request caps output at 1200 tokens; attempts are limited to three
per model/prompt/schema/product version. Successful/review-required responses are
reused. Cache records track token usage; failed requests retry only after expiry.

Strict structured output and local evidence/classification checks reject invented
quotes and promotions of unresolved conditions. Interpretation is advisory source
validation; it cannot overwrite deterministic rules, fill personal facts, or
resolve genuine conflicts. Cached source findings are inspectable alongside
immutable rule versions; they are not per-pair model decisions.
API contract: https://vercel.com/docs/ai-gateway/sdks-and-apis/openai-chat-completions/structured-outputs
Fixture tests run through test-eligibility.py; live API verification awaits the key.

## SES notification workflows

Migration 010 adds frozen notification jobs and unique match membership.
`Prepare Notification Digests` prepares at most 250 user digests per execution.
Messages explain conditional matches and missing requirements, escape HTML, and
use only official lender links. Source CSV email addresses are never selected.
`Send SES Notifications` uses n8n's AWS SES node and checks the controlled target
again at send time. MessageId means SES acceptance, not inbox delivery. Expired
or unconfirmed sends become ambiguous and are never blindly retried.

Configure AWS_REGION, AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY, optional session
token, SES_FROM_EMAIL, and SES_TEST_RECIPIENT privately in `.env`. Verify both
identities in that SES region while the account is in sandbox. Run
`python3 scripts/setup-n8n.py n8n/workflows/notification-prepare.json n8n/workflows/notification-send.json`
and `python3 scripts/configure-ses.py`. Set SES_ENABLED=true only when ready.
Sending starts only after an explicit `SELECT release_notifications(2);`; the
global default cap is two jobs, all other jobs stay deferred. No live SES send
has been verified yet; credentials/identities remain required.
