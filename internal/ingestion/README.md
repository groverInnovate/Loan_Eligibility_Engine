# Streaming CSV validation

Local event demo (run twice to check duplicate delivery):

```sh
python3 scripts/local-go.py run ./cmd/clickpe handle-event internal/ingestion/testdata/sqs-s3.json internal/ingestion/testdata/objects
```

The SQS body contains an S3 event. Keys use `incoming/<batch-id>/users.csv`;
local files live at `<object-dir>/<bucket>/<key>`. The handler stops on its first
error. This uses local files and PostgreSQL only; real AWS access, object-version
binding, and queue retry configuration remain pending. Event formats follow the
[AWS S3](https://docs.aws.amazon.com/AmazonS3/latest/userguide/notification-content-structure.html)
and [SQS](https://docs.aws.amazon.com/lambda/latest/dg/with-sqs.html) examples.

`Scan(io.Reader, func(Profile) error)` reads a header and one CSV record at a
time. Pass a nil callback to validate only. A nil returned error is the only
whole-import success signal; the returned count is provisional on failure.

The callback receives provisional rows, which must be discarded on any error.
`Import` now supplies the database transaction boundary described below; `Scan`
remains usable by itself for validation only.

## Input contract

- Exact header/order: `user_id,name,email,monthly_income,credit_score,employment_status,age`.
  A UTF-8 byte-order mark at the start is accepted.
- Values have surrounding whitespace trimmed and all seven are required.
- User IDs are opaque strings, unique within one import. Email is not an ID;
  repeated emails are accepted. IDs across imports are a later persistence choice.
- Email must be a single bare address accepted by Go's `net/mail` parser.
  This checks syntax, not whether an inbox exists.
- Monthly income is nonnegative decimal text with zero to two fractional digits;
  no exponent, sign, currency symbol, or thousands separators. It is converted
  exactly to signed 64-bit integer paise. INR is the demo dataset interpretation.
- Credit score is an integer from 300 to 900; age is an integer from 1 to 120.
  These are input sanity bounds, not lender eligibility gates.
- Employment is exactly `Salaried`, `Self-Employed`, or `Business`. No mapping of
  Business to a lender's self-employed category is implied.
- Empty/header-only imports fail. Go's CSV reader skips blank lines, accepts CRLF
  and quoted multiline fields, and rejects malformed quoting/field counts.

The first invalid record rejects the entire import. Errors identify the logical
record (header = 1) and field without copying personal values into diagnostics.
Logical record numbers differ from physical line numbers for multiline fields.

Profiles are not accumulated, but duplicate detection retains a set of IDs:
memory grows with unique IDs and with the largest CSV record. Upload/file/field
size limits remain a later ingestion boundary requirement.

## Verification

From the project root:

```sh
python3 scripts/local-go.py test ./internal/... ./cmd/... -count=1 -v
python3 scripts/local-go.py vet ./internal/... ./cmd/...
CLICKPE_SAMPLE_CSV="$PWD/offline-resources/project/users.csv" python3 scripts/local-go.py test ./internal/... ./cmd/... -count=1 -v
```

The sample-data check is optional and skipped without the environment variable.
Synthetic fixtures are always tested. Tests target `./internal/...` because this
workspace's ignored offline resource pack contains third-party module-cache
directories that interfere with recursive `go test ./...` discovery. The pack is
not an application dependency. The validator uses the standard library; persistence
uses pgx. The local helper reads APP_DB_PASSWORD from .env without printing it and
uses the offline dependency cache when present. With no TEST_DATABASE_URL, ordinary
Go test runs skip the PostgreSQL checks. The helper sets it for local testing.

## Transactional persistence

`Import(ctx, conn, batchID, reader)` returns a batch ID and confirmed accepted-row count.
The caller owns the pgx connection and supplies a stable ID per immutable upload.
Repeated IDs return the saved success/failure without reading the input. A
processing batch returns ErrBatchInProgress; it is not reclaimed automatically.

1. Insert a `processing` batch in its own committed statement.
2. Begin a transaction and stream validation into a buffer of at most 250 profiles.
3. Flush full buffers using parameterized multi-row INSERTs. Rows are uncommitted:
   other connections cannot see them yet. A bounded write is not a separate commit.
4. On full validation success, flush the remainder, mark the batch `ingested`,
   and insert one `users.ingested` outbox event in the SAME transaction. COMMIT
   publishes profiles, state, and event together. Duplicate imports reuse it.
5. On validation, read, or database error, ROLLBACK removes all profile inserts,
   including buffers already flushed. Then update the durable batch to `failed`
   outside that rolled-back transaction, with zero accepted rows.

`validated_rows` counts profiles that passed parsing before processing stopped;
it is not the file's total row count or a saved-row count. The importer stops at
the first error. Database failure summaries are generic to avoid copying profile
values into the status record; validation errors retain record/field details.

If the process crashes or PostgreSQL becomes unreachable, recording failure may
also fail and a batch can remain `processing`. A lost COMMIT response requires
inspecting the batch before retrying; the importer does not label it failed or
blindly create a replacement. Retry with the same ID; a processing batch still
requires inspection. Crash recovery and S3 object identity binding remain pending.

The PK `(batch_id,user_id)` preserves each upload's profiles. There is no global
user update policy. Repeated IDs across batches and repeated emails are allowed.
Database constraints repeat the basic numeric/category invariants as a backstop.

Integration tests use a randomly named schema and remove it afterward. They prove
late invalid/duplicate rows, a read failure, and a database constraint failure leave
zero profiles after an earlier 250-row insert. They also verify batch snapshots,
exact income storage, repeatable migrations, checksum protection, and optionally
the supplied 10,000-row CSV. Only synthetic fixture imports made via the CLI remain
in the application schema for review.
