package database_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"clickpe/internal/database"
	"github.com/jackc/pgx/v5"
)

type filterUser struct {
	ID         string `json:"user_id"`
	Age        int    `json:"age"`
	Score      int    `json:"credit_score"`
	Income     int64  `json:"monthly_income_paise"`
	Employment string `json:"employment_status"`
}

type filterPage struct {
	RunFound       bool    `json:"run_found"`
	NextCursor     *string `json:"next_cursor"`
	HasMore        bool    `json:"has_more"`
	UsersScanned   int     `json:"users_scanned"`
	ProductCount   int     `json:"product_count"`
	Pairs          int     `json:"pairs_considered"`
	CandidateCount int     `json:"candidate_count"`
	Candidates     []struct {
		filterUser
		Product string `json:"product_id"`
		Version string `json:"version_hash"`
	} `json:"candidates"`
	Products []struct {
		ID       string           `json:"product_id"`
		Version  string           `json:"version_hash"`
		Rules    []map[string]any `json:"rules"`
		Evidence map[string]any   `json:"evidence"`
	} `json:"products"`
}

func TestPrefilterPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL for pre-filter integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal("cannot connect to test PostgreSQL")
	}
	defer admin.Close(context.Background())
	schema := "test_prefilter_" + strings.ToLower(rand.Text())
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
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	query, err := os.ReadFile("../../n8n/sql/prefilter-page.sql")
	if err != nil {
		t.Fatal(err)
	}
	workflowData, err := os.ReadFile("../../n8n/workflows/prefilter-page.json")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Nodes []struct {
			Name       string
			Parameters struct{ Query string }
		}
	}
	if err := json.Unmarshal(workflowData, &workflow); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, node := range workflow.Nodes {
		if node.Name == "Select Candidate Page" {
			found = node.Parameters.Query == string(query)
		}
	}
	if !found {
		t.Fatal("workflow query differs from SQL source")
	}
	page := func(run string, cursor *string, size int) filterPage {
		t.Helper()
		rows, err := conn.Query(ctx, string(query), run, cursor, size)
		if err != nil {
			t.Fatal(err)
		}
		values, err := pgx.CollectRows(rows, pgx.RowToMap)
		if err != nil || len(values) != 1 {
			t.Fatalf("page rows=%d error=%v", len(values), err)
		}
		data, err := json.Marshal(values[0])
		if err != nil {
			t.Fatal(err)
		}
		var result filterPage
		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}
		if result.CandidateCount != len(result.Candidates) || result.ProductCount != len(result.Products) || result.Pairs != result.UsersScanned*result.ProductCount {
			t.Fatal("inconsistent page counts")
		}
		return result
	}
	products := map[string][]map[string]any{}
	product := func(id, rules string) {
		t.Helper()
		var parsed []map[string]any
		if err := json.Unmarshal([]byte(rules), &parsed); err != nil {
			t.Fatal(err)
		}
		products[id] = parsed
		exec(`INSERT INTO loan_products (product_id,lender,product_name,employment_scope,current_version_hash) VALUES ($1,'Synthetic test lender',$1,'Test scope','v1')`, id)
		exec(`INSERT INTO product_rule_versions VALUES ($1,'v1','test-v1',1000,2000,$2,'{"source":"synthetic"}',now())`, id, rules)
	}
	batch := func(id string, users []filterUser) string {
		t.Helper()
		exec(`INSERT INTO import_batches (batch_id) VALUES ($1)`, id)
		for _, u := range users {
			exec(`INSERT INTO import_users VALUES ($1,$2,'Synthetic User','test@example.com',$3,$4,$5,$6)`, id, u.ID, u.Income, u.Score, u.Employment, u.Age)
		}
		exec(`UPDATE import_batches SET status='ingested',accepted_rows=$2,validated_rows=$2,finished_at=now() WHERE batch_id=$1`, id, len(users))
		exec(`INSERT INTO outbox_events (event_id,event_type,batch_id) VALUES ('users.ingested:' || $1,'users.ingested',$1)`, id)
		var run string
		if err := conn.QueryRow(ctx, `SELECT accept_matching_run('users.ingested:' || $1,$1)`, id).Scan(&run); err != nil {
			t.Fatal(err)
		}
		return run
	}
	product("hdfc", `[
		{"field":"age","operator":"between","min":21,"max":60,"classification":"mandatory"},
		{"field":"employment_status","operator":"equals","value":"Salaried","classification":"mandatory"},
		{"field":"monthly_income_paise","operator":"unspecified","value":null,"classification":"unknown","conflict":{"status":"unresolved"}},
		{"field":"work_experience_years","operator":"at_least","value":2,"classification":"mandatory"}]`)
	t.Run("empty survivor page still advances", func(t *testing.T) {
		users := []filterUser{{"a", 20, 700, 0, "Salaried"}, {"b", 61, 700, 0, "Salaried"}, {"c", 21, 700, 0, "Salaried"}}
		run := batch("empty-page", users)
		first := page(run, nil, 2)
		if first.CandidateCount != 0 || first.UsersScanned != 2 || !first.HasMore || first.NextCursor == nil || *first.NextCursor != "b" {
			t.Fatalf("incorrect empty-survivor page: %+v", first)
		}
		second := page(run, first.NextCursor, 2)
		if second.UsersScanned != 1 || second.CandidateCount != 1 || second.HasMore || second.Candidates[0].ID != "c" {
			t.Fatalf("did not advance: %+v", second)
		}
		last := page(run, second.NextCursor, 2)
		if last.UsersScanned != 0 || last.NextCursor != nil || last.HasMore {
			t.Fatal("empty terminal page incorrect")
		}
	})
	product("icici", `[
		{"field":"age","operator":"between","min":18,"max":58,"classification":"mandatory"},
		{"field":"employment_status","operator":"equals","value":"Salaried","classification":"mandatory"},
		{"field":"credit_score","operator":"at_least","value":700,"classification":"preferred"},
		{"field":"monthly_income_paise","operator":"at_least","value":3000000,"classification":"conditional","condition":"Employer and relationship dependent"}]`)
	product("bajaj", `[
		{"field":"age","operator":"at_least","value":21,"classification":"mandatory"},
		{"field":"credit_score","operator":"at_least","value":650,"classification":"mandatory"},
		{"field":"age_at_maturity","operator":"at_most","value":80,"classification":"mandatory","required_inputs":["requested_tenure_months"]},
		{"field":"employment_status","operator":"in","values":["Salaried","Self-Employed"],"classification":"conditional","unresolved_mapping":["Business"]}]`)
	var users []filterUser
	for _, age := range []int{17, 18, 20, 21, 58, 59, 60, 61, 80, 81} {
		for _, score := range []int{649, 650, 699, 700} {
			for _, employment := range []string{"Salaried", "Self-Employed", "Business"} {
				users = append(users, filterUser{fmt.Sprintf("u%03d", len(users)), age, score, 0, employment})
			}
		}
	}
	run := batch("main", users)
	batch("other", []filterUser{{"u000", 30, 900, 99999999, "Salaried"}, {"foreign", 30, 900, 99999999, "Salaried"}})
	collect := func(run string, size int) []string {
		t.Helper()
		var cursor *string
		var pairs []string
		for pages := 0; ; pages++ {
			if pages > len(users)+1 {
				t.Fatal("pagination did not terminate")
			}
			p := page(run, cursor, size)
			if !p.RunFound {
				t.Fatal("known run not found")
			}
			for _, candidate := range p.Candidates {
				if candidate.Version != "v1" {
					t.Fatal("used a non-snapshot version")
				}
				pairs = append(pairs, candidate.ID+"/"+candidate.Product)
			}
			if !p.HasMore {
				break
			}
			if p.NextCursor == nil || (cursor != nil && *p.NextCursor <= *cursor) {
				t.Fatal("cursor did not advance")
			}
			cursor = p.NextCursor
		}
		sort.Strings(pairs)
		return pairs
	}
	wantPairs := func() []string {
		var result []string
		for _, u := range users {
			for id, rules := range products {
				if referenceSurvives(u, rules) {
					result = append(result, u.ID+"/"+id)
				}
			}
		}
		sort.Strings(result)
		return result
	}
	t.Run("boundaries isolation and pagination match reference", func(t *testing.T) {
		want := wantPairs()
		for _, size := range []int{1, 7, 30, 250} {
			got := collect(run, size)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("page size %d: got %d pairs, want %d; false exclusion or extra pair", size, len(got), len(want))
			}
		}
		p := page("unknown-run", nil, 10)
		if p.RunFound || p.UsersScanned != 0 || p.ProductCount != 0 || p.HasMore {
			t.Fatal("unknown run exposed data")
		}
		t.Logf("Synthetic bank fixtures: %d users, %d considered pairs, %d survivors", len(users), len(users)*3, len(want))
	})
	t.Run("known bank boundaries and unresolved checks", func(t *testing.T) {
		present := map[string]bool{}
		for _, candidate := range page(run, nil, 250).Candidates {
			present[candidate.ID+"/"+candidate.Product] = true
		}
		checks := []struct {
			age, score          int
			employment, product string
			survives            bool
		}{
			{18, 649, "Salaried", "icici", true},
			{58, 649, "Salaried", "icici", true},
			{59, 700, "Salaried", "icici", false},
			{21, 649, "Salaried", "hdfc", true},
			{60, 700, "Salaried", "hdfc", true},
			{61, 700, "Salaried", "hdfc", false},
			{21, 649, "Salaried", "bajaj", false},
			{21, 650, "Business", "bajaj", true},
			{81, 700, "Salaried", "bajaj", true},
			{21, 700, "Business", "hdfc", false},
		}
		for _, check := range checks {
			for _, user := range users {
				if user.Age == check.age && user.Score == check.score && user.Employment == check.employment {
					if present[user.ID+"/"+check.product] != check.survives {
						t.Fatalf("incorrect result for %+v", check)
					}
				}
			}
		}
	})
	t.Run("snapshot versions and conflict evidence preserved", func(t *testing.T) {
		before := collect(run, 250)
		exec(`INSERT INTO product_rule_versions SELECT product_id,'v2',extractor_version,interest_min_bps,interest_max_bps,
			'[{"field":"age","operator":"at_least","value":120,"classification":"mandatory"}]','{}',now()
			FROM product_rule_versions WHERE version_hash='v1';
			UPDATE loan_products SET current_version_hash='v2'`)
		if !reflect.DeepEqual(before, collect(run, 7)) {
			t.Fatal("refresh changed existing run candidates")
		}
		p := page(run, nil, 1)
		for _, product := range p.Products {
			if product.Version != "v1" || product.Evidence["source"] != "synthetic" {
				t.Fatal("original evidence/version lost")
			}
			if product.ID == "hdfc" {
				conflict := product.Rules[2]["conflict"].(map[string]any)
				if conflict["status"] != "unresolved" || product.Rules[2]["value"] != nil {
					t.Fatal("income conflict changed")
				}
			}
		}
		exec(`UPDATE loan_products SET current_version_hash='v1'`)
	})
	t.Run("unknown guarded and unsupported rules never falsely exclude", func(t *testing.T) {
		cases := []string{
			`{"field":"age","operator":"at_least","value":120,"classification":"unknown"}`,
			`{"field":"age","operator":"at_least","value":120,"classification":"conditional"}`,
			`{"field":"age","operator":"at_least","value":null,"classification":"mandatory"}`,
			`{"field":"age","operator":"at_least","value":"120","classification":"mandatory"}`,
			`{"field":"age","operator":"between","min":120,"max":1,"classification":"mandatory"}`,
			`{"field":"age","operator":"between","min":null,"max":1,"classification":"mandatory"}`,
			`{"field":"age","operator":"at_least","value":120,"classification":"mandatory","conflict":{"status":"unresolved"}}`,
			`{"field":"age","operator":"at_least","value":120,"classification":"mandatory","condition":"unknown"}`,
			`{"field":"age","operator":"at_least","value":120,"classification":"mandatory","required_inputs":["missing"]}`,
			`{"field":"age","operator":"at_least","value":120,"classification":"mandatory","unit":"months"}`,
			`{"field":"age","operator":"at_most","value":1,"classification":"mandatory","basis":"at_maturity"}`,
			`{"field":"age","operator":"unsupported","value":120,"classification":"mandatory"}`,
			`{"field":"employment_status","operator":"equals","value":"Salaried","classification":"mandatory","unresolved_mapping":["Business"]}`,
			`{"field":"employment_status","operator":"equals","value":"Self-Employed","classification":"mandatory"}`,
			`{"field":"monthly_income_paise","operator":"at_least","value":99999999,"classification":"mandatory"}`,
			`{"field":"age","operator":"at_most","value":60,"classification":"mandatory"}`,
			`{"field":"credit_score","operator":"between","min":650,"max":700,"classification":"mandatory"}`,
			`{"field":"credit_score","operator":"equals","value":700,"classification":"mandatory"}`,
			`{"field":"credit_score","operator":"at_most","value":699,"classification":"mandatory"}`,
			`{"field":"credit_score","operator":"at_least","value":900,"classification":"mandatory","unit":"unrecognized"}`,
		}
		for i, rule := range cases {
			product(fmt.Sprintf("edge-%02d", i), "["+rule+"]")
		}
		edgeRun := batch("edge", users)
		got, want := collect(edgeRun, 7), wantPairs()
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("reference disagreement: got=%d want=%d", len(got), len(want))
		}
		if page(run, nil, 1).ProductCount != 3 {
			t.Fatal("newly discovered products leaked into old snapshot")
		}
	})
}

