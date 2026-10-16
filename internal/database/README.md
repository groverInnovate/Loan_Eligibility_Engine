# Application migrations

A migration is a numbered, versioned SQL change to the database structure. The
Docker init hook creates databases/roles only on an empty PostgreSQL volume;
migrations evolve the application tables on an existing installation.

`001_imports.sql` creates:

- `import_batches`: durable state, accepted/validated counts, safe error details,
  and start/finish timestamps.
- `import_users`: profiles owned by a batch, with `(batch_id,user_id)` as the
  primary key and a foreign key to its batch. It does not make emails unique.

`002_ingestion_outbox.sql` adds one pending `users.ingested` event per successful
batch, including existing imports. Migration 003 supports the local n8n relay
and receipts; 004 stores discovered products and immutable rule versions.

`005_matching_runs.sql` adds one pending matching run per batch and product-version
references in `run_products`. `accept_matching_run()` checks the committed batch
and event, serializes duplicate deliveries, and atomically saves the receipt,
run, and snapshot. Any write failure rolls them back together. No products means
acceptance is deferred; duplicate deliveries keep the existing snapshot.

`006_evaluated_pages.sql` adds page records, evaluation results, and run progress.
`save_evaluated_page()` locks the run, freezes assumptions/evaluator version,
checks ordered paging and retries, and bulk-saves results with their checkpoint
in one transaction. Empty-survivor pages advance; any failure rolls back all writes.

Run from the project root:

```sh
python3 scripts/local-go.py run ./cmd/clickpe migrate
```

The runner embeds the SQL into the Go program and applies pending files in name
order inside one transaction. It records filename/checksum in `schema_migrations`.
Rerunning skips unchanged applied files. A changed checksum fails visibly: add a
new numbered migration instead of editing SQL already applied to a database.
The transaction rolls back schema/version changes together on error; an advisory
transaction lock serializes migration runners.

There is no automatic down/drop migration. Future changes get new forward SQL
files; destructive changes require an explicitly selected task. Do not delete
volumes to apply a migration. The local helper selects `clickpe` using the existing
application role and does not modify n8n's database. For other environments, set
DATABASE_URL privately and run `go run ./cmd/clickpe migrate` with the appropriate
application migration role. The current local owner role is not the final
production privilege model.
