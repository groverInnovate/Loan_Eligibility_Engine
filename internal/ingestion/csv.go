// Package ingestion validates imported profiles
package ingestion

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"strconv"
	"strings"
)

var columns = []string{"user_id", "name", "email", "monthly_income", "credit_score", "employment_status", "age"}

// Income uses integer paise to avoid floating-point rounding;
type Profile struct {
	UserID             string
	Name               string
	Email              string
	MonthlyIncomePaise int64
	CreditScore        int
	EmploymentStatus   string
	Age                int
}

// ValidationError identifies a logical CSV record (header = 1) and field.
// It deliberately excludes submitted values, which may contain personal data.
type ValidationError struct {
	Record int
	Field  string
	Reason string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("CSV record %d, %s: %s", e.Record, e.Field, e.Reason)
}

// Scan reads and validates one profile at a time, stopping at the first error.
// A nil error means the whole import is valid. The count is provisional until
// then. visit may be nil for validation only, or stage profiles for persistence.
// The caller MUST discard/roll back staged data on ANY error, including a
// callback or input-read error. Never publish rows from visit directly.
// Memory holds one record plus a set of user IDs, O(number of unique IDs).
// encoding/csv skips blank lines; record numbers count nonblank CSV records.
func Scan(input io.Reader, visit func(Profile) error) (int, error) {
	r := csv.NewReader(input)
	r.FieldsPerRecord = len(columns)
	header, err := r.Read()
	if errors.Is(err, io.EOF) {
		return 0, invalid(1, "header", "missing header")
	}
	if err != nil {
		return 0, readError(1, err)
	}
	header[0] = strings.TrimPrefix(header[0], "\uFEFF")
	for i, expected := range columns {
		if header[i] != expected {
			return 0, invalid(1, "header", "expected columns in order: "+strings.Join(columns, ","))
		}
	}
	seen := make(map[string]struct{})
	count := 0
	for record := 2; ; record++ {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			if count == 0 {
				return 0, invalid(record, "rows", "at least one profile is required")
			}
			return count, nil
		}
		if err != nil {
			return count, readError(record, err)
		}
		profile, err := parseProfile(record, row)
		if err != nil {
			return count, err
		}
		if _, exists := seen[profile.UserID]; exists {
			return count, invalid(record, "user_id", "duplicate ID within import")
		}
		seen[profile.UserID] = struct{}{}
		if visit != nil {
			if err := visit(profile); err != nil {
				return count, fmt.Errorf("stage CSV record %d: %w", record, err)
			}
		}
		count++
	}
}

func invalid(record int, field, reason string) error {
	return &ValidationError{Record: record, Field: field, Reason: reason}
}

func readError(record int, err error) error {
	var parseErr *csv.ParseError
	if errors.As(err, &parseErr) {
		return invalid(record, "record", "malformed CSV or incorrect field count")
	}
	return fmt.Errorf("read CSV record %d: %w", record, err)
}

func parseProfile(record int, row []string) (Profile, error) {
	for i := range row {
		row[i] = strings.TrimSpace(row[i])
		if row[i] == "" {
			return Profile{}, invalid(record, columns[i], "required value is empty")
		}
	}
	address, err := mail.ParseAddress(row[2])
	if err != nil || address.Address != row[2] || address.Name != "" {
		return Profile{}, invalid(record, "email", "expected a single bare email address")
	}
	income, err := parseIncome(row[3])
	if err != nil {
		return Profile{}, invalid(record, "monthly_income", "expected nonnegative decimal income with at most two decimal places, within int64 paise")
	}
	score, err := strconv.Atoi(row[4])
	if err != nil || score < 300 || score > 900 {
		return Profile{}, invalid(record, "credit_score", "expected integer from 300 to 900")
	}
	switch row[5] {
	case "Salaried", "Self-Employed", "Business":
	default:
		return Profile{}, invalid(record, "employment_status", "expected Salaried, Self-Employed, or Business")
	}
	age, err := strconv.Atoi(row[6])
	if err != nil || age < 1 || age > 120 {
		return Profile{}, invalid(record, "age", "expected integer from 1 to 120")
	}
	return Profile{
		UserID: row[0], Name: row[1], Email: row[2],
		MonthlyIncomePaise: income, CreditScore: score,
		EmploymentStatus: row[5], Age: age,
	}, nil
}

func parseIncome(value string) (int64, error) {
	parts := strings.Split(value, ".")
	if len(parts) > 2 || parts[0] == "" {
		return 0, errors.New("invalid income")
	}
	fraction := "00"
	if len(parts) == 2 {
		if len(parts[1]) < 1 || len(parts[1]) > 2 {
			return 0, errors.New("invalid fraction")
		}
		fraction = parts[1] + strings.Repeat("0", 2-len(parts[1]))
	}
	digits := parts[0] + fraction
	for _, digit := range digits {
		if digit < '0' || digit > '9' {
			return 0, errors.New("invalid digit")
		}
	}
	return strconv.ParseInt(digits, 10, 64)
}