// This deliberately direct evaluator is a correctness oracle, not production logic.
func referenceSurvives(user filterUser, rules []map[string]any) bool {
	for _, r := range rules {
		if r["classification"] != "mandatory" {
			continue
		}
		guarded := false
		for _, key := range []string{"condition", "conflict", "required_inputs", "unresolved_mapping", "basis"} {
			if _, present := r[key]; present {
				guarded = true
			}
		}
		if guarded {
			continue
		}
		if r["field"] == "employment_status" {
			if r["operator"] == "equals" && r["value"] == "Salaried" && user.Employment != "Salaried" {
				return false
			}
			continue
		}
		var actual float64
		switch r["field"] {
		case "age":
			if unit, present := r["unit"]; present && unit != nil && unit != "years" {
				continue
			}
			actual = float64(user.Age)
		case "credit_score":
			if unit, present := r["unit"]; present && unit != nil {
				continue
			}
			actual = float64(user.Score)
		default:
			continue
		}
		value, known := r["value"].(float64)
		switch r["operator"] {
		case "at_least":
			if known && actual < value {
				return false
			}
		case "at_most":
			if known && actual > value {
				return false
			}
		case "equals":
			if known && actual != value {
				return false
			}
		case "between":
			min, minKnown := r["min"].(float64)
			max, maxKnown := r["max"].(float64)
			if minKnown && maxKnown && min <= max && (actual < min || actual > max) {
				return false
			}
		}
	}
	return true
}
