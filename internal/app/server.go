package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed web/*
var assets embed.FS

const MaxUpload = 16 << 20

type Server struct {
	Pool         *pgxpool.Pool
	Root         string
	SignUpload   func(context.Context, string, int64) (string, map[string]string, error)
	UploadOrigin string
}

func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}
func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func fail(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/uploads", s.create)
	mux.HandleFunc("PUT /api/uploads/{id}/file", s.upload)
	mux.HandleFunc("GET /api/uploads/{id}", s.status)
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		name := "web" + r.URL.Path
		if r.URL.Path == "/" {
			name = "web/index.html"
		}
		data, err := assets.ReadFile(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(name, ".html") {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		}
		if strings.HasSuffix(name, ".css") {
			w.Header().Set("Content-Type", "text/css")
		}
		if strings.HasSuffix(name, ".js") {
			w.Header().Set("Content-Type", "text/javascript")
		}
		_, _ = w.Write(data)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self' "+s.UploadOrigin+"; style-src 'self'; script-src 'self'; frame-ancestors 'none'")
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host {
			fail(w, 403, "Origin is not allowed")
			return
		}
		mux.ServeHTTP(w, r)
	})
}
func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	var input struct {
		FileName   string `json:"file_name"`
		LegacyDemo bool   `json:"use_demo_assumptions"`
		Size       int64  `json:"size_bytes"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || len(input.FileName) > 255 || !strings.HasSuffix(strings.ToLower(input.FileName), ".csv") {
		fail(w, 400, "Choose a CSV file")
		return
	}
	if s.SignUpload != nil && (input.Size <= 0 || input.Size > MaxUpload) {
		fail(w, 400, "Choose a nonempty CSV no larger than 16 MiB")
		return
	}
	id, token := rand.Text(), rand.Text()
	uploadURL := "/api/uploads/" + id + "/file"
	headers := map[string]string{"Content-Type": "text/csv", "Authorization": "Bearer " + token}
	if s.SignUpload != nil {
		var err error
		uploadURL, headers, err = s.SignUpload(r.Context(), id, input.Size)
		if err != nil {
			fail(w, 503, "Upload signing unavailable")
			return
		}
	}
	if _, err := s.Pool.Exec(r.Context(), `INSERT INTO upload_sessions(batch_id,token_hash,file_name,use_demo_assumptions) VALUES($1,$2,$3,$4)`, id, hashToken(token), input.FileName, true); err != nil {
		fail(w, 503, "Database unavailable")
		return
	}
	respond(w, 201, map[string]any{"batch_id": id, "token": token, "upload_url": uploadURL, "upload_headers": headers, "max_bytes": MaxUpload})
}
func (s *Server) authorized(r *http.Request) (string, string) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	return r.PathValue("id"), hashToken(token)
}
func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	if s.SignUpload != nil {
		fail(w, 405, "Upload directly to the signed S3 URL")
		return
	}
	id, token := s.authorized(r)
	ctx := r.Context()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		fail(w, 503, "Database unavailable")
		return
	}
	defer tx.Rollback(context.Background())
	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM upload_sessions WHERE batch_id=$1 AND token_hash=$2 FOR UPDATE NOWAIT`, id, token).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "Upload not found")
		return
	}
	if err != nil || status != "awaiting_upload" {
		fail(w, 409, "Upload already received or currently in progress")
		return
	}
	dir := filepath.Join(s.Root, "local-uploads", "incoming", id)
	if err = os.MkdirAll(dir, 0700); err != nil {
		fail(w, 503, "Storage unavailable")
		return
	}
	target := filepath.Join(dir, "users.csv")
	if _, err = os.Stat(target); err == nil {
		fail(w, 409, "Uploaded file is immutable")
		return
	}
	f, err := os.CreateTemp(dir, "upload-*.part")
	if err != nil {
		fail(w, 503, "Storage unavailable")
		return
	}
	defer os.Remove(f.Name())
	defer f.Close()
	_, err = io.Copy(f, http.MaxBytesReader(w, r.Body, MaxUpload))
	if err != nil {
		fail(w, 413, "Upload failed or exceeded the 16 MiB limit")
		return
	}
	if f.Sync() != nil || f.Close() != nil || os.Rename(f.Name(), target) != nil {
		fail(w, 503, "Could not save upload")
		return
	}
	if _, err = tx.Exec(ctx, `UPDATE upload_sessions SET status='queued' WHERE batch_id=$1`, id); err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		fail(w, 503, "Upload stored; status confirmation pending")
		return
	}
	respond(w, 202, map[string]string{"batch_id": id, "status": "queued"})
}
func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	id, token := s.authorized(r)
	query := r.URL.Query()
	afterUser, afterProduct := query.Get("after_user_id"), query.Get("after_product_id")
	if query.Has("after_user_id") != query.Has("after_product_id") || (query.Has("after_user_id") && (afterUser == "" || afterProduct == "")) {
		fail(w, 400, "Expected both match cursor fields")
		return
	}
	var data []byte
	err := s.Pool.QueryRow(r.Context(), `SELECT jsonb_build_object('batch_id',s.batch_id,'file_name',s.file_name,
 'upload_status',s.status,'ingestion_status',b.status,'accepted_rows',COALESCE(b.accepted_rows,0),'error',b.error_summary,
 'matching_status',m.status,'pages_saved',COALESCE(m.pages_saved,0),'metrics',COALESCE(m.metrics,'{}'::jsonb),
 'matching_progress',jsonb_build_object('users_scanned',COALESCE((SELECT sum(users_scanned) FROM matching_pages WHERE run_id=m.run_id),0),'pairs_considered',COALESCE((SELECT sum(users_scanned) FROM matching_pages WHERE run_id=m.run_id),0)*(SELECT count(*) FROM run_products WHERE run_id=m.run_id)),
 'notifications',COALESCE((SELECT jsonb_object_agg(status,n) FROM (SELECT status,count(*) AS n FROM notifications WHERE run_id=m.run_id GROUP BY status) counts),'{}'::jsonb),
 'match_page_size',20,'has_more_matches',EXISTS(SELECT 1 FROM matches x WHERE x.run_id=m.run_id AND (x.user_id,x.product_id)>($3,$4) ORDER BY x.user_id,x.product_id OFFSET 20 LIMIT 1),
 'matches',COALESCE((SELECT jsonb_agg(to_jsonb(preview)) FROM (SELECT x.user_id,x.product_id,p.product_name,x.status,x.evaluation->'outstanding_requirements' AS outstanding_requirements,x.evaluation->'missing_facts' AS missing_facts,x.evaluation->'source_issues' AS source_issues,x.evaluation->'unpublished_criteria' AS unpublished_criteria,x.evaluation->'passed_checks' AS passed_checks,x.evaluation->'preferences' AS preferences,x.evaluation->'known_criteria_passed' AS known_criteria_passed FROM matches x JOIN loan_products p USING(product_id) WHERE x.run_id=m.run_id AND (x.user_id,x.product_id)>($3,$4) ORDER BY x.user_id,x.product_id LIMIT 20) preview),'[]'::jsonb))
 FROM upload_sessions s LEFT JOIN import_batches b USING(batch_id) LEFT JOIN matching_runs m USING(batch_id)
 WHERE s.batch_id=$1 AND s.token_hash=$2`, id, token, afterUser, afterProduct).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "Upload not found")
		return
	}
	if err != nil {
		fail(w, 503, "Status unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

func Run(ctx context.Context, dsn, root, address string) error {
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return errors.New("invalid database configuration")
	}
	config.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return errors.New("database unavailable")
	}
	defer pool.Close()
	s := &Server{Pool: pool, Root: root}
	go s.Work(ctx, dsn)
	server := &http.Server{Addr: address, Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: time.Minute, WriteTimeout: time.Minute, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	err = server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
