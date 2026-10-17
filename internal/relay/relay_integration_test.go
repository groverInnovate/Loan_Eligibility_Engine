package relay

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clickpe/internal/database"
	"clickpe/internal/ingestion"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRelayPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL for relay integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal("cannot connect to test PostgreSQL")
	}
	defer admin.Close(context.Background())
	schema := "test_relay_" + strings.ToLower(rand.Text())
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
		t.Fatal("invalid test database configuration")
	}
	cfg.RuntimeParams["search_path"] = schema
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	receiver, err := pgx.ConnectConfig(ctx, cfg.Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer receiver.Close(context.Background())
	if err := database.Migrate(ctx, conn); err != nil {
		t.Fatal(err)
	}

	if _, err := conn.Exec(ctx, `INSERT INTO loan_products VALUES ('relay-test','Test lender','Test product','Salaried','v1',now());
		INSERT INTO product_rule_versions VALUES ('relay-test','v1','test-v1',1000,2000,'[]','{}',now())`); err != nil {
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
	var receiptSQL string
	for _, node := range workflow.Nodes {
		if node.Name == "Accept Matching Run" {
			receiptSQL = node.Parameters.Query
		}
	}
	if receiptSQL == "" {
		t.Fatal("workflow is missing receipt SQL")
	}
	const token = "test-webhook-token"
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Clickpe-Token") != token {
			http.Error(w, "unauthorized", 401)
			return
		}
		requests.Add(1)
		var event Event
		if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
			http.Error(w, "invalid event", 400)
			return
		}
		var id, batch string
		var accepted bool
		var runID *string
		if err := receiver.QueryRow(ctx, receiptSQL, event.EventID, event.BatchID).Scan(&id, &batch, &accepted, &runID); err != nil {
			t.Errorf("receipt SQL: %v", err)
			http.Error(w, "database error", 500)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"event_id": id, "batch_id": batch, "accepted": accepted})
	}))
	defer server.Close()
	newEvent := func(t *testing.T) string {
		t.Helper()
		id := rand.Text()
		csv := "user_id,name,email,monthly_income,credit_score,employment_status,age\n" +
			"user-1,Demo User,demo@example.com,25000,700,Salaried,25\n"
		if _, err := ingestion.Import(ctx, conn, id, strings.NewReader(csv)); err != nil {
			t.Fatal(err)
		}
		return "users.ingested:" + id
	}
	assertReceipt := func(t *testing.T, eventID string, wantAttempts int) {
		t.Helper()
		var receipts, attempts int
		var delivered bool
		err := conn.QueryRow(ctx, `SELECT delivered_at IS NOT NULL,attempt_count,
			(SELECT count(*) FROM ingestion_receipts WHERE event_id=$1)
			FROM outbox_events WHERE event_id=$1`, eventID).Scan(&delivered, &attempts, &receipts)
		if err != nil || !delivered || receipts != 1 || attempts != wantAttempts {
			t.Fatalf("delivered=%t receipts=%d attempts=%d error=%v", delivered, receipts, attempts, err)
		}
	}

	t.Run("pool replaces disconnected connection", func(t *testing.T) {
		poolConfig, err := pgxpool.ParseConfig(dsn)
		if err != nil {
			t.Fatal(err)
		}
		poolConfig.ConnConfig.RuntimeParams["search_path"] = schema
		poolConfig.MaxConns = 1
		pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		stale, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := stale.Conn().Close(ctx); err != nil {
			t.Fatal(err)
		}
		stale.Release()
		id := newEvent(t)
		if attempted, err := DispatchPooled(ctx, pool, server.URL, token); err != nil || !attempted {
			t.Fatalf("reconnected delivery=%t error=%v", attempted, err)
		}
		assertReceipt(t, id, 1)
	})

	t.Run("delivery and duplicate acknowledgment", func(t *testing.T) {
		id := newEvent(t)
		if attempted, err := DispatchOnce(ctx, conn, server.URL, token); err != nil || !attempted {
			t.Fatalf("attempted=%t error=%v", attempted, err)
		}
		assertReceipt(t, id, 1)
		if attempted, err := DispatchOnce(ctx, conn, server.URL, token); err != nil || attempted {
			t.Fatalf("delivered event retried: %t %v", attempted, err)
		}
		// Simulate a lost local delivery marker after durable receipt.
		if _, err := conn.Exec(ctx, `UPDATE outbox_events SET delivered_at=NULL WHERE event_id=$1`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := DispatchOnce(ctx, conn, server.URL, token); err != nil {
			t.Fatal(err)
		}
		assertReceipt(t, id, 2)
	})

	t.Run("unavailable endpoint backs off then retries", func(t *testing.T) {
		id := newEvent(t)
		unavailable := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		unavailable.Close()
		if attempted, err := DispatchOnce(ctx, conn, unavailable.URL, token); err == nil || !attempted {
			t.Fatalf("attempted=%t error=%v", attempted, err)
		}
		var pending, deferred, released bool
		var attempts int
		if err := conn.QueryRow(ctx, `SELECT delivered_at IS NULL,next_attempt_at>now(),claim_token IS NULL,attempt_count
			FROM outbox_events WHERE event_id=$1`, id).Scan(&pending, &deferred, &released, &attempts); err != nil {
			t.Fatal(err)
		}
		if !pending || !deferred || !released || attempts != 1 {
			t.Fatal("failed request was not retained for retry")
		}
		before := requests.Load()
		if attempted, err := DispatchOnce(ctx, conn, server.URL, token); err != nil || attempted {
			t.Fatalf("backoff ignored: %t %v", attempted, err)
		}
		if requests.Load() != before {
			t.Fatal("request sent during backoff")
		}
		if _, err := conn.Exec(ctx, `UPDATE outbox_events SET next_attempt_at=now() WHERE event_id=$1`, id); err != nil {
			t.Fatal(err)
		}
		if attempted, err := DispatchOnce(ctx, conn, server.URL, token); err != nil || !attempted {
			t.Fatalf("retry: %t %v", attempted, err)
		}
		assertReceipt(t, id, 2)
	})

	t.Run("wrong acknowledgment is not delivered", func(t *testing.T) {
		id := newEvent(t)
		wrong := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"accepted":true,"event_id":"wrong","batch_id":"wrong"}`)
		}))
		defer wrong.Close()
		if _, err := DispatchOnce(ctx, conn, wrong.URL, token); err == nil {
			t.Fatal("accepted wrong event acknowledgment")
		}
		var delivered bool
		if err := conn.QueryRow(ctx, `SELECT delivered_at IS NOT NULL FROM outbox_events WHERE event_id=$1`, id).Scan(&delivered); err != nil {
			t.Fatal(err)
		}
		if delivered {
			t.Fatal("incorrectly marked delivered")
		}
	})
}
