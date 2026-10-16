package ingestion

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func s3Body(t *testing.T, bucket, key string) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{"Records": []any{map[string]any{
		"eventSource": "aws:s3", "eventName": "ObjectCreated:Put",
		"s3": map[string]any{"bucket": map[string]string{"name": bucket}, "object": map[string]string{"key": key}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func sqsJSON(t *testing.T, body string) string {
	t.Helper()
	event, err := json.Marshal(map[string]any{"Records": []any{map[string]string{
		"messageId": "test-message", "eventSource": "aws:sqs", "body": body,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	return string(event)
}

func TestParseUploads(t *testing.T) {
	uploads, err := parseUploads(s3Body(t, "demo-bucket", "incoming%2Fbatch%2B1%2Fusers.csv"))
	if err != nil || len(uploads) != 1 {
		t.Fatalf("uploads=%v error=%v", uploads, err)
	}
	if uploads[0] != (upload{bucket: "demo-bucket", key: "incoming/batch+1/users.csv", batchID: "batch+1"}) {
		t.Fatalf("incorrect decoded upload: %+v", uploads[0])
	}
	for _, key := range []string{"", "other/id/users.csv", "incoming//users.csv", "incoming/../users.csv", "incoming/a/b/users.csv", "incoming/id/other.csv", "incoming/id%5Cbad/users.csv", "incoming/id%00/users.csv", "incoming/%ZZ/users.csv"} {
		t.Run(key, func(t *testing.T) {
			if _, err := parseUploads(s3Body(t, "demo-bucket", key)); err == nil {
				t.Fatal("expected invalid key")
			}
		})
	}
	for _, bucket := range []string{"", "..", "../outside", "/absolute", "bad\\bucket"} {
		if _, err := parseUploads(s3Body(t, bucket, "incoming/id/users.csv")); err == nil {
			t.Fatalf("accepted bucket %q", bucket)
		}
	}
}

func TestRejectInvalidEvents(t *testing.T) {
	body := s3Body(t, "demo-bucket", "incoming/id/users.csv")
	for _, input := range []string{
		"{", "null", "{}", `{"Records":[]}`, `{"Records":[{}]}`,
		sqsJSON(t, "{"), sqsJSON(t, `{}`),
		sqsJSON(t, strings.Replace(body, "aws:s3", "other", 1)),
		sqsJSON(t, strings.Replace(body, "ObjectCreated:Put", "ObjectRemoved:Delete", 1)),
	} {
		_, err := HandleSQSEvent(context.Background(), nil, strings.NewReader(input), func(string, string) (io.ReadCloser, error) {
			t.Fatal("invalid events must not open a CSV")
			return nil, nil
		})
		if err == nil {
			t.Fatalf("accepted invalid event: %s", input)
		}
	}
}

func TestS3TestEvent(t *testing.T) {
	input := sqsJSON(t, `{"Service":"Amazon S3","Event":"s3:TestEvent"}`)
	results, err := HandleSQSEvent(context.Background(), nil, strings.NewReader(input), func(string, string) (io.ReadCloser, error) {
		t.Fatal("S3 test event must not open a CSV")
		return nil, nil
	})
	if err != nil || len(results) != 0 {
		t.Fatalf("results=%v error=%v", results, err)
	}
}

func TestMissingLocalObject(t *testing.T) {
	input := sqsJSON(t, s3Body(t, "demo-bucket", "incoming/id/users.csv"))
	_, err := HandleSQSEvent(context.Background(), nil, strings.NewReader(input), func(string, string) (io.ReadCloser, error) {
		return nil, io.ErrUnexpectedEOF
	})
	if err == nil {
		t.Fatal("expected object-read failure")
	}
}
