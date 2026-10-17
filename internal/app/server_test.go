package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"clickpe/internal/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestUploadPipeline(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal("test database unavailable")
	}
	defer admin.Close(context.Background())
	schema := "test_upload_" + strings.ToLower(rand.Text())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = admin.Exec(context.Background(), "DROP SCHEMA "+quoted+" CASCADE") }()
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test configuration")
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	config.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = database.Migrate(ctx, conn.Conn()); err != nil {
		t.Fatal(err)
	}
	conn.Release()
	s := &Server{Pool: pool, Root: t.TempDir()}
	server := httptest.NewServer(s.Handler())
	defer server.Close()
	call := func(method, path, token string, body io.Reader) (int, map[string]any) {
		t.Helper()
		r, _ := http.NewRequest(method, server.URL+path, body)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		response, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var data map[string]any
		if err = json.NewDecoder(response.Body).Decode(&data); err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, data
	}
	create := func(demo bool) (string, string, string) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"file_name": "profiles.csv", "use_demo_assumptions": demo})
		code, result := call("POST", "/api/uploads", "", bytes.NewReader(body))
		if code != 201 {
			t.Fatalf("create status=%d", code)
		}
		return result["batch_id"].(string), result["token"].(string), result["upload_url"].(string)
	}
	csv := "user_id,name,email,monthly_income,credit_score,employment_status,age\nu1,Demo,demo@example.com,30000,700,Salaried,30\nu2,Other,demo@example.com,25000,650,Self-Employed,40\n"
	id, token, url := create(true)
	if code, _ := call("GET", "/api/uploads/"+id, "wrong", nil); code != 404 {
		t.Fatal("status exposed without capability")
	}
	if code, _ := call("PUT", url, "wrong", strings.NewReader(csv)); code != 404 {
		t.Fatal("file accepted without capability")
	}
	if code, _ := call("PUT", url, token, strings.NewReader(csv)); code != 202 {
		t.Fatalf("upload status=%d", code)
	}
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM import_users`).Scan(&count); err != nil || count != 0 {
		t.Fatal("upload parsed synchronously")
	}
	if code, _ := call("PUT", url, token, strings.NewReader("replacement")); code != 409 {
		t.Fatal("immutable upload overwritten")
	}
	if attempted, err := s.ProcessOnce(ctx, config.ConnConfig.ConnString()); err != nil || !attempted {
		t.Fatalf("worker=%t error=%v", attempted, err)
	}
	_, state := call("GET", "/api/uploads/"+id, token, nil)
	if state["ingestion_status"] != "ingested" || state["accepted_rows"] != float64(2) {
		t.Fatalf("state=%v", state)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO loan_products(product_id,lender,product_name,employment_scope,current_version_hash) VALUES('test','Test','Test','all','v1'); INSERT INTO product_rule_versions VALUES('test','v1','test',100,200,'[]','{}',now())`); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `SELECT accept_matching_run('users.ingested:' || $1,$1)`, id); err != nil {
		t.Fatal(err)
	}
	var demo bool
	if err = pool.QueryRow(ctx, `SELECT requested_demo_assumptions FROM matching_runs WHERE batch_id=$1`, id).Scan(&demo); err != nil || !demo {
		t.Fatal("upload policy lost")
	}
	_, beforePage := call("GET", "/api/uploads/"+id, token, nil)
	if beforePage["matching_progress"].(map[string]any)["users_scanned"] != float64(0) {
		t.Fatal("unprocessed run has progress")
	}
	if _, err = pool.Exec(ctx, `INSERT INTO matching_pages(run_id,page_number,after_user_id,next_user_id,page_size,users_scanned,candidate_count,has_more,payload_hash) VALUES('matching:' || $1,1,NULL,'u1',1,1,1,true,'test')`, id); err != nil {
		t.Fatal(err)
	}
	_, duringPage := call("GET", "/api/uploads/"+id, token, nil)
	progress := duringPage["matching_progress"].(map[string]any)
	if progress["users_scanned"] != float64(1) || progress["pairs_considered"] != float64(1) {
		t.Fatal("committed page progress not exposed")
	}
	evaluation := `{"known_criteria_passed":true,"passed_checks":[{"field":"age","outcome":"pass"}],"missing_facts":[{"field":"work_experience_years","issue_type":"missing_fact"}],"source_issues":[{"field":"monthly_income_paise","issue_type":"source_conflict","conflict":{"status":"unresolved"},"interpretation":{"explanation":"Published claims disagree","model":"openai/gpt-4.1-mini"}}],"outstanding_requirements":[],"preferences":[],"unpublished_criteria":[{"field":"credit_score"}]}`
	if _, err = pool.Exec(ctx, `INSERT INTO match_evaluations(run_id,page_number,user_id,product_id,version_hash,evaluator_version,status,evaluation) VALUES('matching:' || $1,1,'u1','test','v1','deterministic-v2','conditional_candidate',$2::jsonb);
`, id, evaluation); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO matches(match_id,run_id,user_id,product_id,version_hash,status,evaluation) VALUES('test-match','matching:' || $1,'u1','test','v1','conditional_candidate',$2::jsonb)`, id, evaluation); err != nil {
		t.Fatal(err)
	}
	_, results := call("GET", "/api/uploads/"+id, token, nil)
	match := results["matches"].([]any)[0].(map[string]any)
	if match["known_criteria_passed"] != true || len(match["missing_facts"].([]any)) != 1 || len(match["source_issues"].([]any)) != 1 || len(match["unpublished_criteria"].([]any)) != 1 || len(match["passed_checks"].([]any)) != 1 {
		t.Fatal("matching result dimensions lost in status response")
	}
	issue := match["source_issues"].([]any)[0].(map[string]any)
	if issue["interpretation"].(map[string]any)["explanation"] != "Published claims disagree" {
		t.Fatal("cached interpretation not exposed with source issue")
	}
	if _, err = pool.Exec(ctx, `INSERT INTO loan_products(product_id,lender,product_name,employment_scope,current_version_hash)
 SELECT 'p'||lpad(n::text,2,'0'),'Test','Product '||n,'all','v1' FROM generate_series(1,22) n;
 INSERT INTO product_rule_versions SELECT product_id,'v1','test',100,200,'[]','{}',now() FROM loan_products WHERE product_id<>'test'`); err != nil {
		t.Fatal(err)
	}
	pagingID, pagingToken, pagingURL := create(false)
	if code, _ := call("PUT", pagingURL, pagingToken, strings.NewReader(csv)); code != 202 {
		t.Fatal("pagination fixture upload failed")
	}
	if attempted, err := s.ProcessOnce(ctx, config.ConnConfig.ConnString()); err != nil || !attempted {
		t.Fatal("pagination fixture import failed")
	}
	if _, err = pool.Exec(ctx, `SELECT accept_matching_run('users.ingested:' || $1,$1)`, pagingID); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT s.use_demo_assumptions AND r.requested_demo_assumptions FROM upload_sessions s JOIN matching_runs r USING(batch_id) WHERE batch_id=$1`, pagingID).Scan(&demo); err != nil || !demo {
		t.Fatal("legacy client false disabled the configured assumptions")
	}
	if _, err = pool.Exec(ctx, `INSERT INTO matching_pages(run_id,page_number,after_user_id,next_user_id,page_size,users_scanned,candidate_count,has_more,payload_hash) VALUES('matching:' || $1,1,NULL,'u2',250,2,46,false,'test')`, pagingID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO match_evaluations(run_id,page_number,user_id,product_id,version_hash,evaluator_version,status,evaluation)
 SELECT rp.run_id,1,u.user_id,rp.product_id,rp.version_hash,'deterministic-v3','checked_rules_passed',$2::jsonb FROM run_products rp JOIN matching_runs r USING(run_id) JOIN import_users u USING(batch_id) WHERE r.batch_id=$1`, pagingID, evaluation); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO matches(match_id,run_id,user_id,product_id,version_hash,status,evaluation)
 SELECT run_id||':'||user_id||':'||product_id,run_id,user_id,product_id,version_hash,status,evaluation FROM match_evaluations WHERE run_id='matching:' || $1`, pagingID); err != nil {
		t.Fatal(err)
	}
	path := "/api/uploads/" + pagingID
	seen := map[string]bool{}
	var lastUser, lastProduct, previousPair string
	for page := 0; page < 3; page++ {
		cursor := ""
		if page > 0 {
			cursor = "?after_user_id=" + lastUser + "&after_product_id=" + lastProduct
		}
		code, result := call("GET", path+cursor, pagingToken, nil)
		if code != 200 || result["match_page_size"] != float64(20) || result["has_more_matches"] != (page < 2) {
			t.Fatalf("invalid pagination metadata on page %d: %v", page, result)
		}
		rows := result["matches"].([]any)
		want := 20
		if page == 2 {
			want = 6
		}
		if len(rows) != want {
			t.Fatalf("page %d: got %d matches, want %d", page, len(rows), want)
		}
		for _, row := range rows {
			match := row.(map[string]any)
			lastUser, lastProduct = match["user_id"].(string), match["product_id"].(string)
			pair := lastUser + ":" + lastProduct
			if seen[pair] || (previousPair != "" && pair <= previousPair) {
				t.Fatal("pagination repeated or reordered a match")
			}
			seen[pair], previousPair = true, pair
		}
	}
	if len(seen) != 46 {
		t.Fatal("pagination skipped matches")
	}
	_, end := call("GET", path+"?after_user_id="+lastUser+"&after_product_id="+lastProduct, pagingToken, nil)
	if len(end["matches"].([]any)) != 0 || end["has_more_matches"] != false {
		t.Fatal("pagination did not terminate")
	}
	_, firstAgain := call("GET", path, pagingToken, nil)
	if len(firstAgain["matches"].([]any)) != 20 || firstAgain["matches"].([]any)[0].(map[string]any)["product_id"] != "p01" {
		t.Fatal("returning to the first page changed its results")
	}
	if code, _ := call("GET", path+"?after_user_id=u1", pagingToken, nil); code != 400 {
		t.Fatal("partial cursor accepted")
	}
	if code, _ := call("GET", path+"?after_user_id=u1&after_product_id=p20", token, nil); code != 404 {
		t.Fatal("pagination exposed another batch")
	}
	_, original := call("GET", "/api/uploads/"+id+"?after_user_id=u1&after_product_id=p20", token, nil)
	if len(original["matches"].([]any)) != 1 {
		t.Fatal("pagination mixed batch results")
	}
	omittedBody := strings.NewReader(`{"file_name":"defaults.csv"}`)
	code, omitted := call("POST", "/api/uploads", "", omittedBody)
	if code != 201 {
		t.Fatal("upload without assumption setting rejected")
	}
	if err = pool.QueryRow(ctx, `SELECT use_demo_assumptions FROM upload_sessions WHERE batch_id=$1`, omitted["batch_id"]).Scan(&demo); err != nil || !demo {
		t.Fatal("omitted assumption setting did not default to enabled")
	}
	badID, badToken, badURL := create(false)
	if code, _ := call("PUT", badURL, badToken, strings.NewReader(csv+"u3,Bad,bad@example.com,30000,invalid,Salaried,30\n")); code != 202 {
		t.Fatal("invalid file not queued")
	}
	if _, err = s.ProcessOnce(ctx, config.ConnConfig.ConnString()); err == nil {
		t.Fatal("expected invalid CSV rejection")
	}
	_, badState := call("GET", "/api/uploads/"+badID, badToken, nil)
	if badState["ingestion_status"] != "failed" || badState["accepted_rows"] != float64(0) {
		t.Fatalf("failed state=%v", badState)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM import_users WHERE batch_id=$1`, badID).Scan(&count); err != nil || count != 0 {
		t.Fatal("invalid import left profiles")
	}
	recoveredID, _, _ := create(false)
	dir := filepath.Join(s.Root, "local-uploads", "incoming", recoveredID)
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "users.csv"), []byte(csv), 0600); err != nil {
		t.Fatal(err)
	}
	if attempted, err := s.ProcessOnce(ctx, config.ConnConfig.ConnString()); err != nil || !attempted {
		t.Fatalf("orphan recovery=%t error=%v", attempted, err)
	}
	_, largeToken, largeURL := create(false)
	if code, _ := call("PUT", largeURL, largeToken, io.LimitReader(strings.NewReader(strings.Repeat("x", MaxUpload+1)), MaxUpload+1)); code != 413 {
		t.Fatal("oversized upload accepted")
	}
	r, _ := http.NewRequest("POST", server.URL+"/api/uploads", strings.NewReader(`{"file_name":"x.csv"}`))
	r.Header.Set("Origin", "https://evil.example")
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 403 {
		t.Fatal("foreign origin accepted")
	}
}
