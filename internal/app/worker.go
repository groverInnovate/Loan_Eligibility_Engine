package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"clickpe/internal/ingestion"
	"github.com/jackc/pgx/v5"
)

func (s *Server) ProcessOnce(ctx context.Context, dsn string) (bool, error) {
	rows, err := s.Pool.Query(ctx, `SELECT batch_id FROM upload_sessions WHERE status='awaiting_upload' ORDER BY created_at LIMIT 100`)
	if err != nil {
		return false, err
	}
	var recoverIDs []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return false, err
		}
		recoverIDs = append(recoverIDs, id)
	}
	rows.Close()
	for _, id := range recoverIDs {
		if _, err = os.Stat(filepath.Join(s.Root, "local-uploads", "incoming", id, "users.csv")); err == nil {
			_, _ = s.Pool.Exec(ctx, `UPDATE upload_sessions SET status='queued' WHERE batch_id=$1 AND status='awaiting_upload'`, id)
		}
	}
	var id, claim string
	err = s.Pool.QueryRow(ctx, `UPDATE upload_sessions SET status='processing',claim_token=gen_random_uuid()::text,claimed_until=now()+interval '3 minutes'
 WHERE batch_id=(SELECT batch_id FROM upload_sessions WHERE (status='queued' OR (status='processing' AND claimed_until<now())) AND next_attempt_at<=now() ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 1)
 RETURNING batch_id,claim_token`).Scan(&id, &claim)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	process, stop := context.WithTimeout(ctx, 2*time.Minute)
	defer stop()
	connectionConfig, err := pgx.ParseConfig(dsn)
	if err != nil {
		return true, err
	}
	for key, value := range s.Pool.Config().ConnConfig.RuntimeParams {
		connectionConfig.RuntimeParams[key] = value
	}
	conn, err := pgx.ConnectConfig(process, connectionConfig)
	if err == nil {
		defer conn.Close(context.Background())
		body, _ := json.Marshal(map[string]any{"Records": []any{map[string]any{"eventSource": "aws:s3", "eventName": "ObjectCreated:Put", "s3": map[string]any{"bucket": map[string]string{"name": "local-uploads"}, "object": map[string]string{"key": "incoming/" + id + "/users.csv"}}}}})
		event, _ := json.Marshal(map[string]any{"Records": []any{map[string]string{"messageId": id, "eventSource": "aws:sqs", "body": string(body)}}})
		root, openErr := os.OpenRoot(s.Root)
		if openErr == nil {
			defer root.Close()
			_, err = ingestion.HandleSQSEvent(process, conn, bytes.NewReader(event), func(bucket, key string) (io.ReadCloser, error) { return root.Open(filepath.Join(bucket, key)) })
		} else {
			err = openErr
		}
	}
	cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, updateErr := s.Pool.Exec(cleanup, `UPDATE upload_sessions SET status=COALESCE((SELECT status FROM import_batches WHERE batch_id=$1 AND status IN ('ingested','failed')),'queued'),claim_token=NULL,claimed_until=NULL,next_attempt_at=now()+interval '5 seconds' WHERE batch_id=$1 AND claim_token=$2`, id, claim)
	if updateErr != nil {
		return true, updateErr
	}
	return true, err
}
func (s *Server) Work(ctx context.Context, dsn string) {
	for ctx.Err() == nil {
		attempted, err := s.ProcessOnce(ctx, dsn)
		if err != nil && ctx.Err() == nil {
			log.Print("Upload processing interrupted; durable state retained for retry or inspection")
		}
		if attempted && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
