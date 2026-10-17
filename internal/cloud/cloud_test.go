package cloud

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"strings"
	"testing"

	"clickpe/internal/database"
	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/jackc/pgx/v5"
)

type fakeObjects struct {
	data    string
	version string
	calls   int
}

func (f *fakeObjects) GetObject(_ context.Context, in *s3.GetObjectInput, _ ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	f.calls++
	f.version = *in.VersionId
	return &s3.GetObjectOutput{Body: io.NopCloser(strings.NewReader(f.data)), ContentLength: aws.Int64(int64(len(f.data)))}, nil
}
func TestSignedUpload(t *testing.T) {
	client := s3.NewFromConfig(aws.Config{Region: "ap-southeast-2", Credentials: credentials.NewStaticCredentialsProvider("example", "example", "")})
	signed, headers, err := Signer(s3.NewPresignClient(client), "example-bucket")(context.Background(), "batch-1", 123)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(signed)
	if u.Path != "/incoming/batch-1/users.csv" || headers["If-None-Match"] != "*" || !strings.Contains(u.Query().Get("X-Amz-SignedHeaders"), "if-none-match") || headers["Authorization"] != "" {
		t.Fatalf("signature does not enforce immutable upload")
	}
}
func TestVersionBoundIngestion(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal("database unavailable")
	}
	defer conn.Close(ctx)
	schema := "test_cloud_" + strings.ToLower(rand.Text())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = conn.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	defer conn.Exec(ctx, "DROP SCHEMA "+quoted+" CASCADE")
	if _, err = conn.Exec(ctx, "SET search_path TO "+quoted); err != nil {
		t.Fatal(err)
	}
	if err = database.Migrate(ctx, conn); err != nil {
		t.Fatal(err)
	}
	parsed, _ := url.Parse(dsn)
	q := parsed.Query()
	q.Set("search_path", schema)
	parsed.RawQuery = q.Encode()
	for _, id := range []string{"good", "invalid"} {
		if _, err = conn.Exec(ctx, `INSERT INTO upload_sessions(batch_id,token_hash,file_name) VALUES($1,'test','users.csv')`, id); err != nil {
			t.Fatal(err)
		}
	}
	objects := &fakeObjects{data: "user_id,name,email,monthly_income,credit_score,employment_status,age\nu1,Demo,demo@example.com,30000,700,Salaried,30\n"}
	importer := &Importer{Objects: objects, Bucket: "uploads", DSN: parsed.String()}
	body := func(id, version string) string {
		b, _ := json.Marshal(map[string]any{"Records": []any{map[string]any{"eventSource": "aws:s3", "eventName": "ObjectCreated:Put", "s3": map[string]any{"bucket": map[string]string{"name": "uploads"}, "object": map[string]any{"key": "incoming/" + id + "/users.csv", "versionId": version}}}}})
		return string(b)
	}
	for range 2 {
		r, _ := importer.Handle(ctx, events.SQSEvent{Records: []events.SQSMessage{{MessageId: "message", Body: body("good", "v1")}}})
		if len(r.BatchItemFailures) != 0 {
			t.Fatal("valid version failed")
		}
	}
	var users, outbox int
	conn.QueryRow(ctx, `SELECT count(*) FROM import_users`).Scan(&users)
	conn.QueryRow(ctx, `SELECT count(*) FROM outbox_events`).Scan(&outbox)
	if users != 1 || outbox != 1 || objects.version != "v1" {
		t.Fatal("duplicate import or version mismatch")
	}
	before := objects.calls
	response, _ := importer.Handle(ctx, events.SQSEvent{Records: []events.SQSMessage{{MessageId: "changed", Body: body("good", "v2")}, {MessageId: "missing", Body: body("good", "")}, {MessageId: "test", Body: `{"Service":"Amazon S3","Event":"s3:TestEvent"}`}}})
	if len(response.BatchItemFailures) != 2 || objects.calls != before {
		t.Fatal("conflicting/unversioned events accepted or partial response incorrect")
	}
	objects.data += "u2,Bad,demo@example.com,30000,9999,Salaried,30\n"
	response, _ = importer.Handle(ctx, events.SQSEvent{Records: []events.SQSMessage{{MessageId: "invalid", Body: body("invalid", "v1")}}})
	var status string
	conn.QueryRow(ctx, `SELECT status FROM upload_sessions WHERE batch_id='invalid'`).Scan(&status)
	conn.QueryRow(ctx, `SELECT count(*) FROM import_users WHERE batch_id='invalid'`).Scan(&users)
	if len(response.BatchItemFailures) != 0 || status != "failed" || users != 0 {
		t.Fatal("invalid CSV was not rolled back and acknowledged")
	}
}
