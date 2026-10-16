package ingestion

import (
	"encoding/csv"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

const header = "user_id,name,email,monthly_income,credit_score,employment_status,age\n"
const validRow = "user-1,Demo User,demo@example.com,25000,700,Salaried,25\n"

func TestValidFixture(t *testing.T) {
	f, err := os.Open("testdata/valid.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var profiles []Profile
	n, err := Scan(f, func(p Profile) error { profiles = append(profiles, p); return nil })
	if err != nil || n != 2 {
		t.Fatalf("count=%d error=%v", n, err)
	}
	if profiles[0].Name != "Riya, Sharma" || profiles[0].MonthlyIncomePaise != 2500050 {
		t.Fatalf("unexpected profile: %+v", profiles[0])
	}
	if profiles[0].Email != profiles[1].Email {
		t.Fatal("fixture must exercise repeated emails")
	}
}

func TestValidationFailures(t *testing.T) {
	tests := []struct {
		name, input, field string
		record             int
	}{
		{"empty", "", "header", 1},
		{"header only", header, "rows", 2},
		{"wrong header", strings.Replace(header, "name", "full_name", 1) + validRow, "header", 1},
		{"short header", "user_id,name\n", "record", 1},
		{"short row", header + "user-1,Demo\n", "record", 2},
		{"extra field", header + strings.TrimSpace(validRow) + ",extra\n", "record", 2},
		{"broken quote", header + "user-1,\"unfinished", "record", 2},
		{"duplicate ID", header + validRow + validRow, "user_id", 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Scan(strings.NewReader(tc.input), nil)
			var validation *ValidationError
			if !errors.As(err, &validation) || validation.Field != tc.field || validation.Record != tc.record {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestFieldValidation(t *testing.T) {
	tests := []struct {
		field int
		value string
	}{
		{0, " "}, {1, ""}, {2, "bad-email"}, {2, "Demo <demo@example.com>"},
		{3, "-1"}, {3, "NaN"}, {3, "1e5"}, {3, "1.001"}, {3, "1."},
		{3, "92233720368547758.08"}, {4, "299"}, {4, "901"}, {4, "700.5"},
		{5, "Student"}, {6, "0"}, {6, "121"}, {6, "25.5"},
	}
	for _, tc := range tests {
		t.Run(columns[tc.field]+"/"+tc.value, func(t *testing.T) {
			row := []string{"id", "Demo", "demo@example.com", "25000", "700", "Salaried", "25"}
			row[tc.field] = tc.value
			var input strings.Builder
			input.WriteString(header)
			w := csv.NewWriter(&input)
			if err := w.Write(row); err != nil {
				t.Fatal(err)
			}
			w.Flush()
			_, err := Scan(strings.NewReader(input.String()), nil)
			var validation *ValidationError
			if !errors.As(err, &validation) || validation.Field != columns[tc.field] {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestQuotedNewlineBOMAndWhitespace(t *testing.T) {
	input := "\uFEFF" + header + " id ,\"Demo\nUser\",demo@example.com, 1.2 ,300,Self-Employed,120\r\n"
	n, err := Scan(strings.NewReader(input), func(p Profile) error {
		if p.UserID != "id" || p.Name != "Demo\nUser" || p.MonthlyIncomePaise != 120 {
			t.Fatalf("unexpected normalization: %+v", p)
		}
		return nil
	})
	if n != 1 || err != nil {
		t.Fatalf("count=%d error=%v", n, err)
	}
}

func TestWholeImportRejectedAfterValidRow(t *testing.T) {
	f, err := os.Open("testdata/invalid.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var staged []Profile
	_, err = Scan(f, func(p Profile) error { staged = append(staged, p); return nil })
	if err == nil {
		t.Fatal("expected whole-import rejection")
	}
	if len(staged) != 1 {
		t.Fatal("expected a provisional row before failure")
	}
	// A persistence caller must roll back its staging on this error.
	var validation *ValidationError
	if !errors.As(err, &validation) || validation.Record != 3 || validation.Field != "age" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCallbackFailure(t *testing.T) {
	stageErr := errors.New("staging unavailable")
	n, err := Scan(strings.NewReader(header+validRow), func(Profile) error { return stageErr })
	if n != 0 || !errors.Is(err, stageErr) {
		t.Fatalf("count=%d error=%v", n, err)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestInputFailureAfterValidRow(t *testing.T) {
	n, err := Scan(io.MultiReader(strings.NewReader(header+validRow), failingReader{}), nil)
	if n != 1 || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("count=%d error=%v", n, err)
	}
}

func TestSampleCSV(t *testing.T) {
	// Optional external fixture: the supplied dataset is deliberately not copied
	// into the application tree. The synthetic tests above always run.
	path := os.Getenv("CLICKPE_SAMPLE_CSV")
	if path == "" {
		t.Skip("set CLICKPE_SAMPLE_CSV to validate the supplied dataset")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	n, err := Scan(f, nil)
	if err != nil || n != 10000 {
		t.Fatalf("count=%d error=%v", n, err)
	}
}
