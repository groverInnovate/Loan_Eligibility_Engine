package ingestion

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"testing"
	"time"

	"clickpe/internal/database"
	"github.com/jackc/pgx/v5"
)

// These tests require real PostgreSQL and use a fresh, isolated schema. Cleanup
// drops only that randomly generated test schema, never application tables.
func TestImportPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration checks")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal("cannot connect to test database")
	}
	defer admin.Close(context.Background())
	schema := "test_import_" + strings.ToLower(rand.Text())
	quotedSchema := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+quotedSchema+" CASCADE"); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	}()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test configuration")
	}
	cfg.RuntimeParams["search_path"] = schema
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal("cannot connect to isolated test schema")
	}
	defer conn.Close(context.Background())

	t.Run("migration is repeatable", func(t *testing.T) {
		if err := database.Migrate(ctx, conn); err != nil {
			t.Fatal(err)
		}
		if err := database.Migrate(ctx, conn); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil || n != 15 {
			t.Fatalf("migrations=%d error=%v", n, err)
		}
	})
	// Do not continue with missing tables if the migration subtest failed.
	if t.Failed() {
		return
	}

	t.Run("valid batch and repeated user IDs across imports", func(t *testing.T) {
		for range 2 {
			result, err := Import(ctx, conn, rand.Text(), strings.NewReader(profileCSV(251)))
			if err != nil || result.AcceptedRows != 251 {
				t.Fatalf("result=%+v error=%v", result, err)
			}
			assertBatch(t, ctx, conn, result.BatchID, "ingested", 251, 251, 251)
			var income int64
			if err := conn.QueryRow(ctx, `SELECT monthly_income_paise FROM import_users WHERE batch_id=$1 AND user_id='user-0'`, result.BatchID).Scan(&income); err != nil || income != 2500050 {
				t.Fatalf("income=%d error=%v", income, err)
			}
		}
	})

	t.Run("outbox insert failure rolls back profiles and completion", func(t *testing.T) {
		if _, err := conn.Exec(ctx, `ALTER TABLE outbox_events ADD CONSTRAINT test_outbox_failure CHECK (false) NOT VALID`); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := conn.Exec(ctx, `ALTER TABLE outbox_events DROP CONSTRAINT test_outbox_failure`); err != nil {
				t.Error(err)
			}
		}()
		result, err := Import(ctx, conn, rand.Text(), strings.NewReader(profileCSV(251)))
		if err == nil {
			t.Fatal("expected outbox rejection")
		}
		assertBatch(t, ctx, conn, result.BatchID, "failed", 0, 251, 0)
	})

	t.Run("local SQS S3 event duplicate delivery", func(t *testing.T) {
		event, err := os.ReadFile("testdata/sqs-s3.json")
		if err != nil {
			t.Fatal(err)
		}
		root, err := os.OpenRoot("testdata/objects")
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		for delivery := 0; delivery < 2; delivery++ {
			input := strings.ReplaceAll(string(event), "local-message-001", fmt.Sprintf("delivery-%d", delivery))
			results, err := HandleSQSEvent(ctx, conn, strings.NewReader(input), func(bucket, key string) (io.ReadCloser, error) {
				return root.Open(path.Join(bucket, key))
			})
			if err != nil || len(results) != 1 || results[0].BatchID != "local-event-001" || results[0].AcceptedRows != 2 {
				t.Fatalf("results=%v error=%v", results, err)
			}
		}
		assertBatch(t, ctx, conn, "local-event-001", "ingested", 2, 2, 2)
		var batches int
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM import_batches WHERE batch_id='local-event-001'`).Scan(&batches); err != nil || batches != 1 {
			t.Fatalf("batches=%d error=%v", batches, err)
		}
	})

	t.Run("local event preserves whole import rollback", func(t *testing.T) {
		id := rand.Text()
		input := sqsJSON(t, s3Body(t, "demo-bucket", "incoming/"+id+"/users.csv"))
		_, err := HandleSQSEvent(ctx, conn, strings.NewReader(input), func(string, string) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader(profileCSV(251) + "bad,Demo,demo@example.com,25000,700,Salaried,invalid\n")), nil
		})
		if err == nil {
			t.Fatal("expected invalid CSV failure")
		}
		assertBatch(t, ctx, conn, id, "failed", 0, 251, 0)
	})

	t.Run("same batch twice does not duplicate anything", func(t *testing.T) {
		id := rand.Text()
		first, err := Import(ctx, conn, id, strings.NewReader(profileCSV(251)))
		if err != nil {
			t.Fatal(err)
		}
		var firstEventID string
		if err := conn.QueryRow(ctx, `SELECT event_id FROM outbox_events WHERE batch_id=$1`, id).Scan(&firstEventID); err != nil {
			t.Fatal(err)
		}
		second, err := Import(ctx, conn, id, failingReader{})
		if err != nil || second != first {
			t.Fatalf("first=%+v second=%+v error=%v", first, second, err)
		}
		assertBatch(t, ctx, conn, id, "ingested", 251, 251, 251)
		var replayEventID string
		if err := conn.QueryRow(ctx, `SELECT event_id FROM outbox_events WHERE batch_id=$1`, id).Scan(&replayEventID); err != nil {
			t.Fatal(err)
		}
		if replayEventID != firstEventID {
			t.Fatal("duplicate delivery replaced the event")
		}
		var batches int
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM import_batches WHERE batch_id=$1`, id).Scan(&batches); err != nil || batches != 1 {
			t.Fatalf("batches=%d error=%v", batches, err)
		}
	})

	t.Run("failed batch replay preserves failure", func(t *testing.T) {
		id := rand.Text()
		first, firstErr := Import(ctx, conn, id, strings.NewReader(header))
		second, secondErr := Import(ctx, conn, id, failingReader{})
		if firstErr == nil || secondErr == nil || firstErr.Error() != secondErr.Error() || first != second {
			t.Fatalf("first=%+v/%v second=%+v/%v", first, firstErr, second, secondErr)
		}
		assertBatch(t, ctx, conn, id, "failed", 0, 0, 0)
	})

	t.Run("active batches are fenced and abandoned processing resumes", func(t *testing.T) {
		id := rand.Text()
		if _, err := conn.Exec(ctx, `INSERT INTO import_batches (batch_id) VALUES ($1)`, id); err != nil {
			t.Fatal(err)
		}
		other, err := pgx.ConnectConfig(ctx, cfg.Copy())
		if err != nil {
			t.Fatal(err)
		}
		defer other.Close(context.Background())
		if _, err := other.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1,0))`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := Import(ctx, conn, id, failingReader{}); !errors.Is(err, ErrBatchInProgress) {
			t.Fatalf("expected active batch protection: %v", err)
		}
		if _, err := other.Exec(ctx, `SELECT pg_advisory_unlock(hashtextextended($1,0))`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := Import(ctx, conn, id, strings.NewReader(profileCSV(2))); err != nil {
			t.Fatal(err)
		}
		assertBatch(t, ctx, conn, id, "ingested", 2, 2, 2)
	})

	t.Run("concurrent deliveries do not duplicate profiles", func(t *testing.T) {
		other, err := pgx.ConnectConfig(ctx, cfg.Copy())
		if err != nil {
			t.Fatal("cannot connect second importer")
		}
		defer other.Close(context.Background())
		id := rand.Text()
		start := make(chan struct{})
		type outcome struct {
			result ImportResult
			err    error
		}
		outcomes := make(chan outcome, 2)
		for _, worker := range []*pgx.Conn{conn, other} {
			go func(c *pgx.Conn) {
				<-start
				result, err := Import(ctx, c, id, strings.NewReader(profileCSV(251)))
				outcomes <- outcome{result, err}
			}(worker)
		}
		close(start)
		successes := 0
		for range 2 {
			got := <-outcomes
			if got.err == nil {
				successes++
				if got.result.AcceptedRows != 251 {
					t.Errorf("unexpected result: %+v", got.result)
				}
			} else if !errors.Is(got.err, ErrBatchInProgress) {
				t.Errorf("unexpected error: %v", got.err)
			}
		}
		if successes == 0 {
			t.Fatal("no importer succeeded")
		}
		assertBatch(t, ctx, conn, id, "ingested", 251, 251, 251)
	})

	t.Run("blank batch ID rejected", func(t *testing.T) {
		if _, err := Import(ctx, conn, "  ", failingReader{}); err == nil {
			t.Fatal("expected batch ID error")
		}
	})

	t.Run("late invalid row rolls back flushed inserts", func(t *testing.T) {
		// 250 rows have already been sent in an INSERT when row 253 fails.
		input := profileCSV(251) + "bad,Demo,demo@example.com,25000,700,Salaried,invalid\n"
		result, err := Import(ctx, conn, rand.Text(), strings.NewReader(input))
		var validation *ValidationError
		if !errors.As(err, &validation) || validation.Record != 253 || validation.Field != "age" || result.AcceptedRows != 0 {
			t.Fatalf("result=%+v error=%v", result, err)
		}
		assertBatch(t, ctx, conn, result.BatchID, "failed", 0, 251, 0)
		var summary, field string
		var record int
		if err := conn.QueryRow(ctx, `SELECT error_summary,error_record,error_field FROM import_batches WHERE batch_id=$1`, result.BatchID).Scan(&summary, &record, &field); err != nil {
			t.Fatal(err)
		}
		if record != 253 || field != "age" || !strings.Contains(summary, "age") {
			t.Fatalf("bad error summary: %q", summary)
		}
	})

	t.Run("late duplicate ID rolls back flushed inserts", func(t *testing.T) {
		input := profileCSV(251) + "user-0,Demo,demo@example.com,25000,700,Salaried,25\n"
		result, err := Import(ctx, conn, rand.Text(), strings.NewReader(input))
		if err == nil {
			t.Fatal("expected duplicate failure")
		}
		assertBatch(t, ctx, conn, result.BatchID, "failed", 0, 251, 0)
	})

	t.Run("database rejection rolls back earlier inserts", func(t *testing.T) {
		// A temporary test-only constraint forces a DB error in the final insert.
		if _, err := conn.Exec(ctx, `ALTER TABLE import_users ADD CONSTRAINT test_rejection CHECK (user_id <> 'user-250') NOT VALID`); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := conn.Exec(ctx, `ALTER TABLE import_users DROP CONSTRAINT test_rejection`); err != nil {
				t.Error(err)
			}
		}()
		result, err := Import(ctx, conn, rand.Text(), strings.NewReader(profileCSV(251)))
		if err == nil {
			t.Fatal("expected database rejection")
		}
		assertBatch(t, ctx, conn, result.BatchID, "failed", 0, 251, 0)
	})

	t.Run("empty import retains failed batch", func(t *testing.T) {
		result, err := Import(ctx, conn, rand.Text(), strings.NewReader(header))
		if err == nil {
			t.Fatal("expected empty import failure")
		}
		assertBatch(t, ctx, conn, result.BatchID, "failed", 0, 0, 0)
	})

	t.Run("input failure rolls back earlier inserts", func(t *testing.T) {
		input := io.MultiReader(strings.NewReader(profileCSV(251)), failingReader{})
		result, err := Import(ctx, conn, rand.Text(), input)
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("expected input error: %v", err)
		}
		assertBatch(t, ctx, conn, result.BatchID, "processing", 0, 0, 0)
		retried, err := Import(ctx, conn, result.BatchID, strings.NewReader(profileCSV(251)))
		if err != nil || retried.AcceptedRows != 251 {
			t.Fatalf("retry=%+v error=%v", retried, err)
		}
		assertBatch(t, ctx, conn, result.BatchID, "ingested", 251, 251, 251)
	})

	t.Run("transient database failure retries the same batch", func(t *testing.T) {
		_, err := conn.Exec(ctx, `CREATE FUNCTION reject_transient() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'temporary failure' USING ERRCODE='40001'; END $$;
		CREATE TRIGGER reject_transient BEFORE INSERT ON import_users FOR EACH ROW EXECUTE FUNCTION reject_transient()`)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Exec(ctx, `DROP TRIGGER IF EXISTS reject_transient ON import_users; DROP FUNCTION IF EXISTS reject_transient()`)
		result, err := Import(ctx, conn, rand.Text(), strings.NewReader(profileCSV(251)))
		if err == nil {
			t.Fatal("expected transient failure")
		}
		assertBatch(t, ctx, conn, result.BatchID, "processing", 0, 0, 0)
		if _, err := conn.Exec(ctx, `DROP TRIGGER reject_transient ON import_users`); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if _, err := Import(ctx, conn, result.BatchID, strings.NewReader(profileCSV(251))); err != nil {
				t.Fatal(err)
			}
		}
		assertBatch(t, ctx, conn, result.BatchID, "ingested", 251, 251, 251)
	})

	t.Run("sample 10000 profiles", func(t *testing.T) {
		path := os.Getenv("CLICKPE_SAMPLE_CSV")
		if path == "" {
			t.Skip("set CLICKPE_SAMPLE_CSV for supplied dataset check")
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		result, err := Import(ctx, conn, rand.Text(), f)
		if err != nil || result.AcceptedRows != 10000 {
			t.Fatalf("result=%+v error=%v", result, err)
		}
		assertBatch(t, ctx, conn, result.BatchID, "ingested", 10000, 10000, 10000)
	})

	t.Run("applied migration changes are rejected", func(t *testing.T) {
		var original string
		if err := conn.QueryRow(ctx, `SELECT checksum FROM schema_migrations WHERE version='001_imports.sql'`).Scan(&original); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, `UPDATE schema_migrations SET checksum='modified' WHERE version='001_imports.sql'`); err != nil {
			t.Fatal(err)
		}
		if err := database.Migrate(ctx, conn); err == nil {
			t.Fatal("expected checksum failure")
		}
		if _, err := conn.Exec(ctx, `UPDATE schema_migrations SET checksum=$1 WHERE version='001_imports.sql'`, original); err != nil {
			t.Fatal(err)
		}
	})
}

func profileCSV(n int) string {
	var input strings.Builder
	input.WriteString(header)
	for i := 0; i < n; i++ {
		fmt.Fprintf(&input, "user-%d,Demo User,demo@example.com,25000.50,700,Salaried,25\n", i)
	}
	return input.String()
}

func assertBatch(t *testing.T, ctx context.Context, conn *pgx.Conn, id, wantStatus string, wantAccepted, wantValidated, wantUsers int) {
	t.Helper()
	var status string
	var accepted, validated, users int
	var finished bool
	err := conn.QueryRow(ctx, `SELECT b.status,b.accepted_rows,b.validated_rows,b.finished_at IS NOT NULL,
		(SELECT count(*) FROM import_users u WHERE u.batch_id=b.batch_id)
		FROM import_batches b WHERE b.batch_id=$1`, id).Scan(&status, &accepted, &validated, &finished, &users)
	if err != nil {
		t.Fatal(err)
	}
	if status != wantStatus || accepted != wantAccepted || validated != wantValidated || users != wantUsers || finished != (wantStatus != "processing") {
		t.Fatalf("status=%s accepted=%d validated=%d users=%d finished=%t", status, accepted, validated, users, finished)
	}
	var events, pending int
	if err := conn.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE delivered_at IS NULL)
		FROM outbox_events WHERE batch_id=$1 AND event_type='users.ingested'`, id).Scan(&events, &pending); err != nil {
		t.Fatal(err)
	}
	wantEvents := 0
	if wantStatus == "ingested" {
		wantEvents = 1
	}
	if events != wantEvents || pending != wantEvents {
		t.Fatalf("events=%d pending=%d want=%d", events, pending, wantEvents)
	}
}
