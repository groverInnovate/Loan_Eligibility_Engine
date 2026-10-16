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
and unsupported rules survive for later evaluation. This is read-only candidate
selection; it does not auto-process batches or write final matches. Existing
indexes support the batch/version lookups; no migration or dependency was added.

SQL source: `n8n/sql/prefilter-page.sql` (mirrored in the workflow export). Tests
check boundaries, batch isolation, snapshots, empty-survivor pages, page sizes,
and equivalence with a direct reference evaluator using labeled synthetic data.
