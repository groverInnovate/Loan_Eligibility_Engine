package cloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"clickpe/internal/app"
	"clickpe/internal/ingestion"
	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/jackc/pgx/v5"
)

type Objects interface {
	GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error)
}

type Importer struct {
	Objects     Objects
	Bucket, DSN string
}

func (i *Importer) Handle(ctx context.Context, event events.SQSEvent) (events.SQSEventResponse, error) {
	response := events.SQSEventResponse{BatchItemFailures: []events.SQSBatchItemFailure{}}
	for _, message := range event.Records {
		if err := i.process(ctx, message.Body); err != nil {
			response.BatchItemFailures = append(response.BatchItemFailures, events.SQSBatchItemFailure{ItemIdentifier: message.MessageId})
		}
	}
	return response, nil
}
func (i *Importer) process(ctx context.Context, body string) error {
	var event struct {
		Service, Event string
		Records        []struct {
			EventSource string `json:"eventSource"`
			EventName   string `json:"eventName"`
			S3          struct {
				Bucket struct{ Name string }
				Object struct {
					Key, VersionID string
					Size           int64
				}
			}
		}
	}
	if json.Unmarshal([]byte(body), &event) != nil {
		return errors.New("invalid S3 event")
	}
	if event.Service == "Amazon S3" && event.Event == "s3:TestEvent" {
		return nil
	}
	if len(event.Records) == 0 {
		return errors.New("empty S3 event")
	}
	conn, err := pgx.Connect(ctx, i.DSN)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	for _, record := range event.Records {
		key, err := url.QueryUnescape(record.S3.Object.Key)
		parts := strings.Split(key, "/")
		if err != nil || record.EventSource != "aws:s3" || record.EventName != "ObjectCreated:Put" || record.S3.Bucket.Name != i.Bucket || record.S3.Object.VersionID == "" || record.S3.Object.VersionID == "null" || len(parts) != 3 || parts[0] != "incoming" || parts[2] != "users.csv" {
			return errors.New("unbound S3 upload")
		}
		id := parts[1]
		tag, err := conn.Exec(ctx, `UPDATE upload_sessions SET source_version=COALESCE(source_version,$2),status=CASE WHEN status='awaiting_upload' THEN 'queued' ELSE status END WHERE batch_id=$1 AND (source_version IS NULL OR source_version=$2)`, id, record.S3.Object.VersionID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errors.New("unknown upload or conflicting version")
		}
		object, err := i.Objects.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(i.Bucket), Key: aws.String(key), VersionId: aws.String(record.S3.Object.VersionID)})
		if err != nil {
			return err
		}
		if object.ContentLength == nil || *object.ContentLength > app.MaxUpload || *object.ContentLength <= 0 {
			object.Body.Close()
			return errors.New("object size outside limit")
		}
		result, importErr := ingestion.Import(ctx, conn, id, io.LimitReader(object.Body, app.MaxUpload+1))
		object.Body.Close()
		_, updateErr := conn.Exec(ctx, `UPDATE upload_sessions SET status=COALESCE((SELECT status FROM import_batches WHERE batch_id=$1 AND status IN ('ingested','failed')),'queued') WHERE batch_id=$1`, result.BatchID)
		if updateErr != nil {
			return updateErr
		}
		if importErr != nil {
			var status string
			if conn.QueryRow(ctx, `SELECT status FROM import_batches WHERE batch_id=$1`, id).Scan(&status) != nil || status != "failed" {
				return importErr
			}
		}
	}
	return nil
}

func Signer(client *s3.PresignClient, bucket string) func(context.Context, string, int64) (string, map[string]string, error) {
	return func(ctx context.Context, id string, size int64) (string, map[string]string, error) {
		result, err := client.PresignPutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String("incoming/" + id + "/users.csv"), ContentLength: aws.Int64(size), ContentType: aws.String("text/csv"), IfNoneMatch: aws.String("*")}, func(o *s3.PresignOptions) { o.Expires = 10 * time.Minute })
		if err != nil {
			return "", nil, fmt.Errorf("sign upload: %w", err)
		}
		headers := map[string]string{"Content-Type": "text/csv", "If-None-Match": "*"}
		for key, values := range result.SignedHeader {
			if strings.EqualFold(key, "Host") || strings.EqualFold(key, "Content-Length") {
				continue
			}
			headers[key] = strings.Join(values, ",")
		}
		return result.URL, headers, nil
	}
}
