package ingestion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
)

type upload struct {
	bucket, key, batchID string
}

// HandleSQSEvent is the local adapter. It stops on the first failed message.
func HandleSQSEvent(ctx context.Context, conn *pgx.Conn, input io.Reader,
	openCSV func(bucket, key string) (io.ReadCloser, error),
) ([]ImportResult, error) {
	var event struct {
		Records []struct {
			MessageID   string `json:"messageId"`
			EventSource string `json:"eventSource"`
			Body        string `json:"body"`
		} `json:"Records"`
	}
	data, err := io.ReadAll(input)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &event); err != nil {
		return nil, errors.New("invalid SQS event JSON")
	}
	if len(event.Records) == 0 {
		return nil, errors.New("SQS event has no records")
	}
	results := make([]ImportResult, 0)
	for _, message := range event.Records {
		if message.MessageID == "" || message.EventSource != "aws:sqs" {
			return results, errors.New("expected SQS message ID and aws:sqs source")
		}
		uploads, err := parseUploads(message.Body)
		if err != nil {
			return results, fmt.Errorf("message %s: %w", message.MessageID, err)
		}
		for _, object := range uploads {
			if err := ctx.Err(); err != nil {
				return results, err
			}
			result, err := importObject(ctx, conn, object, openCSV)
			if result.BatchID != "" {
				results = append(results, result)
			}
			if err != nil {
				return results, fmt.Errorf("message %s: %w", message.MessageID, err)
			}
		}
	}
	return results, nil
}

func importObject(ctx context.Context, conn *pgx.Conn, object upload,
	openCSV func(bucket, key string) (io.ReadCloser, error),
) (ImportResult, error) {
	f, err := openCSV(object.bucket, object.key)
	if err != nil {
		return ImportResult{}, fmt.Errorf("open uploaded CSV: %w", err)
	}
	defer f.Close()
	return Import(ctx, conn, object.batchID, f)
}

func parseUploads(body string) ([]upload, error) {
	var event struct {
		Service string `json:"Service"`
		Event   string `json:"Event"`
		Records []struct {
			EventSource string `json:"eventSource"`
			EventName   string `json:"eventName"`
			S3          struct {
				Bucket struct {
					Name string `json:"name"`
				} `json:"bucket"`
				Object struct {
					Key string `json:"key"`
				} `json:"object"`
			} `json:"s3"`
		} `json:"Records"`
	}
	if err := json.Unmarshal([]byte(body), &event); err != nil {
		return nil, errors.New("invalid S3 event JSON")
	}
	if event.Service == "Amazon S3" && event.Event == "s3:TestEvent" {
		return nil, nil
	}
	if len(event.Records) == 0 {
		return nil, errors.New("S3 event has no records")
	}
	uploads := make([]upload, 0, len(event.Records))
	for _, record := range event.Records {
		if record.EventSource != "aws:s3" {
			return nil, errors.New("expected aws:s3 source")
		}
		switch record.EventName {
		case "ObjectCreated:Put", "ObjectCreated:Post", "ObjectCreated:Copy", "ObjectCreated:CompleteMultipartUpload":
		default:
			return nil, errors.New("expected an object-created event")
		}
		bucket := record.S3.Bucket.Name
		if !pathSegment(bucket) {
			return nil, errors.New("invalid bucket name")
		}
		key, err := url.QueryUnescape(record.S3.Object.Key)
		if err != nil {
			return nil, errors.New("invalid encoded object key")
		}
		parts := strings.Split(key, "/")
		if len(parts) != 3 || parts[0] != "incoming" || !pathSegment(parts[1]) || parts[2] != "users.csv" {
			return nil, errors.New("expected object key incoming/<batch-id>/users.csv")
		}
		uploads = append(uploads, upload{bucket: bucket, key: key, batchID: parts[1]})
	}
	return uploads, nil
}

func pathSegment(value string) bool {
	return strings.TrimSpace(value) != "" && value != "." && value != ".." && !strings.ContainsAny(value, "/\\\x00")
}
