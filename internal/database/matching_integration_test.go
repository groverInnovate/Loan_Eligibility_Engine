package database_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"clickpe/internal/database"
	"github.com/jackc/pgx/v5"
)

func TestMatchingAcceptancePostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL for matching integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal("cannot connect to test PostgreSQL")
	}
	defer admin.Close(context.Background())
	schema := "test_matching_" + strings.ToLower(rand.Text())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test configuration")
	}
	cfg.RuntimeParams["search_path"] = schema
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	if err := database.Migrate(ctx, conn); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../n8n/workflows/ingestion-receipt.json")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Nodes []struct {
			Name       string
			Parameters struct{ Query string }
		}
	}
	if err := json.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	var acceptSQL string
	for _, node := range workflow.Nodes {
		if node.Name == "Accept Matching Run" {
			acceptSQL = node.Parameters.Query
		}
	}
	if acceptSQL == "" {
		t.Fatal("missing matching acceptance query")
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	batch := func(id, status string) {
		t.Helper()
		exec(`INSERT INTO import_batches (batch_id) VALUES ($1)`, id)
		switch status {
		case "ingested":
			exec(`INSERT INTO import_users VALUES ($1,'user-1','Demo','demo@example.com',3000000,700,'Salaried',30)`, id)
			exec(`UPDATE import_batches SET status='ingested',accepted_rows=1,validated_rows=1,finished_at=now() WHERE batch_id=$1`, id)
		case "failed":
			exec(`UPDATE import_batches SET status='failed',error_summary='Invalid CSV',finished_at=now() WHERE batch_id=$1`, id)
		}
		exec(`INSERT INTO outbox_events (event_id,event_type,batch_id) VALUES ('users.ingested:' || $1,'users.ingested',$1)`, id)
	}
	accept := func(eventID, batchID string) (string, bool, error) {
		var event, batch string
		var accepted bool
		var run *string
		err := conn.QueryRow(ctx, acceptSQL, eventID, batchID).Scan(&event, &batch, &accepted, &run)
		if err != nil {
			return "", false, err
		}
		if event != eventID || batch != batchID || accepted != (run != nil) {
			t.Fatal("invalid matching acknowledgment")
		}
		if run == nil {
			return "", accepted, nil
		}
		return *run, accepted, nil
	}
	assertCounts := func(batchID string, receipts, runs, products int) {
		t.Helper()
		var gotReceipts, gotRuns, gotProducts int
		err := conn.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM ingestion_receipts WHERE batch_id=$1),
			(SELECT count(*) FROM matching_runs WHERE batch_id=$1),
			(SELECT count(*) FROM run_products JOIN matching_runs USING(run_id) WHERE batch_id=$1)`, batchID).Scan(&gotReceipts, &gotRuns, &gotProducts)
		if err != nil || gotReceipts != receipts || gotRuns != runs || gotProducts != products {
			t.Fatalf("counts=%d/%d/%d want=%d/%d/%d error=%v", gotReceipts, gotRuns, gotProducts, receipts, runs, products, err)
		}
	}

	t.Run("no products defers acceptance", func(t *testing.T) {
		batch("waiting", "ingested")
		if _, accepted, err := accept("users.ingested:waiting", "waiting"); err != nil || accepted {
			t.Fatalf("accepted=%t error=%v", accepted, err)
		}
		assertCounts("waiting", 0, 0, 0)
	})

	exec(`INSERT INTO loan_products (product_id,lender,product_name,employment_scope,current_version_hash)
		SELECT p,p,'Personal Loan','Salaried','v1' FROM unnest(ARRAY['icici','hdfc','bajaj']) p;
		INSERT INTO product_rule_versions
		SELECT product_id,'v1','test-v1',1000,2000,
		'[ {"field":"monthly_income_paise","classification":"unknown","value":null,"conflict":{"status":"unresolved"}} ]'::jsonb,
		'{"eligibility":{"url":"https://example.com/eligibility","excerpt":"Original evidence"}}'::jsonb,now() FROM loan_products`)

	t.Run("duplicate delivery and existing receipts", func(t *testing.T) {
		batch("duplicate", "ingested")
		exec(`INSERT INTO ingestion_receipts (event_id,batch_id) VALUES ('users.ingested:duplicate','duplicate')`)
		for range 2 {
			run, accepted, err := accept("users.ingested:duplicate", "duplicate")
			if err != nil || !accepted || run != "matching:duplicate" {
				t.Fatalf("run=%s accepted=%t error=%v", run, accepted, err)
			}
		}
		assertCounts("duplicate", 1, 1, 3)
		var status string
		if err := conn.QueryRow(ctx, `SELECT status FROM matching_runs WHERE batch_id='duplicate'`).Scan(&status); err != nil || status != "pending" {
			t.Fatalf("status=%s error=%v", status, err)
		}
	})

	t.Run("invalid batches and event mismatch", func(t *testing.T) {
		batch("failed", "failed")
		batch("processing", "processing")
		batch("mismatch", "ingested")
		for _, ids := range [][2]string{{"users.ingested:missing", "missing"}, {"users.ingested:failed", "failed"}, {"users.ingested:processing", "processing"}, {"users.ingested:duplicate", "mismatch"}, {"unknown-event", "mismatch"}} {
			if _, accepted, err := accept(ids[0], ids[1]); err != nil || accepted {
				t.Fatalf("batch=%s accepted=%t error=%v", ids[1], accepted, err)
			}
			assertCounts(ids[1], 0, 0, 0)
		}
	})

	t.Run("snapshot insert failure rolls back receipt and run", func(t *testing.T) {
		batch("rollback", "ingested")
		exec(`UPDATE loan_products SET current_version_hash='missing-version' WHERE product_id='hdfc'`)
		if _, _, err := accept("users.ingested:rollback", "rollback"); err == nil {
			t.Fatal("expected foreign-key failure")
		}
		assertCounts("rollback", 0, 0, 0)
		exec(`UPDATE loan_products SET current_version_hash='v1' WHERE product_id='hdfc'`)
		if _, accepted, err := accept("users.ingested:rollback", "rollback"); err != nil || !accepted {
			t.Fatalf("retry accepted=%t error=%v", accepted, err)
		}
		assertCounts("rollback", 1, 1, 3)
	})

	t.Run("snapshot survives product changes and repeated delivery", func(t *testing.T) {
		exec(`INSERT INTO product_rule_versions SELECT product_id,'v2',extractor_version,interest_min_bps,interest_max_bps,'[]','{}',now()
			FROM product_rule_versions WHERE product_id='hdfc' AND version_hash='v1';
			UPDATE loan_products SET current_version_hash='v2' WHERE product_id='hdfc'`)
		if _, accepted, err := accept("users.ingested:duplicate", "duplicate"); err != nil || !accepted {
			t.Fatalf("accepted=%t error=%v", accepted, err)
		}
		assertCounts("duplicate", 1, 1, 3)
		var preserved bool
		err := conn.QueryRow(ctx, `SELECT rp.version_hash='v1' AND v.rules->0->'conflict'->>'status'='unresolved'
			AND v.evidence->'eligibility'->>'excerpt'='Original evidence'
			FROM run_products rp JOIN product_rule_versions v USING(product_id,version_hash)
			WHERE rp.run_id='matching:duplicate' AND rp.product_id='hdfc'`).Scan(&preserved)
		if err != nil || !preserved {
			t.Fatalf("snapshot preserved=%t error=%v", preserved, err)
		}
		if _, accepted, err := accept("users.ingested:waiting", "waiting"); err != nil || !accepted {
			t.Fatalf("deferred retry accepted=%t error=%v", accepted, err)
		}
		var version string
		if err := conn.QueryRow(ctx, `SELECT version_hash FROM run_products WHERE run_id='matching:waiting' AND product_id='hdfc'`).Scan(&version); err != nil || version != "v2" {
			t.Fatalf("new snapshot version=%s error=%v", version, err)
		}
	})

	t.Run("concurrent deliveries share one run", func(t *testing.T) {
		batch("concurrent", "ingested")
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				other, err := pgx.ConnectConfig(ctx, cfg.Copy())
				if err != nil {
					t.Error(err)
					return
				}
				defer other.Close(context.Background())
				var event, batch string
				var accepted bool
				var run *string
				err = other.QueryRow(ctx, acceptSQL, "users.ingested:concurrent", "concurrent").Scan(&event, &batch, &accepted, &run)
				if err != nil || !accepted || run == nil || *run != "matching:concurrent" {
					t.Errorf("concurrent acceptance=%t run=%v error=%v", accepted, run, err)
				}
			})
		}
		wg.Wait()
		assertCounts("concurrent", 1, 1, 3)
	})
}
